// Package deck runs one Stream Deck MK.2: it turns key events into the press grammar, asks layout for the keys, and
// sends only the images that changed.
//
// Press grammar (critic 3.5): a tap goes or looks; only a hold does. A tap is a release before 0.3 s on a key that
// has a hold, or any release on a key that has none. A hold fires once its time is reached, on the key that names
// the action, with the fill visible; releasing early cancels. No double press, no chords. The first press after
// the away face only wakes the deck.
package device

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/auto"
	"github.com/topazoo/deckd/internal/calendar"
	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/easel"
	"github.com/topazoo/deckd/internal/easelmetrics"
	"github.com/topazoo/deckd/internal/engine/gates"
	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/intake/safe"
	"github.com/topazoo/deckd/internal/layout"
)

const (
	TapMax    = 300 * time.Millisecond // on a key with a hold, a release before this is a tap
	Frame     = 100 * time.Millisecond // at most 10 frames a second
	AwayAfter = 10 * time.Minute       // without keyboard, mouse or a deck press
	FlashFor  = 3 * time.Second
	SentMax   = 2 * time.Minute  // an apply waits this long for Atlantis to report, then says CHECK PR
	ApplyMax  = 10 * time.Minute // ...or this long while Atlantis says the apply is in progress
	SayFor    = 5 * time.Second
	CancelFor = time.Second            // CANCELLED, after a hold let go before it fired
	QuietFor  = time.Second            // the word of an action that succeeded without one (quietWord)
	WordWait  = 150 * time.Millisecond // a success's word waits this long: a key that changes in it shows none
	AnswerFor = 2 * time.Second        // a key's own answer to a press that worked (layout.Key.Answer)
	// DoubleWait is how long a key with a double tap waits after a tap for a second (layout.Key.DoubleTap). Other
	// keys fire at once.
	DoubleWait = 250 * time.Millisecond
	AsideFor   = 1500 * time.Millisecond // SET ASIDE, where the chat was, after the finger lifts
	// BackLook is how long after a PREVIOUS PROFILE hold deckd looks whether the deck left its profile.
	BackLook = 2 * time.Second
)

// Outcome is what an action did (layout.Outcome, kept here under its old name).
type Outcome = layout.Outcome

// Config wires the runtime to the world. Every func is called from the runtime's own goroutine except Perform,
// which runs on its own goroutine per action.
type Config struct {
	Metrics *easelmetrics.Manager
	Send    func(msg any) error
	Backlog func() int // how many messages still wait to go to the app; nil: never behind
	Draw    func(face.Key) ([]byte, error)
	// DrawSmall draws a key at a Stream Deck MK.2's own size (render.DevicePixels), used while every Stream Deck
	// connected is one deckd's profile is made for (device.fits); nil: Draw always.
	DrawSmall func(face.Key) ([]byte, error)
	// PictureClock is where a key's picture is at t seconds into the deck's motion, and whether it moves at all
	// (pictures.Store.Clock); nil: a key with a picture plays as AnimPlay says.
	PictureClock func(k face.Key, t float64) (phase float64, moves bool)
	Snap         func() live.Snapshot
	Perform      func(ctx context.Context, a layout.Action, hold bool) Outcome // hold: it came from a completed hold
	Now          func() time.Time
	Idle         func() (idle time.Duration, locked bool) // nil: never away
	Log          func(format string, args ...any)
	Memory       *layout.Memory
	Cfg          *config.Config
	Layout       func(layout.Input) [layout.N]layout.Key // default layout.Layout; tests and other layouts replace it
	Ext          func() map[string]any                   // data from extension sources (script tiles), by name
	Apps         func() apps.State                       // the desktop apps (package apps); nil: none
	Auto         func() auto.State                       // auto-approve (package auto); nil: none
	Calendar     func() calendar.State                   // meetings (package calendar); nil: none
	Clip         func() string                           // reads the clipboard; called only on a tap of a copied-link start
	Awake        func(now time.Time) time.Time           // when KEEP AWAKE's caffeinate ends; nil or zero: not running
	Sent         func(i int, png []byte)                 // after key i's picture went to the app (deckd mirrors it to a file)
	Plugin       string                                  // the id the app started the plugin with (-pluginUUID): switchToProfile's context
	Profile      string                                  // the profile the plugin's manifest bundles (bundle.ProfileName); "": never ask for it
	Spectrum     SpectrumInput                           // only on a physical console, never a preview

	// Quiet is told when nobody can see the deck (the screen is locked, or no deckd key shows: another profile, or
	// the device asleep or unplugged), with why, and when it is seen again (why ""). deckd's reads slow down in
	// between. Called outside the runtime's lock; nil: not told.
	Quiet func(quiet bool, why string)

	// Relaunch ends this run so the Stream Deck app starts deckd again, with why for the log; nil: never. See HandBack.
	Relaunch func(why string)

	// LeaveAlone is the devices the last run handed over as showing another profile when it started deckd again
	// (OnOtherProfiles): this run does not ask for deckd's profile on them.
	LeaveAlone []string
}

// ProfileWait is how long after a device connects the deck waits for one of its keys before it asks for its profile.
const ProfileWait = 30 * time.Second

// HandBack is how long a deck that left while showing deckd's keys waits, once it is back, for the app to hand them
// back (willAppear) before it asks to be started again (Config.Relaunch).
const HandBack = 5 * time.Second

// device is a Stream Deck the app said is connected.
type device struct {
	name  string
	fits  bool      // 5 x 3 keys: deckd's profile is made for it
	size  string    // its keys, "8 x 4", for the log
	askAt time.Time // when to ask for deckd's profile if none of its keys has shown; zero: not waiting
}

type press struct {
	ctx   string // the key it is on: only its own key up ends it
	at    time.Time
	key   layout.Key // frozen at the press
	armed bool       // its hold may fire
	fired bool
	wake  bool // this press only woke the deck
	stale bool // the key changed what it is just before the press: the press was meant for the key before it
	stop  string
}

type flash struct {
	word  string
	why   string // under the word in place of the key's subject (NOT MERGED, then BEHIND MAIN)
	ok    bool
	busy  bool // under way: drawn with a turning ring
	until time.Time
	// A success's word shows only while its key still says what it said when pressed (look, lookOf), from a
	// WordWait after the result: a press that changed its key (a count, a game's cell) has that change for its answer,
	// and DONE over it hid the answer (2026-12-11). A key that stays as it was still says what happened.
	from time.Time
	look string
	// start is when the word began to show: a success's check draws itself in its key from then, over
	// face.AnswerDraw (face.AnimAnswer).
	start time.Time
	// image is the key's own answer (layout.Key.Answer), shown where its icon was from start, in place of the check;
	// it shows at once and whatever the press did to the key, as its key asked for it.
	image string
}

// lookOf is what a key says, for telling whether a press changed it: its words, icon, picture, colour and marks,
// without what moves on its own (an age, a countdown, a frame of an animation, a hold's fill).
func lookOf(f face.Key) string {
	pct := -1
	if f.Pct != nil {
		pct = *f.Pct
	}
	return fmt.Sprintf("%d|%s|%s|%q|%s|%s|%s|%s|%s|%s|%s|%v|%v|%d|%v|%s|%s|%s|%v", f.Kind, f.Head, f.Name, f.Lines, f.State,
		f.Lane, f.Icon, f.Image, f.Mark, f.Badge, f.Subject, f.Title, f.Quote, pct, f.Bars, f.Verb, f.Ref, f.Refusal, f.Dim)
}

// isGate says whether a is a merge or an apply: the deck's own (gate) or typed into the chat that asked for it
// (gateInChat). Both say MERGING or APPLYING while they run and show their result the same way.
func isGate(a *layout.Action) bool {
	return a != nil && (a.Kind == "gate" || a.Kind == "gateInChat")
}

// busyWord is what a key says while its hold's action runs.
func busyWord(a *layout.Action) string {
	switch {
	case a == nil:
		return "WORKING"
	case isGate(a) && a.Gate != nil && a.Gate.Kind == "apply":
		return "APPLYING"
	case isGate(a):
		return "MERGING"
	case a.Kind == "awake":
		return "STARTING"
	case a.Kind == "sso":
		return "IN BROWSER"
	case a.Kind == "call":
		switch a.Text + " " + a.Want {
		case "mic off":
			return "MUTING"
		case "mic on":
			return "UNMUTING"
		case "cam off":
			return "STOPPING"
		case "cam on":
			return "STARTING"
		case "hand up":
			return "RAISING"
		case "hand down":
			return "LOWERING"
		}
		return "SENDING"
	}
	return "RUNNING"
}

// quietWord is what a key says for a second after its action succeeded without a word of its own: a tap that
// brought a window forward left the key as it was (33 of 40 actions in a day), and a press that seemed to do nothing
// was pressed again (audit 2026-12-08). An action kind an extension adds says DONE.
func quietWord(kind string) string {
	switch kind {
	case "raise", "tab", "app", "callfront":
		return "IN FRONT"
	case "url", "file", "slack", "settings":
		return "OPENED"
	}
	return "DONE"
}

// doneAtOnce is the word of a hold that is done the moment it fires (deck memory only): shown as done, not as
// under way with a turning ring, which read RUNNING on a chat that had already left home (audit 2026-12-08).
func doneAtOnce(a *layout.Action) string {
	if a != nil && a.Kind == "later" {
		return "SET ASIDE"
	}
	return ""
}

