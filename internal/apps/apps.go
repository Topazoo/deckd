// Package apps reads the desktop apps around the chats: the tabs open in the browser, a Zoom or Google Meet call in
// progress, Slack's unread badge, and which AWS roles answer. Every read is one small command on its own cadence; a
// read that fails keeps the last good value and says why in a word a key can show (ALLOW, ACCESSIBILITY), so the
// deck can say what to turn on instead of going quiet.
//
// Permissions, all asked for by macOS the first time and all granted to the Stream Deck app (the deck's process
// runs under it):
//
//	browser tabs          Automation: Stream Deck may control the browser (Dia, Chrome, Safari, ...)
//	Google Meet controls  the deckd browser extension (integrations/browser-extension); no macOS permission
//	Zoom controls         Automation for System Events, and Accessibility (Zoom has no scripting of its own)
//	Zoom in a call        none (its meeting helper, CptHost, runs only during a meeting)
//	Slack badge           none (lsappinfo reads the Dock badge)
//	AWS roles             none beyond the AWS CLI's own sign-in
//	Granola recording     none (CoreAudio lists the apps taking audio input, on macOS 14.2 and later)
package apps

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/intake/safe"
)

// State is everything the apps said at their last reads.
type State struct {
	Browser Tabs  `json:"browser"`
	Call    Call  `json:"call"`
	Slack   Slack `json:"slack"`
	// Badges are the Dock badges of the apps the deck has keys for (Config.BadgeApps), by the app's name
	Badges  map[string]Badge `json:"badges"`
	AWS     AWS              `json:"aws"`
	MacMic  MacMic           `json:"macMic"`
	Granola Granola          `json:"granola"`
	// Extension: the deckd calls browser extension is connected from some browser (a CallSource that says so)
	Extension bool `json:"extension"`
	// ExtensionRefused: a copy of the extension tried to connect without the pairing key, most often one loaded before
	// deckd install wrote the key (a CallSource that can say so: see CallSource)
	ExtensionRefused bool `json:"extensionRefused"`
	// Pairing: a browser waiting for a hold on the deck to pair, with the code it shows (a CallSource that can say so)
	Pairing Pairing `json:"pairing"`
}

// ErrNoPairing is a hold on a pairing key with no browser waiting to pair; ErrOtherCode is one on a key whose code is
// not the one the waiting browser shows (the key changed under the press).
var (
	ErrNoPairing = errors.New("no browser is waiting to pair")
	ErrOtherCode = errors.New("the browser waiting to pair shows another code")
)

// Pairing is a browser waiting to pair with the deck: the six digits it shows ("123 456"), and what it runs in.
type Pairing struct {
	Code    string `json:"code"`
	Browser string `json:"browser"`
}

// Runner runs a program and returns its combined output. Tests replace it.
type Runner func(ctx context.Context, name string, args ...string) ([]byte, error)

// SystemRun runs real programs, without a shell.
func SystemRun(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).CombinedOutput() // #nosec G204 -- fixed tool paths; scripts built from checked ids only
}

// Poller keeps State fresh. Run it in a goroutine; read with State.
type Poller struct {
	cfg   *config.Config
	run   Runner
	front func() string // the front app's name, from the hub; nil: unknown
	kick  func()        // called when the state changed
	now   func() time.Time

	mu    sync.Mutex
	st    State
	next  map[string]time.Time // when each read runs next
	want  chan string
	seenF map[string]time.Time // browser and tab id -> when it was last the tab in front
	// openedF: browser, tab id and address -> when the deck first saw that tab there
	openedF map[string]time.Time
	tabsOf  map[string]browserTabs // each browser's last read, by app name (under mu)
	calls   CallSource

	awsCLI   func() string   // the AWS CLI's path; "" when it is not installed
	awsRoles func() []string // the profiles to check
	busy     map[string]bool // reads running now (under mu)
	again    map[string]bool // reads asked for by name while they ran: they run once more

	awsMisses  int              // role reads in a row that some role could not answer (awsNext; on the aws read's goroutine)
	signIn     func() time.Time // when the AWS sign-in ends, from the hub; nil: not followed (see SetSignIn)
	signInSeen time.Time        // the end time Poll last saw (under mu)

	only map[string]bool // when set, the only reads that run (see Only)

	quiet func() bool // whether nobody can see the deck (see SetQuiet); nil: never

	ax        func(pid int, title string) ([]string, error) // a window's web page's button labels (axLabels)
	axPress   func(pid int, title, label string) error      // press one of them (axPress)
	audio     func() ([]string, bool)                       // the bundle ids taking audio input, and whether the Mac can say (audioInputs)
	granolaAt []string                                      // where Granola may be installed (granolaPlaces)

	logf func(format string, args ...any) // the deck's log (see SetLog); nil: none (under mu)
}

