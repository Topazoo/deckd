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
package apps

import (
	"context"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/intake/safe"
)

// State is everything the apps said at their last reads.
type State struct {
	Browser Tabs   `json:"browser"`
	Call    Call   `json:"call"`
	Slack   Slack  `json:"slack"`
	AWS     AWS    `json:"aws"`
	MacMic  MacMic `json:"macMic"`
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
	seenF map[string]time.Time // tab id -> when it was last the tab in front
	calls CallSource
}

// Cadences. Reads are cheap (one lsappinfo, pgrep or osascript each), but a call's controls must feel immediate.
const (
	slackEvery     = 5 * time.Second
	tabsFrontEvery = 3 * time.Second // while the browser is in front: which tab he is on
	tabsEvery      = 10 * time.Second
	callEvery      = 3 * time.Second
	refusedEvery   = time.Minute // a read macOS or the app refused: ask again this often
	awsEvery       = 10 * time.Minute
)

// New makes a poller. front may be nil.
func New(cfg *config.Config, run Runner, front func() string, kick func()) *Poller {
	if run == nil {
		run = SystemRun
	}
	p := &Poller{cfg: cfg, run: run, front: front, kick: kick, now: time.Now, next: map[string]time.Time{},
		want: make(chan string, 8), seenF: map[string]time.Time{}}
	return p
}

// CallSource is a call the deck learns about from outside macOS scripting: the deckd calls browser extension
// (package bridge) for Meet and Teams on the web.
type CallSource interface {
	Call() (Call, bool)      // the call it reports, if any
	Press(ctl Control) error // press one of the call's controls
}

// SetCalls gives the poller a call source. Call it before Run.
func (p *Poller) SetCalls(c CallSource) { p.calls = c }

// State returns a copy of the latest state.
func (p *Poller) State() State {
	p.mu.Lock()
	defer p.mu.Unlock()
	st := p.st
	st.Browser.Tabs = append([]Tab(nil), p.st.Browser.Tabs...)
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
			p.mu.Lock()
			p.next[n] = time.Time{}
			p.mu.Unlock()
			p.Poll(ctx)
		case <-tick.C:
			p.Poll(ctx)
		}
	}
}

// Poll runs every read that is due. Run calls it; tests call it with a fake clock.
func (p *Poller) Poll(ctx context.Context) {
	now := p.now()
	changed := false
	due := func(name string) bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		return !now.Before(p.next[name])
	}
	after := func(name string, d time.Duration) {
		p.mu.Lock()
		p.next[name] = now.Add(d)
		p.mu.Unlock()
	}
	frontApp := ""
	if p.front != nil {
		frontApp = p.front()
	}
	if due("slack") {
		safe.Do("apps slack", func() { changed = p.readSlack(ctx) || changed })
		after("slack", slackEvery)
	}
	if due("browser") {
		var refused bool
		safe.Do("apps browser", func() {
			var c bool
			c, refused = p.readTabs(ctx, frontApp != "" && frontApp == p.cfg.Browser, now)
			changed = c || changed
		})
		switch {
		case refused:
			after("browser", refusedEvery)
		case frontApp != "" && frontApp == p.cfg.Browser:
			after("browser", tabsFrontEvery)
		default:
			after("browser", tabsEvery)
		}
	}
	if due("call") {
		var refused bool
		safe.Do("apps call", func() {
			var c bool
			c, refused = p.readCall(ctx, now)
			changed = c || changed
		})
		if refused {
			after("call", refusedEvery)
		} else {
			after("call", callEvery)
		}
	}
	if due("aws") {
		safe.Do("apps aws", func() { changed = p.readAWS(ctx, now) || changed })
		after("aws", awsEvery)
	}
	if due("mic") {
		safe.Do("apps mic", func() { changed = p.readMic(ctx) || changed })
		after("mic", micEvery)
	}
	if changed && p.kick != nil {
		p.kick()
	}
}

// refusal reads an osascript failure: ALLOW when macOS refused Apple Events (Automation), ACCESSIBILITY when UI
// scripting was refused, else FAILED.
func refusal(out []byte, err error) string {
	s := string(out)
	if err != nil {
		s += " " + err.Error()
	}
	switch {
	case strings.Contains(s, "-1743") || strings.Contains(s, "Not authorized to send Apple events"):
		return "ALLOW"
	case strings.Contains(s, "-25211") || strings.Contains(s, "-1719") || strings.Contains(s, "assistive access"):
		return "ACCESSIBILITY"
	}
	return "FAILED"
}

// asString quotes s as an AppleScript string literal.
func asString(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

const osascript = "/usr/bin/osascript"