// showsRunning is an action whose key shows a turning ring and its busy word while it runs: a hold, or a call press,
// which waits up to two seconds for the call to report (actions.callControl).
func showsRunning(a *layout.Action, key layout.Key) bool {
	return a == key.Hold || a.Kind == "call"
}

type pending struct {
	index  int
	key    layout.Key
	since  time.Time
	prs    []string
	gate   *gates.Gate
	signIn bool      // an AWS sign-in, settled when a later sign-in shows than sso
	sso    time.Time // the sign-in's end when the tap was made
}

// SignInMax is how long a sign-in key waits in flight for the sign-in to show before it lets go.
const SignInMax = 10 * time.Minute

// Runtime is the deck's state. All methods are safe to call from any goroutine.
type Runtime struct {
	tracker    layout.PageTracker
	boards     easel.Store
	homeEasel  string // newest eligible drawing waiting for a safe return to Home
	callActive bool   // provider snapshot used for the last console layout
	releasing  int    // gestures between key release and action dispatch
	cfg        Config
	mu         sync.Mutex
	ctxAt      map[string]int // the app's context for a key -> its place
	// atCtx is the contexts showing each place, one for each device: two decks on deckd's profile both show every key.
	// With one context for each place, the second deck's keys took the first's places and the first went dead (audit
	// 2026-12-08, lifecycle 9).
	atCtx     [layout.N][]string
	ctxDev    map[string]string // context -> the device it is on
	sent      map[string]string // context -> hash of the face last sent to it
	keys      [layout.N]layout.Key
	identAt   [layout.N]time.Time
	timedHome time.Time // when a page last went home on its own (ViewTimeout), not by a press
	press     [layout.N]*press
	view      layout.View
	flashes   map[string]flash       // by ident
	gauges    map[string]*gaugeShown // what each key's gauge shows as it eases to its value, by ident (glide)
	taps      map[int]pendingTap     // a tap on a key with a double tap, waiting DoubleWait for a second, by place
	says      map[int]sayFace
	inflight  map[string]bool // one shot: idents with an action running or waiting for its read-back
	pend      map[string]pending
	stack     []layout.View // the pages BACK returns to, the last on top
	popAt     time.Time     // after a merge, the PR page goes back to the list once its result has shown
	moving    int           // the fastest frame rate of a key on the deck that moves; 0: none (the motion clock stops)
	frames    animCount     // moving keys' frames sent and dropped since it last logged them
	popFrom   layout.View
	lastPress time.Time
	away      bool
	locked    bool
	quiet     bool        // as last told to cfg.Quiet: the screen is locked or no deckd key shows (tellQuiet)
	idling    atomic.Bool // an idle read is running (checkIdleSoon)
	idleAt    time.Time
	started   time.Time
	animAt    time.Time            // when the motion clock last started (clockStarts); its ticks are animAt plus whole animEvery
	animEvery time.Duration        // the motion clock's period; 0 while it is stopped
	tickAt    time.Time            // the motion clock's last tick, where it falls on its grid (tick): moving keys are drawn at it
	tickN     int64                // which tick of the grid that was, to count ticks that came twice or were missed
	startSaid bool                 // the line 30 s after start, when no device was named, is written
	devices   map[string]*device   // connected, by the app's id
	shownOn   map[string]bool      // devices that showed one of the deck's keys this run
	askedOn   map[string]bool      // devices asked for deckd's profile this run
	gone      map[string]bool      // devices that disconnected while showing deckd's keys
	backAt    map[string]time.Time // ...and connected again then, waiting for the app to hand the keys back (HandBack)
	backTry   *profileTry          // a PREVIOUS PROFILE hold, waiting to see whether the deck left (checkProfileBack)
	waitSaid  bool                 // the line that a start again waits for an action is written
	again     bool                 // a start again was asked for
	dirty     chan struct{}
	actions   chan func()
	running   sync.WaitGroup // actions started and not yet queued for their follow-up (Settle)

	spectrumOwner string // context that held Start, including while waiting on permission
}

type sayFace struct {
	f     face.Key
	until time.Time
	// ident is the key that said it. When the keys move under it (an approved run leaves COMMANDS, a merged chat leaves
	// home's row), another key sits below the words: a press there cannot be meant for that key, which nobody has
	// seen yet, so it does nothing, and the key counts as shown only once the words go.
	ident string
	// on is when the page they were said on was entered (View.Entered, which every change of page sets): the words
	// end with their page. After BACK, or the return to the list after a merge, they stayed over a key of a page they
	// had nothing to do with, and that key took no press.
	on time.Time
}

// New makes a runtime.
func New(cfg Config) *Runtime {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Log == nil {
		cfg.Log = func(string, ...any) {}
	}
	if cfg.Memory == nil {
		cfg.Memory = layout.NewMemory()
	}
	if cfg.Layout == nil {
		cfg.Layout = layout.Layout
	}
	r := &Runtime{cfg: cfg, ctxAt: map[string]int{}, ctxDev: map[string]string{}, sent: map[string]string{},
		flashes: map[string]flash{}, gauges: map[string]*gaugeShown{}, taps: map[int]pendingTap{}, says: map[int]sayFace{}, inflight: map[string]bool{},
		pend: map[string]pending{}, dirty: make(chan struct{}, 1), actions: make(chan func(), 64),
		devices: map[string]*device{}, shownOn: map[string]bool{}, askedOn: map[string]bool{},
		gone: map[string]bool{}, backAt: map[string]time.Time{}}
	r.view = layout.View{Name: "home", Entered: cfg.Now()}
	r.quiet = true // no key shows until the app says one does
	r.started = cfg.Now()
	r.lastPress = cfg.Now()
	for _, id := range cfg.LeaveAlone {
		r.askedOn[id] = true
	}
	if len(cfg.LeaveAlone) > 0 {
		cfg.Log("keys: the last run left %d Stream Deck(s) on another profile; deckd does not ask for its own on them", len(cfg.LeaveAlone))
	}
	return r
}

// profileTry is a PREVIOUS PROFILE hold: the deck it asked for, the key it came from, and when to look.
type profileTry struct {
	dev, ident string
	key        int
	at         time.Time
}

// checkProfileBack looks, BackLook after a PREVIOUS PROFILE hold, whether the deck left deckd's profile. One whose
// keys still show stayed: the app had no profile on record before deckd's (seen 3 of 3 holds on 2026-12-12, on a deck
// whose own profile is deckd's), and a plugin may switch only to the profiles it ships, never to yours (Elgato's
// SDK). So the key says so, and the Stream Deck app comes forward, where you pick one.
func (r *Runtime) checkProfileBack(now time.Time) {
	r.mu.Lock()
	t := r.backTry
	if t == nil || now.Before(t.at) {
		r.mu.Unlock()
		return
	}
	r.backTry = nil
	stayed := false
	for _, d := range r.ctxDev {
		stayed = stayed || d == t.dev
	}
	if stayed {
		r.says[t.key] = sayFace{f: sayOf([]string{"NO PROFILE", "TO GO BACK TO:", "OPENING THE APP"}), until: now.Add(SayFor),
			ident: t.ident, on: r.view.Entered}
	}
	r.mu.Unlock()
	if !stayed {
		return
	}
	r.cfg.Log("keys: the deck stayed on deckd's profile, with no profile on record before it; bringing the Stream Deck app forward")
	go r.perform(context.Background(), layout.Action{Kind: "streamdeckApp", Label: "open the Stream Deck app to pick a profile"}, true)
	r.Kick()
}

// OnOtherProfiles is the connected devices that show none of deckd's keys: on a profile the person or a Smart Profile
// chose. When deckd starts itself again (a settings change, a new time zone, a deck the app did not hand back), it
// hands these to the next run (Config.LeaveAlone), which would otherwise ask for deckd's profile over theirs 30 s in
// (review of 2026-12-12). A device that showed deckd's keys is not handed over: if they do not come back, the next
// run still asks, as after a relaunch that left the deck blank for hours (2026-12-08).
func (r *Runtime) OnOtherProfiles() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	shows := map[string]bool{}
	for _, id := range r.ctxDev {
		shows[id] = true
	}
	var out []string
	for id := range r.devices {
		if !shows[id] {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// Kick asks for a new frame soon (a snapshot changed).
func (r *Runtime) Kick() {
	select {
	case r.dirty <- struct{}{}:
	default:
	}
}

// Run draws frames until ctx ends: on every kick, every Frame while a key is held, and every second otherwise.
func (r *Runtime) Run(ctx context.Context) {
	defer func() {
		r.mu.Lock()
		r.stopSpectrum()
		r.cfg.Spectrum = nil
		r.mu.Unlock()
	}()
	tick := time.NewTicker(Frame)
	defer tick.Stop()
	anim := time.NewTicker(time.Hour) // the motion clock: it runs only while a key moves, at that key's rate
	anim.Stop()
	defer anim.Stop()
	animRate := 0
	last := time.Time{}
	idleT := time.NewTicker(5 * time.Second)
	defer idleT.Stop()
	r.checkIdle()
	for {
		select {
		case <-ctx.Done():
			return
		case f := <-r.actions:
			f()
		case <-idleT.C:
			r.checkIdleSoon()
		case <-r.dirty:
			r.frame()
			last = r.cfg.Now()
		case <-tick.C:
			if r.holding() || r.cfg.Now().Sub(last) >= r.layoutInterval() {
				r.frame()
				last = r.cfg.Now()
			}
		case <-anim.C:
			r.AnimFrame()
		}
		if rate := r.Moving(); rate != animRate {
			r.clockStarts(r.cfg.Now(), rate)
			if rate > 0 {
				anim.Reset(time.Second / time.Duration(rate))
			} else {
				anim.Stop()
			}
			animRate = rate
		}
	}
}

func (r *Runtime) holding() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, p := range r.press {
		if p != nil && p.armed && !p.fired {
			return true
		}
		if p != nil && !p.wake && !p.stale && p.key.Hold == nil && p.key.NoHold != nil {
			return true // its why shows once the press passes a tap: draw on the tick, not on the next change
		}
	}
	return false
}

// noHoldFace is a key that cannot hold now, held: its face with why as a passing word (CAN'T RUN, then CHAT IS BUSY).
func noHoldFace(k layout.Key) face.Key {
	f := k.Face
	f.Flash, f.FlashOK, f.FlashBusy, f.Subject = k.NoHold.Word, false, false, k.NoHold.Why
	return f
}

// noHoldWhy is why key k cannot hold now, or "" when it can or says nothing.
func noHoldWhy(k layout.Key) string {
	if k.NoHold == nil {
		return ""
	}
	return k.NoHold.Why
}

// checkIdleSoon reads the idle time on a goroutine of its own, and not while the last read runs. The read runs ioreg
// twice, about 50 ms, which held up the loop and the motion clock with it: a video missed 2 to 7 frames in ten seconds,
// a stutter every five (2026-12-12).
func (r *Runtime) checkIdleSoon() {
	if !r.idling.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer r.idling.Store(false)
		r.checkIdle()
	}()
}