// SetLog gives the poller the deck's log, for what is worth keeping from a read: Zoom's Meeting menu names.
func (p *Poller) SetLog(f func(format string, args ...any)) {
	p.mu.Lock()
	p.logf = f
	p.mu.Unlock()
}

// Cadences. Reads are cheap (one lsappinfo, pgrep or osascript each), but a call's controls must feel immediate.
const (
	slackEvery     = 5 * time.Second
	tabsFrontEvery = 3 * time.Second // while the browser is in front: which tab you are on
	tabsEvery      = 10 * time.Second
	callEvery      = 3 * time.Second
	refusedEvery   = time.Minute // a read macOS or the app refused: ask again this often
	awsEvery       = 10 * time.Minute
	quietEvery     = time.Minute // while nobody can see the deck (SetQuiet): the most often a read runs
)

// scripted are the reads that run AppleScript: none runs while nobody can see the deck (SetQuiet).
var scripted = map[string]bool{"browser": true, "call": true, "mic": true}

// New makes a poller. front may be nil.
func New(cfg *config.Config, run Runner, front func() string, kick func()) *Poller {
	if run == nil {
		run = SystemRun
	}
	p := &Poller{cfg: cfg, run: run, front: front, kick: kick, now: time.Now, next: map[string]time.Time{},
		want: make(chan string, 8), seenF: map[string]time.Time{}, openedF: map[string]time.Time{}, tabsOf: map[string]browserTabs{},
		awsCLI: awsCLI, awsRoles: cfg.AWSRoleProfiles,
		busy: map[string]bool{}, again: map[string]bool{},
		audio: audioInputs, granolaAt: granolaPlaces(), ax: axLabels, axPress: axPress}
	return p
}

// CallSource is a call the deck learns about from outside macOS scripting: the deckd calls browser extension
// (package bridge) for Meet and Teams on the web.
//
// A source that pairs with what it hears from may also have Refused() bool: whether something tried to connect
// without the pairing key just now, with nothing paired; and Waiting() (code, browser string, ok bool) with
// Accept(code string) error: a browser waiting for a hold on the deck to pair, and that hold (package bridge has all
// three).
type CallSource interface {
	Call() (Call, bool)      // the call it reports, if any
	Press(ctl Control) error // press one of the call's controls
	Connected() bool         // whether it hears from the browser at all, call or not
}

// SetCalls gives the poller a call source. Call it before Run.
func (p *Poller) SetCalls(c CallSource) { p.calls = c }

// SetQuiet tells the poller when nobody can see the deck: the screen is locked, or no deckd key shows. Reads then run
// at most once a minute and AppleScript not at all (the browser's tabs, the Mac's mic, a call's menu): the reads
// started thousands of programs an hour, locked or not (audit 2026-12-08, lifecycle 10). Refresh brings them back at
// once. Call it before Run.
func (p *Poller) SetQuiet(quiet func() bool) { p.quiet = quiet }

func (p *Poller) quietNow() bool { return p.quiet != nil && p.quiet() }

// SetSignIn gives the poller the AWS sign-in's end time, as the hub reads it from the SSO token cache. When it moves
// later while a role reads SIGNED OUT or CAN'T CHECK, the roles are read again at once, so after a sign-in (from the
// deck or from Terminal) the role keys follow within a second, not at the next 10-minute read. Call it before Run.
func (p *Poller) SetSignIn(until func() time.Time) { p.signIn = until }