func (r *Runtime) checkIdle() {
	if r.cfg.Idle == nil {
		return
	}
	idle, locked := r.cfg.Idle()
	r.mu.Lock()
	now := r.cfg.Now()
	r.idleAt = now.Add(-idle)
	if r.locked && !locked {
		// The lock lifted: he is back. Away is sticky (a frame keeps it), so it is cleared here and the faces come
		// back without a press; it used to wait for a press that only woke the deck (audit 2026-12-08).
		r.away = false
	}
	r.locked = locked
	if locked {
		r.homeEasel = ""
	}
	r.mu.Unlock()
	r.tellQuiet()
	r.Kick()
}

// tellQuiet tells cfg.Quiet when nobody can see the deck any more, or can again: the screen is locked, or no deckd key
// shows. Each change is told once.
func (r *Runtime) tellQuiet() {
	r.mu.Lock()
	quiet, why := r.locked, "the screen is locked"
	if !quiet && len(r.ctxAt) == 0 {
		quiet, why = true, "no deckd key shows"
	}
	if !quiet {
		why = ""
	}
	tell := r.cfg.Quiet
	changed := quiet != r.quiet
	r.quiet = quiet
	if quiet {
		r.stopSpectrum()
	}
	r.mu.Unlock()
	if changed && tell != nil {
		tell(quiet, why)
	}
}

// awayNow: the screen is locked, or nobody touched keyboard, mouse or deck for AwayAfter, outside a call (inCall).
func (r *Runtime) awayNow(now time.Time) bool {
	if r.cfg.Idle == nil {
		return false
	}
	if r.locked {
		return true
	}
	if r.inCall() {
		return false
	}
	last := r.lastPress
	if r.idleAt.After(last) {
		last = r.idleAt
	}
	return now.Sub(last) >= AwayAfter
}

// inCall: a call's keys are on the deck. In a call he may listen for ten minutes or more without touching keyboard,
// mouse or deck, and those keys are what he presses then, so quiet time is not away: the faces keep showing the mic
// and the first press acts. A locked screen is still away.
func (r *Runtime) inCall() bool {
	if r.callActive && r.cfg.Cfg.EaselEnabled() {
		return true
	}
	for _, k := range r.keys {
		if strings.HasPrefix(k.Ident, "call:") {
			return true
		}
	}
	return false
}

// dropCtx forgets a key the app no longer shows, and a press on it (under mu).
func (r *Runtime) dropCtx(c string) {
	i, ok := r.ctxAt[c]
	if !ok {
		return
	}
	if r.spectrumOwner == c {
		r.stopSpectrum()
	}
	delete(r.ctxAt, c)
	delete(r.ctxDev, c)
	delete(r.sent, c)
	r.atCtx[i] = slices.DeleteFunc(r.atCtx[i], func(x string) bool { return x == c })
	if p := r.press[i]; p != nil && p.ctx == c {
		r.press[i] = nil
	}
}

// Shown is how many of the deck's keys the Stream Deck app has said are on the devices (15 a deck). It stays 0 while
// no device shows deckd's profile: the app announces a key (willAppear) only when its profile is on the device.
func (r *Runtime) Shown() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.ctxAt)
}

// Handle takes one event from the Stream Deck app.
func (r *Runtime) Handle(ev Event) {
	switch ev.Event {
	case "willAppear":
		if ev.Payload.Coordinates == nil {
			return
		}
		i := ev.Payload.Coordinates.Row*layout.Cols + ev.Payload.Coordinates.Column
		if i < 0 || i >= layout.N || ev.Payload.Coordinates.Column >= layout.Cols {
			return
		}
		r.mu.Lock()
		if at, ok := r.ctxAt[ev.Context]; ok && at != i {
			r.dropCtx(ev.Context) // the app moved it
		}
		for _, c := range slices.Clone(r.atCtx[i]) {
			if c != ev.Context && r.ctxDev[c] == ev.Device {
				r.dropCtx(c) // this device's older key at this place
			}
		}
		first := len(r.ctxAt) == 0
		r.shownOn[ev.Device] = true
		delete(r.backAt, ev.Device) // handed back,
		delete(r.gone, ev.Device)   // or before the app says the deck is back
		if _, ok := r.ctxAt[ev.Context]; !ok {
			r.atCtx[i] = append(r.atCtx[i], ev.Context)
		}
		r.ctxAt[ev.Context] = i
		r.ctxDev[ev.Context] = ev.Device
		r.sent[ev.Context] = ""
		r.mu.Unlock()
		if first {
			r.cfg.Log("keys: the device shows deckd's profile")
		}
		r.tellQuiet()
		r.Kick()
	case "willDisappear":
		r.mu.Lock()
		_, had := r.ctxAt[ev.Context]
		r.dropCtx(ev.Context)
		if had {
			r.homeEasel = ""
		}
		gone := had && len(r.ctxAt) == 0
		r.mu.Unlock()
		if gone {
			r.cfg.Log("keys: none shown; the device left deckd's profile, or slept")
		}
		r.tellQuiet()
	case "keyDown":
		r.mu.Lock()
		if _, ok := r.ctxAt[ev.Context]; ok { // a press on one of deckd's keys: the app hands them to this run
			delete(r.backAt, ev.Device)
			delete(r.gone, ev.Device)
		}
		r.mu.Unlock()
		r.keyDown(ev.Context)
	case "keyUp":
		r.keyUp(ev.Context)
	case "deviceDidDisconnect":
		r.mu.Lock()
		name := r.deviceName(ev.Device)
		showing := false
		for _, d := range r.ctxDev {
			showing = showing || d == ev.Device
		}
		if showing {
			r.gone[ev.Device] = true
			r.homeEasel = ""
			r.stopSpectrum()
		}
		delete(r.backAt, ev.Device)
		delete(r.devices, ev.Device)
		r.mu.Unlock()
		if showing {
			r.cfg.Log("device: %s disconnected while showing deckd's keys", name)
		} else {
			r.cfg.Log("device: %s disconnected", name)
		}
	case "systemDidWakeUp", "deviceDidConnect":
		line := "app: the Mac woke"
		r.mu.Lock()
		if ev.Event == "deviceDidConnect" {
			line = r.connected(ev)
		} else {
			r.stopSpectrum()
		}
		clear(r.sent)
		r.mu.Unlock()
		r.cfg.Log("%s", line)
		r.checkIdle()
		r.Kick()
	}
}

func (r *Runtime) keyDown(ctx string) {
	r.mu.Lock()
	wake := r.away || r.awayNow(r.cfg.Now())
	r.mu.Unlock()
	if wake {
		// Read the lock now, not at the next 5-second read: a stale lock sent the deck away again after each press,
		// so every press in the first seconds after unlocking did nothing (audit 2026-12-08).
		r.checkIdle()
	}
	r.mu.Lock()
	defer r.Kick()
	defer r.mu.Unlock()
	i, ok := r.ctxAt[ctx]
	if !ok {
		return
	}
	now := r.cfg.Now()
	p := &press{ctx: ctx, at: now, key: r.keys[i]}
	onHome, covered := false, false
	if wake {
		p.wake = true // the first press after away only wakes: its key showed no words
		r.away = false
	} else if s, ok := r.saying(i, now); ok && s.ident != r.keys[i].Ident {
		// Words a key left still cover this place, and another key has moved in under them: the press was meant
		// for the words, not for a key nobody has seen. It does nothing, and the words stay.
		p.stale, covered = true, true
	} else if now.Sub(r.timedHome) < layout.HomeGuard && !r.identAt[i].Before(r.timedHome) {
		// The page went home on its own a moment ago (ViewTimeout): this press was meant for the page, BACK most
		// likely, and would raise home's chat there and grey it as seen (audit 2026-12-08). It does nothing and
		// the key says the deck is on home.
		p.stale, onHome = true, true
	} else if now.Sub(r.identAt[i]) < layout.TapGuard && !safeMenuPress(p.key) && !macroHint(p.key) {
		// BACK sits where home's first chat sits, so one press too many coming back would open a chat. A key
		// that became something else this recently cannot have been read yet.
		p.stale = true
	} else if k := p.key; k.Hold != nil && k.HoldMs > 0 {
		switch {
		case now.Sub(r.identAt[i]) < layout.HoldGuard && !(k.Face.Console && k.Ident == "back" && k.Hold.Kind == "home"):
			p.stop = "WAIT"
		case r.inflight[k.Ident]:
			p.stop = busyWord(k.Hold) // it is already running: the press shows that, and does nothing
		default:
			p.armed = true
		}
	}
	r.lastPress = now
	if !p.wake && !covered {
		delete(r.says, i) // a new press ends the key's passing word: after a tap's "hold for 1 second", the hold's fill shows
	}
	if onHome {
		r.says[i] = sayFace{f: face.Key{Kind: face.Flat, Name: "ON HOME", State: "PAGE CLOSED", Lane: face.Quiet}, until: now.Add(layout.HomeGuard), ident: p.key.Ident, on: r.view.Entered}
	}
	if r.view.Name == "home" {
		r.cfg.Memory.Press(i, now) // memory knows which keys are spots (a spot never changes owner just after a press)
	}
	r.press[i] = p
}

// A hint has no external effect. A quick tap may always explain a recipe.
// A hold still requires the same visible target throughout the guard period.
func macroHint(k layout.Key) bool {
	return k.Face.Console && k.Hold != nil && k.Hold.Kind == "macro" && k.Tap != nil && k.Tap.Kind == "say" && k.DoubleTap == nil
}

func macroMessage(lines []string) face.Key {
	return face.Key{Kind: face.Flat, Console: true, Icon: "macro-hint", Lines: lines, Lane: face.Work}
}

// Immediate transitions are safe only for local navigation. A switch, a
// foreground app, or a command must still pass the target-change guard.
func safeMenuPress(k layout.Key) bool {
	if !k.Face.Console || k.Tap == nil || k.DoubleTap != nil || (k.Hold != nil && k.Hold.Kind != "home") {
		return false
	}
	switch k.Tap.Kind {
	case "view", "back", "page", "homeMode", "skyMode":
		return true
	}
	return false
}

func (r *Runtime) keyUp(ctx string) {
	r.mu.Lock()
	i, ok := r.ctxAt[ctx]
	if !ok {
		r.mu.Unlock()
		return
	}
	p := r.press[i]
	if p != nil && p.ctx != ctx {
		r.mu.Unlock() // the same place pressed on the other deck: that press is not this key's to end
		return
	}
	r.press[i] = nil
	for _, c := range r.atCtx[i] {
		r.sent[c] = "" // redraw without the fill
	}
	now := r.cfg.Now()
	r.lastPress = now
	var tap *layout.Action
	tapped := false // released as a tap: on a key with a double tap, the first waits for a second, the second runs it
	switch {
	case p != nil && p.fired && doneAtOnce(p.key.Hold) != "":
		// the key it was on has left (a chat set aside leaves home): its word stays a moment where it was
		f := p.key.Face
		f.Flash, f.FlashOK = doneAtOnce(p.key.Hold), true
		r.says[i] = sayFace{f: f, until: now.Add(AsideFor), ident: p.key.Ident, on: r.view.Entered}
	case p == nil || p.wake || p.fired || p.stale:
	case p.key.Ident != "" && r.inflight[p.key.Ident]:
		// its action is running: the press showed that and does nothing
	case p.key.Hold != nil && now.Sub(p.at) >= TapMax:
		// a hold let go early: cancelled, nothing happens, and the key says so (silence read as a dead key)
		if p.stop == "WAIT" && macroHint(p.key) {
			r.says[i] = sayFace{f: macroMessage([]string{"New target", "Try again", "Hold 1s"}), until: now.Add(CancelFor), ident: p.key.Ident, on: r.view.Entered}
		} else if p.armed {
			r.says[i] = sayFace{f: sayOf([]string{"CANCELLED"}), until: now.Add(CancelFor), ident: p.key.Ident, on: r.view.Entered}
		}
	case p.key.Hold == nil && p.key.NoHold != nil && now.Sub(p.at) >= TapMax:
		// a hold on a key that cannot hold now: why stays a moment, and the tap does not fire
		r.says[i] = sayFace{f: noHoldFace(p.key), until: now.Add(SayFor), ident: p.key.Ident, on: r.view.Entered}
	default:
		tap, tapped = p.key.Tap, true
		if p.key.DoubleTap != nil {
			if pt, ok := r.taps[i]; ok && pt.key.Ident == p.key.Ident && now.Before(pt.until) {
				delete(r.taps, i)
				tap = p.key.DoubleTap // the second tap: the key's double tap, not its tap twice
			} else {
				r.taps[i] = pendingTap{key: p.key, until: now.Add(DoubleWait)}
				tap = nil // the first: frame runs it once DoubleWait passes with no second
			}
		}
	}
	if !tapped {
		delete(r.taps, i) // a second press that was held, or came to nothing, takes the waiting tap with it
	}
	key := layout.Key{}
	if p != nil {
		key = p.key
	}
	if tap != nil && (tap.Kind == "meetingMark" || tap.Kind == "copy" && strings.HasPrefix(key.Ident, "meeting:recap:")) {
		// Revalidate against the current app snapshot under the same lock as
		// layout. A new meeting can arrive between a key down and its release.
		onMeeting := r.view.Name == "consolemeeting" || r.view.Name == "call" && r.cfg.Cfg != nil && r.cfg.Cfg.Console
		valid := r.cfg.Apps != nil && !r.away && !r.locked && !r.quiet && onMeeting && r.keys[i].Ident == key.Ident
		if valid {
			state := r.cfg.Apps()
			if tap.Kind == "meetingMark" {
				valid = r.cfg.Memory.MarkMeeting(state, tap.ID, tap.Text, p.at, now)
				if valid {
					r.flashes[key.Ident] = flash{word: "MARKED", ok: true, start: now, until: now.Add(QuietFor)}
				}
				tap = nil // a mark is memory only
			} else {
				// A valid recap proceeds via the ordinary copy handler.
				valid = tap.Text != "" && r.cfg.Memory.MeetingRecap(state, tap.ID, now) == tap.Text
			}
		}
		if !valid {
			tap = nil
			r.flashes[key.Ident] = flash{word: "CHANGED", until: now.Add(QuietFor)}
		}
	}
	if tap != nil {
		r.releasing++
	}
	r.mu.Unlock()
	if tap != nil {
		r.act(i, key, tap)
		r.mu.Lock()
		r.releasing--
		r.mu.Unlock()
	}
	r.Kick()
}

// Frame computes the layout and sends what changed (Run calls it; tests call it with a fake clock).
func (r *Runtime) Frame() { r.frame() }

// Drain runs finished actions' follow-ups now (Run does this; tests call it).
func (r *Runtime) Drain() {
	for {
		select {
		case f := <-r.actions:
			f()
		default:
			return
		}
	}
}

// connected keeps a device the app named, and says what it is for the log. r.mu is held.
func (r *Runtime) connected(ev Event) string {
	d := &device{name: ev.Device}
	if in := ev.DeviceInfo; in != nil {
		if in.Name != "" {
			d.name = in.Name
		}
		d.fits = in.Type == 0 && in.Size.Columns == layout.Cols && in.Size.Rows == layout.N/layout.Cols
		d.size = fmt.Sprintf("%d x %d", in.Size.Columns, in.Size.Rows)
	}
	if !r.shownOn[ev.Device] && !r.askedOn[ev.Device] {
		d.askAt = r.cfg.Now().Add(ProfileWait)
	}
	r.devices[ev.Device] = d
	if r.gone[ev.Device] {
		delete(r.gone, ev.Device)
		r.backAt[ev.Device] = r.cfg.Now()
		return fmt.Sprintf("device: %s is back; waiting %s for the app to hand back deckd's keys", d.name, HandBack)
	}
	if d.size != "" {
		return fmt.Sprintf("device: %s connected, %s keys", d.name, d.size)
	}
	return fmt.Sprintf("device: %s connected", d.name)
}

// deviceName is how the log names a device: the name the app gave it, else its id. r.mu is held.
func (r *Runtime) deviceName(id string) string {
	if d := r.devices[id]; d != nil && d.name != "" {
		return d.name
	}
	if id == "" {
		return "a Stream Deck"
	}
	return id
}

// handBack starts deckd again when a deck that left while showing its keys is back and the app has handed none of
// them back in HandBack. Seen 2026-12-09 with Stream Deck 7.6.1, twice: after the lid closed and opened, the app
// announced no key and sent no press for an hour, until deckd restarted; the restart made the app announce every key
// within half a second, both times. A start again cancels an action under way, so it waits for that to finish.
func (r *Runtime) handBack(now time.Time) {
	if r.cfg.Relaunch == nil {
		return
	}
	r.mu.Lock()
	var due []string
	for id, at := range r.backAt {
		if now.Sub(at) >= HandBack {
			due = append(due, id)
		}
	}
	if len(due) == 0 || r.again {
		r.mu.Unlock()
		return
	}
	slices.Sort(due)
	name := r.deviceName(due[0])
	busy := len(r.inflight) > 0 || r.anyPress()
	say := busy && !r.waitSaid
	r.waitSaid = r.waitSaid || busy
	r.again = !busy
	r.mu.Unlock()
	if busy {
		if say {
			r.cfg.Log("keys: %s is back without deckd's keys; waiting for the action under way before deckd starts again", name)
		}
		return
	}
	why := fmt.Sprintf("the app attached %s again but handed back none of deckd's keys in %s", name, HandBack)
	r.cfg.Log("keys: %s; starting deckd again, which makes the app announce them", why)
	r.cfg.Relaunch(why)
}