// followSignIn asks for the AWS read when the sign-in's end time moved later over roles that could not answer.
func (p *Poller) followSignIn() {
	if p.signIn == nil {
		return
	}
	until := p.signIn()
	p.mu.Lock()
	moved := !p.signInSeen.IsZero() && until.After(p.signInSeen)
	if until.After(p.signInSeen) {
		p.signInSeen = until
	}
	stale := false
	for _, r := range p.st.AWS.Roles {
		stale = stale || r.Err == "SIGNED OUT" || r.Err == "CAN'T CHECK"
	}
	p.mu.Unlock()
	if moved && stale {
		p.ask("aws")
	}
}

// State returns a copy of the latest state.
func (p *Poller) State() State {
	p.mu.Lock()
	defer p.mu.Unlock()
	st := p.st
	st.Browser.Tabs = append([]Tab(nil), p.st.Browser.Tabs...)
	st.Browser.Browsers = append([]BrowserRead(nil), p.st.Browser.Browsers...)
	st.AWS.Roles = append([]Role(nil), p.st.AWS.Roles...)
	return st
}

// Refresh reads the named parts now ("browser", "call", "slack", "aws", "mic").
func (p *Poller) Refresh(names ...string) {
	for _, n := range names {
		select {
		case p.want <- n:
		default:
		}
	}
}

// Only limits the poller to the named reads; the others never run. `deckd frame` runs from a shell, where reading the
// browser's tabs or Zoom's menu would make macOS ask on the shell's behalf; the Slack badge, the Mac's input level and
// the AWS roles need no permission.
func (p *Poller) Only(names ...string) *Poller {
	p.only = map[string]bool{}
	for _, n := range names {
		p.only[n] = true
	}
	return p
}

// Run reads until ctx ends.
func (p *Poller) Run(ctx context.Context) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	p.Poll(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case n := <-p.want:
			p.ask(n)
			p.Poll(ctx)
		case <-tick.C:
			p.Poll(ctx)
		}
	}
}

// read is one app source. Each runs on its own goroutine, so a slow one never holds up another: Dia's tab list hung
// for its full 8 seconds every 10 while macOS's "control Dia?" question waited unanswered, and 11 AWS roles take 5.7
// seconds to check (both measured 2026-12-08), while a call's keys are read every 3 seconds. run returns whether the
// state changed and when the source is next due. kind is what Only, Refresh and the tools name it by ("browser" for
// each browser's read); "" means the name.
type read struct {
	name string
	run  func(ctx context.Context, now time.Time) (changed bool, next time.Duration)
	kind string
}

// kindOf is the name a read goes by in Only, Refresh and the tool switches.
func (r read) kindOf() string {
	if r.kind != "" {
		return r.kind
	}
	return r.name
}

func (p *Poller) reads() []read {
	out := []read{
		{name: "slack", run: func(ctx context.Context, now time.Time) (bool, time.Duration) { return p.readSlack(ctx), slackEvery }},
		{name: "badges", run: func(ctx context.Context, now time.Time) (bool, time.Duration) { return p.readBadges(ctx), slackEvery }},
	}
	for _, app := range TabBrowsers(p.cfg.TabBrowsers()) { // one read per browser, so each keeps its own pace
		out = append(out, read{name: "browser " + app, kind: "browser", run: func(ctx context.Context, now time.Time) (bool, time.Duration) {
			inFront := false
			if p.front != nil {
				f := p.front()
				inFront = f != "" && f == app
			}
			changed, refused := p.readTabs(ctx, app, inFront, now)
			switch {
			case refused:
				return changed, refusedEvery
			case inFront:
				return changed, tabsFrontEvery
			}
			return changed, tabsEvery
		}})
	}
	return append(out, []read{
		{name: "call", run: func(ctx context.Context, now time.Time) (bool, time.Duration) {
			changed, refused := p.readCall(ctx, now)
			if refused {
				return changed, refusedEvery
			}
			return changed, callEvery
		}},
		{name: "aws", run: func(ctx context.Context, now time.Time) (bool, time.Duration) {
			changed := p.readAWS(ctx, now)
			return changed, p.awsNext()
		}},
		{name: "mic", run: func(ctx context.Context, now time.Time) (bool, time.Duration) {
			if p.cfg.Console {
				return p.readMic(ctx), 2 * time.Second
			}
			return p.readMic(ctx), micEvery
		}},
		{name: "granola", run: func(ctx context.Context, now time.Time) (bool, time.Duration) {
			return p.readGranola(ctx, now), granolaEvery
		}},
	}...)
}