// askProfile asks the app, once a run, to show deckd's profile on each connected device that has shown none of its
// keys ProfileWait after it connected. The app announces the keys only while a profile holding them shows, and after
// a relaunch a device can sit on another profile for hours (seen 2026-12-08: 9 of 9 starts, 5 h 46 min). A device that
// has shown a key, or was asked, is left alone for the rest of the run: a profile picked by hand stays, and a declined
// install is not asked again. The app switches only to a profile the plugin's manifest bundles.
func (r *Runtime) askProfile(now time.Time) {
	if r.cfg.Profile == "" {
		return
	}
	type ask struct {
		id string
		d  device
	}
	var asks []ask
	r.mu.Lock()
	for id, d := range r.devices {
		if d.askAt.IsZero() || now.Before(d.askAt) {
			continue
		}
		d.askAt = time.Time{}
		if !r.shownOn[id] && !r.askedOn[id] {
			r.askedOn[id] = true
			asks = append(asks, ask{id, *d})
		}
	}
	none := !r.startSaid && now.Sub(r.started) >= ProfileWait && len(r.devices) == 0 && len(r.ctxAt) == 0
	r.startSaid = r.startSaid || now.Sub(r.started) >= ProfileWait
	r.mu.Unlock()
	if none {
		r.cfg.Log("keys: none shown 30 s after start, and the app named no connected Stream Deck")
	}
	for _, a := range asks {
		if !a.d.fits {
			r.cfg.Log("keys: none shown on %s 30 s after it connected; deckd's profile is for a 5 x 3 Stream Deck, and this one has %s keys", a.d.name, a.d.size)
			continue
		}
		msg := map[string]any{"event": "switchToProfile", "context": r.cfg.Plugin, "device": a.id, "payload": map[string]any{"profile": r.cfg.Profile}}
		if err := r.cfg.Send(msg); err != nil {
			r.cfg.Log("keys: asking for deckd's profile on %s: %v", a.d.name, err)
			continue
		}
		r.cfg.Log("keys: none shown on %s 30 s after it connected; asked the Stream Deck app for deckd's profile (the first time, the app asks to install it)", a.d.name)
	}
}

// frame computes the layout and sends what changed.
func (r *Runtime) frame() {
	r.askProfile(r.cfg.Now())
	r.handBack(r.cfg.Now())
	r.checkProfileBack(r.cfg.Now())
	snap := r.cfg.Snap()
	r.mu.Lock()
	now := r.cfg.Now()
	// Decide priority and render from the same provider snapshot. Otherwise
	// a call can arrive between those reads and leave a stale board on top.
	var state apps.State
	if r.cfg.Apps != nil {
		state = r.cfg.Apps()
	}
	call := layout.InCall(layout.Input{Apps: state})
	r.callActive = call
	interrupted := call && r.yieldToCall(now)
	stays := layout.Stays(r.view, r.cfg.Cfg) && !call
	// The universal call page already has the mic and camera in the Home
	// positions. Keep it stable through long stretches of quiet listening.
	if call && (r.view.Name == "consolemeeting" || r.view.Name == "call") {
		stays = true
	}
	if r.view.Name != "home" && !stays && now.Sub(r.view.Entered) > layout.ViewTimeout && now.Sub(r.lastPress) > layout.ViewTimeout && !r.anyPress() {
		r.view, r.stack = layout.View{Name: "home", Entered: now}, nil
		r.timedHome = now
	}
	if !r.popAt.IsZero() && !now.Before(r.popAt) {
		if r.view.Name == r.popFrom.Name && r.view.ID == r.popFrom.ID {
			r.back(now)
		}
		r.popAt = time.Time{}
	}
	if r.cfg.Cfg.EaselEnabled() {
		// A fresh keyboard or mouse event can wake the console without
		// consuming a deck press. Only a frame clears this state, so a
		// press while the previous blank frame is showing still just wakes.
		r.away = r.awayNow(now)
	} else if r.inCall() && !r.locked {
		r.away = false // a deck that went away before the call wakes once the call's keys are up (inCall)
	} else {
		r.away = r.away || r.awayNow(now)
	}
	// Settle automatic returns and lock state before deciding what the
	// very first frame of Home should display.
	r.easelFrame(now)
	r.tracker.Observe(r.view, interrupted)
	in := layout.Input{Snap: snap, Now: now, View: r.view, Mem: r.cfg.Memory, Cfg: r.cfg.Cfg, Away: r.away, Apps: state}
	if r.cfg.Idle != nil {
		last := r.lastPress
		if r.idleAt.After(last) {
			last = r.idleAt
		}
		in.IdleFor = max(0, now.Sub(last))
	}
	if r.cfg.Awake != nil {
		in.AwakeUntil = r.cfg.Awake(now)
	}
	if r.cfg.Ext != nil {
		in.Ext = r.cfg.Ext()
	}
	if r.cfg.Cfg.EaselEnabled() && (r.view.Name == "consolesystem" || layout.Policy(r.view.Name).Easel || r.view.Name == "home" && r.cfg.Cfg.Easel) {
		ext := make(map[string]any, len(in.Ext)+1)
		for k, v := range in.Ext {
			ext[k] = v
		}
		ext[easel.ExtKey] = r.easelSnapshot()
		in.Ext = ext
	}
	r.spectrumInput(&in)
	if r.cfg.Auto != nil {
		in.Auto = r.cfg.Auto()
	}
	if r.cfg.Calendar != nil {
		in.Calendar = r.cfg.Calendar()
	}
	keys := r.keys // a layout that fails keeps the last frame (and the deck runs on)
	safe.Do("layout", func() { keys = r.cfg.Layout(in) })
	var fire []int
	for i := range keys {
		if keys[i].Ident != r.keys[i].Ident {
			r.identAt[i] = now
		}
		if p := r.press[i]; p != nil && p.armed && !p.fired {
			switch {
			case keys[i].Ident != p.key.Ident:
				p.armed, p.stop = false, "CHANGED" // the item under the finger changed: the hold cancels
			case keys[i].Hold == nil:
				p.armed, p.stop = false, firstNonEmpty(noHoldWhy(keys[i]), keys[i].Face.Refusal, "CHANGED")
			case now.Sub(p.at) >= time.Duration(p.key.HoldMs)*time.Millisecond:
				p.fired = true
				fire = append(fire, i)
			}
		}
	}
	r.keys = keys
	r.dropGauges()
	r.dropEndedFlashes(now)
	r.settlePending(snap, now)
	var out []drawing
	moving := 0
	for i := range keys {
		f := r.faceOf(i, now)
		moving = max(moving, r.rateOf(f))
		if d, ok := r.changed(i, f); ok {
			out = append(out, d)
		}
	}
	r.moving = moving
	var taps []int // waiting taps whose second never came: they run now, if their key is still in its place
	var tapKeys []layout.Key
	for i, pt := range r.taps {
		if r.press[i] != nil || now.Before(pt.until) {
			continue // a second press is under way, or the wait is not over
		}
		delete(r.taps, i)
		if r.keys[i].Ident == pt.key.Ident && pt.key.Tap != nil {
			taps, tapKeys = append(taps, i), append(tapKeys, pt.key)
		}
	}
	r.releasing += len(taps)
	r.mu.Unlock()
	for j, i := range taps {
		r.act(i, tapKeys[j], tapKeys[j].Tap)
	}
	if len(taps) > 0 {
		r.mu.Lock()
		r.releasing -= len(taps)
		retry := r.homeEasel != ""
		r.mu.Unlock()
		if retry {
			r.Kick()
		}
	}
	for _, i := range fire {
		r.mu.Lock()
		p := r.press[i]
		r.mu.Unlock()
		if p != nil {
			r.act(i, p.key, p.key.Hold)
		}
	}
	r.send(out)
}

// dropEndedFlashes lets go of the words whose time is over and whose action is not running. A word is let go when
// its key draws it ended (faceStill), so a key that left the deck first kept its entry for the whole run (a merge
// goes back to a list without the PR; a tab closes; a chat ends: growth review of 2026-12-12, S5). Called with mu held.
func (r *Runtime) dropEndedFlashes(now time.Time) {
	for id, fl := range r.flashes {
		if !now.Before(fl.until) && !r.inflight[id] {
			delete(r.flashes, id)
		}
	}
}

// drawing is a key to draw and the places to send it to; small, to draw it at the device's own size (DrawSmall).
type drawing struct {
	i       int
	f       face.Key
	ctxs    []string
	small   bool
	private bool
}

// small says whether to draw at the device's own size: every connected Stream Deck is one deckd's profile is made
// for. Called with mu held.
func (r *Runtime) small() bool {
	if r.cfg.DrawSmall == nil || len(r.devices) == 0 {
		return false
	}
	for _, d := range r.devices {
		if !d.fits {
			return false
		}
	}
	return true
}

// changed is key i to send, when face f differs from what its places show; the places count as showing it from now.
// Called with mu held.
func (r *Runtime) changed(i int, f face.Key) (drawing, bool) {
	h, small := hash(f), r.small()
	if small {
		h += "@small" // a key drawn at the other size is drawn again
	}
	var to []string
	for _, c := range r.atCtx[i] {
		if r.sent[c] != h {
			r.sent[c] = h
			to = append(to, c)
		}
	}
	return drawing{i, f, to, small, layout.Policy(r.view.Name).Private}, len(to) > 0
}

// send draws each key and sends it to its places. A place whose send failed is drawn again next time.
func (r *Runtime) send(out []drawing) {
	for _, o := range out {
		var png []byte
		err := errDraw
		draw := r.cfg.Draw
		if o.small {
			draw = r.cfg.DrawSmall
		}
		safe.Do("draw", func() { png, err = draw(o.f) })
		if err != nil {
			r.cfg.Log("draw key %d: %v", o.i, err)
			continue
		}
		sent := false
		for _, c := range o.ctxs {
			if err := r.cfg.Send(setImage(c, png)); err != nil {
				r.cfg.Log("send key %d: %v", o.i, err)
				r.mu.Lock()
				if _, ok := r.sent[c]; ok {
					r.sent[c] = ""
				}
				r.mu.Unlock()
				continue
			}
			sent = true
		}
		if sent && r.cfg.Sent != nil {
			if o.private {
				// Never persist assistant drawings, captions or metric values
				// in the local last-frame PNG. Preview has no Sent mirror.
				r.cfg.Sent(o.i, nil)
			} else {
				r.cfg.Sent(o.i, png)
			}
		}
	}
}

func (r *Runtime) anyPress() bool {
	for _, p := range r.press {
		if p != nil {
			return true
		}
	}
	return false
}

// showsRun says whether the key with this ident shows its action running or the result. Called with mu held.
func (r *Runtime) showsRun(ident string, now time.Time) bool {
	if ident == "" {
		return false
	}
	fl, ok := r.flashes[ident]
	return r.inflight[ident] || ok && now.Before(fl.until)
}

// saying is the words key i shows now, if any: said less than their time ago, on the page shown. Called with mu held.
func (r *Runtime) saying(i int, now time.Time) (sayFace, bool) {
	s, ok := r.says[i]
	return s, ok && now.Before(s.until) && s.on.Equal(r.view.Entered)
}

// spinTurn is how long a spinning key's icon takes to turn once.
const spinTurn = time.Second

// slideTurn is how long a Loading gauge's stretch takes to slide along its bar or arc and back, or round its frame.
const slideTurn = 1400 * time.Millisecond

// AnimBacklog is how many messages may wait to go to the app before a moving key's frame is dropped rather than
// queued: a press's answer never waits behind more than this many frames.
const AnimBacklog = 4

// animCount counts moving keys' frames since they were last logged.
type animCount struct {
	sent, dropped int
	missed, twice int           // motion clock ticks missed, and ticks that came twice (tick)
	off           time.Duration // the furthest a tick came from its place
	since         time.Time
}

// move sets where a key is in its motion at now: a running action's circle spins, and each motion steps at its key's
// frame rate (Fps, else the settings' frameRate), counted from the runtime's start. A key on an away deck stays still.
func (r *Runtime) move(f face.Key, now time.Time) face.Key {
	if f.Anim == face.AnimAnswer { // a success's check: its phase counts from its answer, in whole frames
		step := time.Second / time.Duration(r.rateOf(f))
		f.Phase = math.Floor(f.Phase/step.Seconds()) * step.Seconds()
		return f
	}
	gliding := f.Anim == face.AnimGlide // glide's mark: a gauge still easing to its value
	if gliding {
		f.Anim = ""
	}
	f = r.moveOwn(f, now)
	if f.Away {
		return f
	}
	// A gauge moves whatever the rest of the key does, after the key's own motion and its picture have had their say:
	// a stretch that slides while it cannot tell how far along it is, at a phase of its own so a picture keeps its
	// Phase, and a value still easing in (review of PR 62: a still picture left the key still and the ring jumped).
	if f.Loading {
		step := time.Second / time.Duration(r.cfg.Cfg.Frames())
		n := int64(now.Sub(r.started) / step) // whole frames so far
		f.SlidePhase = math.Mod(float64(n)*step.Seconds()/slideTurn.Seconds(), 1)
		if f.Anim == "" {
			f.Anim = face.AnimSlide
		}
	}
	if gliding && f.Anim == "" {
		f.Anim = face.AnimGlide
	}
	return f
}

// clockStarts notes that the motion clock starts now at rate ticks a second, or stops (rate 0).
func (r *Runtime) clockStarts(now time.Time, rate int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.animAt, r.animEvery, r.tickAt, r.tickN = now, 0, now, 0
	if rate > 0 {
		r.animEvery = time.Second / time.Duration(rate)
	}
}

// tick moves the motion clock on to its tick nearest now, counting a tick that came twice (one late, the next early)
// or was missed (the loop busy for over half a tick), and how far off its place the worst one came. Called with mu
// held.
func (r *Runtime) tick(now time.Time) {
	if r.animEvery <= 0 || now.Before(r.animAt) {
		return
	}
	at := r.onTick(now)
	n := int64(at.Sub(r.animAt) / r.animEvery)
	switch {
	case n == r.tickN && n > 0:
		r.frames.twice++
	case n > r.tickN+1:
		r.frames.missed += int(n - r.tickN - 1)
	}
	r.frames.off = max(r.frames.off, now.Sub(at).Abs())
	r.tickAt, r.tickN = at, n
}

// motionAt is when moving keys are drawn: the motion clock's last tick. A key drawn between ticks, for a change or the
// layout's second, shows the frame the clock shows; drawn at the moment itself, it showed the next frame up to half a
// tick early and then held it, a stutter every few seconds in a video (2026-12-12). Called with mu held.
func (r *Runtime) motionAt(now time.Time) time.Time {
	if r.animEvery <= 0 || r.tickAt.IsZero() {
		return now
	}
	return r.tickAt
}

// onTick is the motion clock's tick nearest now, where it would fall without the few milliseconds a tick comes early
// or late. A frame taken from the moment itself showed twice and skipped the next when the ticks fell near the frames'
// starts (a 24 fps video, 2026-12-12). Called with mu held.
func (r *Runtime) onTick(now time.Time) time.Time {
	if r.animEvery <= 0 || now.Before(r.animAt) {
		return now
	}
	k := (now.Sub(r.animAt) + r.animEvery/2) / r.animEvery
	return r.animAt.Add(k * r.animEvery)
}

// moveOwn is the key's own motion: a running action's circle spins, a picture or animation steps at the key's frame
// rate, counted from the runtime's start.
func (r *Runtime) moveOwn(f face.Key, now time.Time) face.Key {
	if f.FlashBusy && f.Anim == "" {
		f.Anim = face.AnimSpin
	}
	if f.Image != "" && r.cfg.PictureClock != nil && f.Anim != face.AnimSpin {
		return r.picture(f, now)
	}
	if f.Anim == "" || f.Away {
		f.Anim, f.Phase = "", 0
		return f
	}
	step := time.Second / time.Duration(r.rateOf(f))
	n := int64(r.motionAt(now).Sub(r.started) / step) // whole frames so far
	if f.Anim == face.AnimPlay {
		f.Phase = float64(n) * step.Seconds() // seconds into the picture's animation, in whole frames
		if len(f.Stack) > 1 {
			// The carousel rests between transitions. A stable phase reuses the sent image.
			start := math.Floor(f.Phase/3) * 3
			if f.Phase-start < 2.52 {
				f.Phase = start
			}
		}
		return f
	}
	f.Phase = math.Mod(float64(n)*step.Seconds()/spinTurn.Seconds(), 1)
	return f
}

// picture sets where a key's picture is: the start of its frame on show, stepping at the key's frame rate, so the key
// changes only when the frame does. A still picture, one on its way and one that cannot be shown do not move, each at
// a phase of its own, so the key is drawn again when its picture arrives. On an away deck a picture keeps its first
// frame.
func (r *Runtime) picture(f face.Key, now time.Time) face.Key {
	t := 0.0
	if !f.Away {
		f.Anim = face.AnimPlay
		step := time.Second / time.Duration(r.rateOf(f))
		t = float64(int64(r.motionAt(now).Sub(r.started)/step)) * step.Seconds()
		if f.AnswerPicture { // an answer plays from its first frame, in whole frames
			t = math.Floor(f.Phase/step.Seconds()) * step.Seconds()
		}
	}
	phase, moves := r.cfg.PictureClock(f, t)
	f.Phase, f.Anim = phase, ""
	if moves && !f.Away {
		f.Anim = face.AnimPlay
	}
	return f
}

// AnimFrame draws the next frame of the keys that move, and only those: the layout keeps its own pace. While the app
// has more than AnimBacklog messages still to take, the frame is dropped, not queued, and counted.
func (r *Runtime) AnimFrame() {
	r.mu.Lock()
	if r.moving == 0 {
		r.mu.Unlock()
		return
	}
	now := r.cfg.Now()
	r.tick(now)
	behind := r.cfg.Backlog != nil && r.cfg.Backlog() > AnimBacklog
	if !behind && r.spectrumOwner != "" {
		r.spectrumLevels()
	}
	var out []drawing
	moving := 0
	for i := range r.keys {
		f := r.faceOf(i, now)
		if f.Anim == "" {
			continue
		}
		moving = max(moving, r.rateOf(f))
		if behind {
			if h := hash(f); r.wouldChange(i, h) {
				r.frames.dropped++
			}
			continue
		}
		if d, ok := r.changed(i, f); ok {
			out = append(out, d)
			r.frames.sent++
		}
	}
	r.moving = moving
	r.logFrames(now)
	r.mu.Unlock()
	r.send(out)
}