// ask is Refresh's work, done on Run's goroutine, for every read of that kind ("browser" is each browser's): a read
// running now runs once more when it ends, so it cannot report the state from before the press; any other read is
// due at once. The check and the mark share one lock, so a read ending in between cannot swallow the ask.
func (p *Poller) ask(kind string) {
	for _, r := range p.reads() {
		if r.kindOf() != kind {
			continue
		}
		p.mu.Lock()
		if p.busy[r.name] {
			p.again[r.name] = true
		} else {
			p.next[r.name] = time.Time{}
		}
		p.mu.Unlock()
	}
}

// Poll starts every read that is due and not already running, each on its own goroutine, and returns at once. A
// running read is left alone: a tick never starts it twice, and a Refresh while it runs is marked by ask. Run calls
// Poll every second; tests call it with a fake clock.
func (p *Poller) Poll(ctx context.Context) {
	p.followSignIn()
	now := p.now()
	quiet := p.quietNow()
	for _, r := range p.reads() {
		p.mu.Lock()
		switch {
		case p.only != nil && !p.only[r.kindOf()]:
		case quiet && scripted[r.kindOf()]: // waits for the deck to be seen; a Refresh then runs it at once
		case !p.cfg.ToolOn(readTool[r.kindOf()]) && readTool[r.kindOf()] != "": // a tool that is off is never read
		case p.busy[r.name]:
		case !now.Add(tickSlack).Before(p.next[r.name]):
			p.busy[r.name] = true
			go p.runRead(ctx, r, now)
		}
		p.mu.Unlock()
	}
}

// readTool names the tool a read belongs to (config.Config.ToolOn). The call and the Mac's mic are read for everyone:
// a call's keys show only while you are in one.
var readTool = map[string]string{"slack": "slack", "browser": "browser", "aws": "aws"}

// tickSlack lets a read run on the tick just before it is due: Run ticks every second, so a 3-second read would
// otherwise slip to 4 whenever a tick lands a moment early.
const tickSlack = 200 * time.Millisecond

// runRead runs one read, and once more if it was asked for while it ran (any number of asks make one more run: it
// reads the state after all of them). The next read is due its interval after this one began (began is the tick that
// started it), as the cadences mean.
func (p *Poller) runRead(ctx context.Context, r read, began time.Time) {
	for first := true; ; first = false {
		if !first {
			began = p.now()
		}
		changed, next := false, refusedEvery // a read that panics is tried again after a while
		safe.Do("apps "+r.name, func() { changed, next = r.run(ctx, began) })
		if next < quietEvery && p.quietNow() {
			next = quietEvery
		}
		if changed && p.kick != nil {
			p.kick()
		}
		p.mu.Lock()
		p.next[r.name] = began.Add(next)
		again := p.again[r.name] && ctx.Err() == nil
		p.again[r.name] = false
		if !again {
			p.busy[r.name] = false
			p.mu.Unlock()
			return
		}
		p.mu.Unlock()
	}
}

// refusal reads an osascript failure: ALLOW when macOS refused Apple Events (Automation), ACCESSIBILITY when UI
// scripting was refused, else FAILED. System Events gives -1719 both for a refused assistive access and for
// "Invalid index" (a menu or item that is not there), so only the words or -25211 mean Accessibility (audit
// 2026-12-08).
func refusal(out []byte, err error) string {
	s := string(out)
	if err != nil {
		s += " " + err.Error()
	}
	switch {
	case strings.Contains(s, "-1743") || strings.Contains(s, "Not authorized to send Apple events"):
		return "ALLOW"
	case strings.Contains(s, "-25211") || strings.Contains(s, "assistive access"):
		return "ACCESSIBILITY"
	}
	return "FAILED"
}

// asString quotes s as an AppleScript string literal.
func asString(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

const osascript = "/usr/bin/osascript"