// wouldChange says whether a face with hash h differs from what one of key i's places shows. Called with mu held.
func (r *Runtime) wouldChange(i int, h string) bool {
	for _, c := range r.atCtx[i] {
		if r.sent[c] != h {
			return true
		}
	}
	return false
}

// logFrames writes, every ten seconds while keys move, how many moving frames went to the app and how many were
// dropped while it was behind: what the app keeps up with. Called with mu held.
func (r *Runtime) logFrames(now time.Time) {
	if r.frames.since.IsZero() {
		r.frames.since = now
	}
	if now.Sub(r.frames.since) < 10*time.Second {
		return
	}
	if r.frames.sent+r.frames.dropped > 0 {
		r.cfg.Log("frames: %d moving-key pictures sent in %s, %d dropped while the app was behind; ticks missed %d, twice %d, the worst %s off its time",
			r.frames.sent, now.Sub(r.frames.since).Round(time.Second), r.frames.dropped, r.frames.missed, r.frames.twice,
			r.frames.off.Round(time.Millisecond))
	}
	r.frames = animCount{since: now}
}

// Moving is the fastest frame rate of a key on the deck that moves, which the motion clock ticks at; 0 when none moves.
func (r *Runtime) Moving() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.moving
}

// rateOf is how many frames a second face f moves at; 0 when it is still.
func (r *Runtime) rateOf(f face.Key) int {
	switch {
	case f.Anim == "":
		return 0
	case f.Anim == face.AnimAnswer, f.AnswerPicture: // an answer moves at the settings' rate, whatever the key's own
	case f.Fps > 0:
		return f.Fps
	}
	return r.cfg.Cfg.Frames()
}

// faceOf is what key i shows now: the frozen key with its fill while held, a passing word after an action, or the
// live layout.
func (r *Runtime) faceOf(i int, now time.Time) face.Key {
	return r.move(r.glide(r.keys[i].Ident, r.faceStill(i, now), now), now)
}

// faceStill is faceOf before the key's motion: where it is in its motion is move's.
func (r *Runtime) faceStill(i int, now time.Time) face.Key {
	if s, ok := r.says[i]; ok {
		if _, shown := r.saying(i, now); shown {
			return s.f
		}
		delete(r.says, i)
		if r.keys[i].Ident != s.ident {
			r.identAt[i] = now // the key under the words shows from now: the press guards count from here
		}
	}
	k := r.keys[i]
	if p := r.press[i]; p != nil && !p.wake {
		k = p.key
		f := k.Face
		f.Pressed = f.Console && !p.stale
		switch {
		case p.fired && doneAtOnce(p.key.Hold) != "":
			f.Flash, f.FlashOK = doneAtOnce(p.key.Hold), true
		case p.fired:
			f.Flash, f.FlashBusy = busyWord(p.key.Hold), true
		case p.stop != "" && r.inflight[p.key.Ident]:
			f.Flash, f.FlashBusy = p.stop, true
		case p.stop != "":
			f.Flash, f.FlashOK = p.stop, false
		case p.armed && now.Sub(p.at) >= TapMax:
			// Nothing of the hold shows during a tap: KEEP HOLDING flashed on every tap (audit 2026-12-08). Past a
			// tap the bar starts empty and fills by the moment the hold fires.
			f.HoldFill = holdShare(now.Sub(p.at), time.Duration(p.key.HoldMs)*time.Millisecond)
		case p.key.Hold == nil && p.key.NoHold != nil && now.Sub(p.at) >= TapMax:
			f = noHoldFace(p.key) // past a tap, why a hold does nothing here
		}
		return f
	}
	f := k.Face
	if macroHint(k) && now.Sub(r.identAt[i]) < layout.HoldGuard {
		f.HoldHint = false
		if k.Hold.Want == "prep" || k.Hold.Want == "stop" {
			f.State = "Tap for hint"
		}
	}
	if k.Ident == "macro:step:hold" && now.Sub(r.view.Entered) < layout.HoldGuard {
		f.State = "Tap for hint"
	}
	if fl, ok := r.flashes[k.Ident]; ok && k.Ident != "" {
		switch {
		case fl.look != "" && lookOf(k.Face) != fl.look: // the press changed the key: the change is its answer
			delete(r.flashes, k.Ident)
		case !now.Before(fl.until) && !r.inflight[k.Ident]:
			delete(r.flashes, k.Ident)
		case now.Before(fl.from): // the word waits a moment, in case the key changes
		default:
			f.Flash, f.FlashOK, f.FlashBusy = fl.word, fl.ok, fl.busy
			if fl.why != "" {
				f.Subject = fl.why
			}
			switch el := now.Sub(fl.start); {
			case fl.image != "": // the key's own answer where its icon was, from its first frame
				f.Image, f.Icon, f.AnswerPicture, f.Phase = fl.image, "", true, max(el, 0).Seconds()
			case fl.ok && !fl.busy && el >= 0 && el < face.AnswerDraw:
				f.Anim, f.Phase = face.AnimAnswer, el.Seconds() // the check draws itself (render's answerCheck)
			}
		}
	}
	return f
}

// holdShare is how full the hold's bar is after held of a hold of need: empty at TapMax, full when it fires.
func holdShare(held, need time.Duration) float64 {
	if need <= TapMax {
		return min(1, float64(held)/float64(need))
	}
	return min(1, max(0.01, float64(held-TapMax)/float64(need-TapMax)))
}

func hash(f face.Key) string {
	b, _ := json.Marshal(f)
	s := sha256.Sum256(b)
	return string(s[:])
}

func firstNonEmpty(vs ...string) string {
	for _, v := range vs {
		if v != "" {
			return v
		}
	}
	return ""
}

// back returns to the page before, or home. Called with mu held.
func (r *Runtime) back(now time.Time) {
	r.stopSpectrum()
	if n := len(r.stack); n > 0 {
		r.view, r.stack = r.stack[n-1], r.stack[:n-1]
		r.view.Entered = now
		return
	}
	r.view = layout.View{Name: "home", Entered: now}
}

// maxStack bounds the pages BACK remembers; a deeper path drops its oldest page.
const maxStack = 8

// act runs a tap or a hold. Pages, flashes and the clipboard read stay inside the deck; everything else goes to
// Perform on its own goroutine, one shot per key.
func (r *Runtime) act(i int, key layout.Key, a *layout.Action) {
	if a == nil {
		return
	}
	now := r.cfg.Now()
	switch a.Kind {
	case "easelMode", "easelPin", "easelClear", "easelMetric":
		r.easelAction(a, now)
		return
	case "spectrum":
		r.spectrumAction(i, key, a)
		return
	case "view":
		r.mu.Lock()
		if layout.Policy(a.View).YieldToCall && r.meetingHasPriority() {
			// A release can be dispatched just after the meeting took over.
			r.mu.Unlock()
			return
		}
		r.stopSpectrum()
		if a.View != r.view.Name || a.ID != r.view.ID {
			r.stack = append(r.stack, r.view)
			if len(r.stack) > maxStack {
				r.stack = r.stack[len(r.stack)-maxStack:]
			}
		}
		r.view = layout.View{Name: a.View, ID: a.ID, Entered: now, Page: a.Page}
		r.lastPress = now
		r.mu.Unlock()
		return
	case "page": // another part of a long list, in place
		r.mu.Lock()
		r.stopSpectrum()
		r.view.Page, r.view.Entered = a.Page, now
		r.mu.Unlock()
		return
	case "later": // set a chat aside until it changes: deck memory only, nothing outside moves
		snap := r.cfg.Snap()
		r.mu.Lock()
		for _, s := range snap.Sessions {
			if s.ID == a.Session {
				r.cfg.Memory.SetAside(s.ID, s, now)
			}
		}
		r.mu.Unlock()
		return
	case "back":
		r.mu.Lock()
		if id := boardView(r.view); id != "" && (len(r.stack) == 0 || boardView(r.stack[len(r.stack)-1]) != id) {
			r.boards.Hide(id)
			r.homeEasel = ""
		}
		r.back(now)
		r.mu.Unlock()
		return
	case "profileBack": // the deck the press came from goes back to the profile it showed before deckd's
		r.mu.Lock()
		dev := ""
		if p := r.press[i]; p != nil {
			dev = r.ctxDev[p.ctx]
		}
		r.mu.Unlock()
		if dev == "" {
			r.cfg.Log("keys: PREVIOUS PROFILE: no deck for the press")
			return
		}
		// switchToProfile with no profile named shows the profile that was on before (the SDK's own words).
		msg := map[string]any{"event": "switchToProfile", "context": r.cfg.Plugin, "device": dev, "payload": map[string]any{}}
		if err := r.cfg.Send(msg); err != nil {
			r.cfg.Log("keys: PREVIOUS PROFILE: %v", err)
			return
		}
		r.cfg.Log("keys: asked the Stream Deck app for the profile before deckd's on %s", dev)
		r.mu.Lock()
		r.backTry = &profileTry{dev: dev, key: i, ident: key.Ident, at: now.Add(BackLook)}
		r.mu.Unlock()
		return
	case "skyMode":
		r.mu.Lock()
		if key.Face.Console && r.view.Name == "consolefun" {
			r.cfg.Memory.SetSky(a.ID)
		}
		r.mu.Unlock()
		return
	case "homeMode":
		if !key.Face.Console || (a.ID != "reduced" && a.ID != "full") {
			return
		}
		r.mu.Lock()
		r.cfg.Memory.ReducedHome = a.ID == "reduced"
		r.stopSpectrum()
		r.view, r.stack = layout.View{Name: "home", Entered: now}, nil
		r.lastPress = now
		r.mu.Unlock()
		return
	case "home":
		r.mu.Lock()
		if id := boardView(r.view); id != "" {
			r.boards.Hide(id)
			r.homeEasel = ""
		}
		r.stopSpectrum()
		r.view, r.stack = layout.View{Name: "home", Entered: now}, nil
		r.mu.Unlock()
		return
	case "flash":
		r.mu.Lock()
		r.cfg.Memory.FlashKey(a.ID, now)
		r.mu.Unlock()
		return
	case "say":
		r.mu.Lock()
		if !r.showsRun(key.Ident, now) { // a passing word would cover the run's word or its result
			f := sayOf(a.Lines)
			if macroHint(key) {
				f = macroMessage(a.Lines)
			}
			r.says[i] = sayFace{f: f, until: now.Add(SayFor), ident: key.Ident, on: r.view.Entered}
		}
		r.mu.Unlock()
		return
	case "clipstart":
		// The clipboard is read here, on this tap only, and goes no further than the launcher's own check.
		var l *config.Launcher
		if r.cfg.Cfg != nil {
			for j := range r.cfg.Cfg.Launchers {
				if r.cfg.Cfg.Launchers[j].Name == a.ID {
					l = &r.cfg.Cfg.Launchers[j]
				}
			}
		}
		text := ""
		if r.cfg.Clip != nil && l != nil {
			text = strings.TrimSpace(r.cfg.Clip())
		}
		if l == nil || !l.Matches(text) {
			r.mu.Lock()
			r.says[i] = sayFace{f: sayOf([]string{"COPY A", strings.ToUpper(firstNonEmpty(a.ID, "")), "LINK FIRST"}), until: now.Add(SayFor), ident: key.Ident, on: r.view.Entered}
			r.mu.Unlock()
			return
		}
		a = &layout.Action{Kind: "start", URL: text, Label: a.Label}
	}
	r.mu.Lock()
	if key.Ident != "" && r.inflight[key.Ident] {
		r.mu.Unlock()
		return // one shot
	}
	if key.Ident != "" {
		r.inflight[key.Ident] = true
		if showsRunning(a, key) {
			r.flashes[key.Ident] = flash{word: busyWord(a), busy: true, until: now.Add(SentMax)}
		}
	}
	if a.Kind == "raise" || a.Kind == "app" {
		for _, s := range r.cfg.Snap().Sessions {
			if s.ID == a.Session {
				r.cfg.Memory.MarkSeen(s, now) // a raised need counts as seen, so NEXT walks on
			}
		}
	}
	on := r.view.Entered // the page the key was pressed on, for the result's words
	r.mu.Unlock()
	hold := a == key.Hold
	r.running.Add(1)
	go func() {
		defer r.running.Done() // after its follow-up is queued: Settle waits for both
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		out := r.perform(ctx, *a, hold)
		r.actions <- func() { r.finish(i, key, *a, out, on) }
	}()
}

// Settle waits for the actions the deck has started to finish, then runs their follow-ups, as Drain does. With a fake
// clock it makes a result land on the next frame, every time: the README's animations are drawn this way. Call it
// from the goroutine that calls Frame and Handle, never while Run runs.
func (r *Runtime) Settle() {
	r.running.Wait()
	r.Drain()
}

// perform runs an action outside the deck. A panic costs the action (FAILED) and is logged without its value,
// which may quote what was being read.
func (r *Runtime) perform(ctx context.Context, a layout.Action, hold bool) Outcome {
	if r.cfg.Perform == nil {
		return Outcome{Word: "OFF"}
	}
	out := Outcome{Word: "FAILED"}
	safe.Do("action "+a.Kind, func() { out = r.cfg.Perform(ctx, a, hold) })
	return out
}

var errDraw = errors.New("draw failed")

// finish takes an action's result. on is the page the key was pressed on (View.Entered): words a result has for a
// page you have left do not show on the one you are on.
func (r *Runtime) finish(i int, key layout.Key, a layout.Action, out Outcome, on time.Time) {
	r.mu.Lock()
	defer r.Kick()
	defer r.mu.Unlock()
	now := r.cfg.Now()
	if out.Pending {
		p, wait := pending{index: i, key: key, since: now, prs: prKeysOf(a), gate: a.Gate}, SentMax
		if a.Kind == "sso" {
			p.signIn, p.sso, wait = true, r.cfg.Snap().SSO, SignInMax
		}
		r.pend[key.Ident] = p
		r.flashes[key.Ident] = flash{word: busyWord(&a), busy: true, until: now.Add(wait)}
		return
	}
	delete(r.inflight, key.Ident)
	if len(out.Lines) > 0 {
		r.says[i] = sayFace{f: sayOf(out.Lines), until: now.Add(SayFor), ident: key.Ident, on: on}
	}
	if isGate(&a) && out.OK && out.Word == "MERGED" && (r.view.Name == "pr" || r.view.Name == "plan") {
		r.popAt, r.popFrom = now.Add(FlashFor), r.view // show MERGED, then back to the list
	}
	word, why := out.Word, ""
	if word == "" && !out.OK {
		word = "FAILED"
	}
	if isGate(&a) && !out.OK {
		if head, w, ok := layout.NotDone(a.Gate, word); ok {
			word, why = head, w
		}
	}
	if out.OK && !isGate(&a) && key.Answer != "" { // the key's own answer, with the press's own word if it gave one
		r.flashes[key.Ident] = flash{word: out.Word, ok: true, until: now.Add(AnswerFor), start: now, image: key.Answer}
		return
	}
	until := now.Add(FlashFor)
	if word == "" { // a success with no word of its own (out.OK: a failure says FAILED above)
		word, until = quietWord(a.Kind), now.Add(QuietFor)
	}
	fl := flash{word: word, why: why, ok: out.OK, until: until, start: now}
	if out.OK && !isGate(&a) { // a success's word waits, and goes once the press changed its key; a failure, and
		// a merge's or an apply's result (MERGED, then back to the list), show at once
		fl.from, fl.until, fl.look = now.Add(WordWait), until.Add(WordWait), lookOf(key.Face)
		fl.start = fl.from
	}
	r.flashes[key.Ident] = fl
}

// sayOf is words shown on a key for a moment, as a flat key breaks them (up to three lines).
func sayOf(lines []string) face.Key {
	return face.Key{Kind: face.Flat, Name: strings.Join(lines, " "), Lane: face.Quiet}
}

func prKeysOf(a layout.Action) []string {
	if a.Gate == nil {
		return nil
	}
	return a.Gate.Keys()
}

// settlePending reads an apply or a sign-in back. A sign-in settles when the deck reads a later sign-in. A merge reads itself back inside the gate run (MERGED or CHECK PR); an apply
// waits here for Atlantis to report on the PR: APPLIED, APPLY FAILED, or CHECK PR when nothing settles within SentMax.
func (r *Runtime) settlePending(snap live.Snapshot, now time.Time) {
	for id, p := range r.pend {
		if p.signIn {
			switch {
			case snap.SSO.After(p.sso):
				r.flashes[id] = flash{word: "SIGNED IN", ok: true, until: now.Add(FlashFor)}
			case now.Sub(p.since) >= SignInMax:
				delete(r.flashes, id) // the face says where the sign-in stands
			default:
				continue
			}
			delete(r.pend, id)
			delete(r.inflight, id)
			continue
		}
		if p.gate != nil && len(p.prs) == 1 {
			if pr, ok := snap.PRs[p.prs[0]]; ok {
				switch gates.ApplyResult(*p.gate, &pr) {
				case "applied":
					r.flashes[id] = flash{word: "APPLIED", ok: true, until: now.Add(FlashFor)}
					delete(r.pend, id)
					delete(r.inflight, id)
					continue
				case "failed":
					r.flashes[id] = flash{word: "APPLY FAILED", until: now.Add(2 * FlashFor)}
					delete(r.pend, id)
					delete(r.inflight, id)
					continue
				case "applying":
					// Atlantis is at it: an apply that takes over SentMax flashed CHECK PR although it worked (3 of
					// 73 took 129 to 141 s, audit 2026-12-08). It waits up to ApplyMax.
					if now.Sub(p.since) < ApplyMax {
						continue
					}
				}
			}
		}
		if now.Sub(p.since) >= SentMax {
			r.flashes[id] = flash{word: "CHECK PR", ok: false, until: now.Add(2 * FlashFor)}
			delete(r.pend, id)
			delete(r.inflight, id)
		}
	}
}

// SaveMemory writes the spot memory (spots, seen marks) so positions survive a restart.
func (r *Runtime) SaveMemory(path string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.cfg.Memory.Save(path); err != nil {
		r.cfg.Log("save memory: %v", err)
	}
}

// View is the current view, for tests and logs.
func (r *Runtime) View() layout.View {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.view
}

func setImage(ctx string, png []byte) map[string]any {
	return map[string]any{"event": "setImage", "context": ctx, "payload": map[string]any{"image": "data:image/png;base64," + b64(png), "target": 0}}
}

// pendingTap is a tap on a key with a double tap, waiting until for a second tap: the key as it was pressed.
type pendingTap struct {
	key   layout.Key
	until time.Time
}
