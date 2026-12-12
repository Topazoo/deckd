package device

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/engine/gates"
	"github.com/topazoo/deckd/internal/engine/github"
	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/layout"
)

type rig struct {
	t      *testing.T
	mu     sync.Mutex
	now    time.Time
	keys   [layout.N]layout.Key
	sent   map[string]string // context -> last face JSON
	sends  int
	perCtx map[string]int // context -> pictures sent to it
	done   chan string
	ran    []string
	r      *Runtime
	idle   time.Duration
	lock   bool
	lines  []string // what an action's result says on its key, if anything
	// backlog is how many messages the fake app has yet to take; logs is what the runtime logged.
	backlog int
	logs    []string
	clock   func(k face.Key, t float64) (float64, bool) // the picture clock; nil: every picture moves
}

func newRig(t *testing.T) *rig {
	g := &rig{t: t, now: time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC), sent: map[string]string{}, perCtx: map[string]int{}, done: make(chan string, 16)}
	for i := range g.keys {
		g.keys[i] = layout.Key{Face: face.Key{Kind: face.Blank}}
	}
	g.r = New(Config{
		Send: func(msg any) error {
			m := msg.(map[string]any)
			g.mu.Lock()
			defer g.mu.Unlock()
			g.sends++
			g.perCtx[m["context"].(string)]++
			p := m["payload"].(map[string]any)
			g.sent[m["context"].(string)] = p["image"].(string)
			return nil
		},
		Draw: func(f face.Key) ([]byte, error) { return json.Marshal(f) },
		PictureClock: func(k face.Key, t float64) (float64, bool) {
			g.mu.Lock()
			c := g.clock
			g.mu.Unlock()
			if c == nil {
				return t, true
			}
			return c(k, t)
		},
		Snap: func() live.Snapshot { return live.Snapshot{} },
		Perform: func(ctx context.Context, a layout.Action, hold bool) Outcome {
			tag := fmt.Sprintf("%s hold=%v", a.Kind, hold)
			g.mu.Lock()
			g.ran = append(g.ran, tag)
			lines := g.lines
			g.mu.Unlock()
			g.done <- tag
			return Outcome{OK: true, Word: "DONE", Lines: lines}
		},
		Now:     func() time.Time { g.mu.Lock(); defer g.mu.Unlock(); return g.now },
		Backlog: func() int { g.mu.Lock(); defer g.mu.Unlock(); return g.backlog },
		Log: func(format string, args ...any) {
			g.mu.Lock()
			g.logs = append(g.logs, fmt.Sprintf(format, args...))
			g.mu.Unlock()
		},
		Idle:   func() (time.Duration, bool) { return g.idle, g.lock },
		Layout: func(in layout.Input) [layout.N]layout.Key { g.mu.Lock(); defer g.mu.Unlock(); return g.keys },
	})
	for i := 0; i < layout.N; i++ {
		ev := Event{Event: "willAppear", Context: fmt.Sprintf("ctx%d", i)}
		ev.Payload.Coordinates = &struct {
			Column int `json:"column"`
			Row    int `json:"row"`
		}{i % 5, i / 5}
		g.r.Handle(ev)
	}
	g.r.checkIdle()
	g.r.Frame()
	return g
}

func (g *rig) set(i int, k layout.Key) { g.mu.Lock(); g.keys[i] = k; g.mu.Unlock() }
func (g *rig) wait(d time.Duration) {
	// advance the clock in frame-sized steps, drawing each frame, as Run would
	for step := Frame; d > 0; d -= step {
		if d < step {
			step = d
		}
		g.mu.Lock()
		g.now = g.now.Add(step)
		g.mu.Unlock()
		g.r.Frame()
	}
}
func (g *rig) down(i int) { g.r.Handle(Event{Event: "keyDown", Context: fmt.Sprintf("ctx%d", i)}) }
func (g *rig) up(i int)   { g.r.Handle(Event{Event: "keyUp", Context: fmt.Sprintf("ctx%d", i)}) }

// expect waits for one action to run, or for none.
func (g *rig) expect(want string) {
	g.t.Helper()
	select {
	case got := <-g.done:
		if want == "" {
			g.t.Fatalf("ran %q, want nothing", got)
		}
		if got != want {
			g.t.Fatalf("ran %q, want %q", got, want)
		}
		time.Sleep(5 * time.Millisecond)
		g.r.Drain()
	case <-time.After(150 * time.Millisecond):
		if want != "" {
			g.t.Fatalf("nothing ran, want %q", want)
		}
	}
}

func (g *rig) face(i int) face.Key {
	g.mu.Lock()
	defer g.mu.Unlock()
	var f face.Key
	raw, _ := base64.StdEncoding.DecodeString(g.sent[fmt.Sprintf("ctx%d", i)][len("data:image/png;base64,"):])
	_ = json.Unmarshal(raw, &f)
	return f
}

func gateKey() layout.Key {
	return layout.Key{Face: face.Key{Kind: face.Tile, Name: "HOLD TO MERGE"}, Tap: &layout.Action{Kind: "url", URL: "https://x"},
		Hold: &layout.Action{Kind: "gate"}, HoldMs: 1200, Ident: "gate:a"}
}

func TestTapOnAKeyWithoutAHold(t *testing.T) {
	g := newRig(t)
	g.set(0, layout.Key{Face: face.Key{Kind: face.Chat}, Tap: &layout.Action{Kind: "raise"}, Ident: "s:1"})
	g.wait(2 * time.Second)
	g.down(0)
	g.wait(2 * time.Second) // any release is a tap when the key has no hold
	g.up(0)
	g.expect("raise hold=false")
}

func TestHoldFiresOnceAtItsTime(t *testing.T) {
	g := newRig(t)
	g.set(6, gateKey())
	g.wait(2 * time.Second)
	g.down(6)
	g.wait(1100 * time.Millisecond)
	g.expect("") // not yet
	if f := g.face(6); f.HoldFill < 0.8 || f.HoldFill >= 1 {
		t.Fatalf("fill at 1.1 s = %v", f.HoldFill)
	}
	g.wait(200 * time.Millisecond)
	g.expect("gate hold=true")
	g.wait(2 * time.Second)
	g.up(6)
	g.expect("") // the release after a fired hold is not a tap
}

func TestShortPressOnAHoldKeyIsATapAndALongerOneCancels(t *testing.T) {
	g := newRig(t)
	g.set(6, gateKey())
	g.wait(2 * time.Second)
	g.down(6)
	g.wait(200 * time.Millisecond)
	g.up(6)
	g.expect("url hold=false")
	g.down(6)
	g.wait(700 * time.Millisecond)
	g.up(6)
	g.expect("") // let go early: cancelled
}

func TestAKeyThatJustChangedIgnoresHolds(t *testing.T) {
	g := newRig(t)
	g.set(6, gateKey())
	g.wait(500 * time.Millisecond) // the key appeared 0.5 s ago
	g.down(6)
	g.wait(1500 * time.Millisecond)
	g.expect("")
	if f := g.face(6); f.Flash != "WAIT" {
		t.Fatalf("held key says %q, want WAIT", f.Flash)
	}
	g.up(6)
}

func TestAChangeUnderTheFingerCancelsTheHold(t *testing.T) {
	g := newRig(t)
	g.set(6, gateKey())
	g.wait(2 * time.Second)
	g.down(6)
	g.wait(500 * time.Millisecond)
	other := gateKey()
	other.Ident = "gate:b"
	g.set(6, other)
	g.wait(1500 * time.Millisecond)
	g.expect("")
	if f := g.face(6); f.Flash != "CHANGED" || f.Name != "HOLD TO MERGE" {
		t.Fatalf("held key shows %+v, want the frozen face with CHANGED", f)
	}
	g.up(6)
}

func TestOneShot(t *testing.T) {
	g := newRig(t)
	block := make(chan struct{})
	g.r.cfg.Perform = func(ctx context.Context, a layout.Action, hold bool) Outcome {
		g.done <- a.Kind
		<-block // still running
		return Outcome{OK: true, Word: "MERGED"}
	}
	g.set(6, gateKey())
	g.wait(2 * time.Second)
	g.down(6)
	g.wait(1300 * time.Millisecond)
	g.expect("gate")
	g.up(6)
	g.down(6) // again while the first is running
	g.wait(1300 * time.Millisecond)
	g.up(6)
	g.expect("")
	if f := g.face(6); f.Flash != "MERGING" || !f.FlashBusy {
		t.Fatalf("key says %q busy=%v while running, want MERGING", f.Flash, f.FlashBusy)
	}
	close(block)
	time.Sleep(10 * time.Millisecond)
	g.r.Drain()
	g.wait(Frame)
	if f := g.face(6); f.Flash != "MERGED" || !f.FlashOK {
		t.Fatalf("key says %q ok=%v after, want MERGED", f.Flash, f.FlashOK)
	}
}

// A merge typed into the chat that asked for it shows as a merge, as the deck's own does: MERGING while it runs,
// MERGED after, and a PR page goes back to its list once MERGED has shown.
func TestAMergeInItsChatShowsAsAMerge(t *testing.T) {
	g := newRig(t)
	block := make(chan struct{})
	g.r.cfg.Perform = func(ctx context.Context, a layout.Action, hold bool) Outcome {
		g.done <- a.Kind
		<-block // still reading GitHub back
		return Outcome{OK: true, Word: "MERGED"}
	}
	k := gateKey()
	k.Hold = &layout.Action{Kind: "gateInChat"}
	g.r.view = layout.View{Name: "pr", ID: "acme/widgets#11"}
	g.set(6, k)
	g.wait(2 * time.Second)
	g.down(6)
	g.wait(1300 * time.Millisecond)
	g.expect("gateInChat")
	g.up(6)
	if f := g.face(6); f.Flash != "MERGING" || !f.FlashBusy {
		t.Fatalf("key says %q busy=%v while running, want MERGING", f.Flash, f.FlashBusy)
	}
	close(block)
	time.Sleep(10 * time.Millisecond)
	g.r.Drain()
	g.wait(Frame)
	if f := g.face(6); f.Flash != "MERGED" || !f.FlashOK {
		t.Fatalf("key says %q ok=%v after, want MERGED", f.Flash, f.FlashOK)
	}
	g.r.mu.Lock()
	pop := g.r.popAt
	g.r.mu.Unlock()
	if pop.IsZero() {
		t.Fatal("the PR page does not go back to its list after MERGED")
	}
}

func TestFirstPressAfterAwayOnlyWakes(t *testing.T) {
	g := newRig(t)
	g.set(0, layout.Key{Face: face.Key{Kind: face.Chat}, Tap: &layout.Action{Kind: "raise"}, Ident: "s:1"})
	g.idle = 11 * time.Minute
	g.wait(11 * time.Minute)
	g.r.checkIdle()
	g.down(0)
	g.up(0)
	g.expect("") // woke only
	g.idle = 0
	g.r.checkIdle()
	g.wait(time.Second)
	g.down(0)
	g.up(0)
	g.expect("raise hold=false")
}

func TestLockedScreenFiresNothing(t *testing.T) {
	g := newRig(t)
	g.set(6, gateKey())
	g.lock = true
	g.r.checkIdle()
	g.wait(2 * time.Second)
	for i := 0; i < 2; i++ {
		g.down(6)
		g.wait(1500 * time.Millisecond)
		g.up(6)
	}
	g.expect("")
}

func TestPagesReturnHomeAfterAMinute(t *testing.T) {
	g := newRig(t)
	g.set(9, layout.Key{Face: face.Key{Kind: face.Count}, Tap: &layout.Action{Kind: "view", View: "prs"}, Ident: "prs"})
	g.wait(2 * time.Second)
	g.down(9)
	g.up(9)
	if v := g.r.View(); v.Name != "prs" {
		t.Fatalf("view %q", v.Name)
	}
	g.wait(59 * time.Second)
	if v := g.r.View(); v.Name != "prs" {
		t.Fatalf("left early: %q", v.Name)
	}
	g.wait(2 * time.Second)
	if v := g.r.View(); v.Name != "home" {
		t.Fatalf("still in %q after 61 s", v.Name)
	}
	g.set(0, layout.Key{Face: face.Key{Kind: face.Tile}, Tap: &layout.Action{Kind: "back"}, Ident: "back"})
	g.down(0)
	g.up(0)
	if v := g.r.View(); v.Name != "home" {
		t.Fatalf("BACK after the timeout should stay home, not return to %q", v.Name)
	}
}

// BACK walks back through the pages opened, each on the part of its list it was on; HOME forgets them.
func TestBackReturnsThroughThePages(t *testing.T) {
	g := newRig(t)
	press := func(i int, a layout.Action) {
		g.set(i, layout.Key{Face: face.Key{Kind: face.Tile}, Tap: &a, Ident: fmt.Sprintf("k%d:%s:%d", i, a.View, a.Page)})
		g.wait(2 * time.Second)
		g.down(i)
		g.up(i)
	}
	press(3, layout.Action{Kind: "view", View: "chats"})
	press(14, layout.Action{Kind: "page", Page: 1})
	press(14, layout.Action{Kind: "view", View: "closed"})
	if v := g.r.View(); v.Name != "closed" {
		t.Fatalf("view %+v", v)
	}
	press(0, layout.Action{Kind: "back"})
	if v := g.r.View(); v.Name != "chats" || v.Page != 1 {
		t.Fatalf("BACK from closed gave %+v, want chats on its second part", v)
	}
	press(0, layout.Action{Kind: "back"})
	if v := g.r.View(); v.Name != "home" {
		t.Fatalf("BACK from chats gave %+v", v)
	}
	press(3, layout.Action{Kind: "view", View: "prs"})
	press(2, layout.Action{Kind: "view", View: "pr", ID: "o/r#1"})
	press(5, layout.Action{Kind: "home"})
	press(0, layout.Action{Kind: "back"})
	if v := g.r.View(); v.Name != "home" {
		t.Fatalf("BACK after HOME gave %+v", v)
	}
}

// BACK from one browser's tabs goes to BROWSERS, a page of the same name without the browser.
func TestBackFromABrowsersTabsGoesToBrowsers(t *testing.T) {
	g := newRig(t)
	press := func(i int, a layout.Action) {
		g.set(i, layout.Key{Face: face.Key{Kind: face.Tile}, Tap: &a, Ident: fmt.Sprintf("k%d:%s:%s", i, a.View, a.ID)})
		g.wait(2 * time.Second)
		g.down(i)
		g.up(i)
	}
	press(11, layout.Action{Kind: "view", View: "browser"})
	press(3, layout.Action{Kind: "view", View: "browser", ID: "Google Chrome"})
	if v := g.r.View(); v.Name != "browser" || v.ID != "Google Chrome" {
		t.Fatalf("view %+v", v)
	}
	press(0, layout.Action{Kind: "back"})
	if v := g.r.View(); v.Name != "browser" || v.ID != "" {
		t.Fatalf("BACK from Chrome's tabs gave %+v, want BROWSERS", v)
	}
	press(0, layout.Action{Kind: "back"})
	if v := g.r.View(); v.Name != "home" {
		t.Fatalf("BACK from BROWSERS gave %+v", v)
	}
}

// After a merge from a PR's page, the page shows the result, then goes back to the list.
func TestAMergeReturnsToTheList(t *testing.T) {
	g := newRig(t)
	g.r.cfg.Perform = func(ctx context.Context, a layout.Action, hold bool) Outcome {
		g.done <- fmt.Sprintf("%s hold=%v", a.Kind, hold)
		return Outcome{OK: true, Word: "MERGED"}
	}
	g.set(1, layout.Key{Face: face.Key{Kind: face.Tile}, Tap: &layout.Action{Kind: "view", View: "prs"}, Ident: "prs"})
	g.set(2, layout.Key{Face: face.Key{Kind: face.Tile}, Tap: &layout.Action{Kind: "view", View: "pr", ID: "o/r#1"}, Ident: "pr"})
	g.set(12, gateKey())
	g.wait(2 * time.Second)
	g.down(1)
	g.up(1)
	g.down(2)
	g.up(2)
	g.wait(2 * time.Second)
	g.down(12)
	g.wait(1300 * time.Millisecond)
	g.up(12)
	g.expect("gate hold=true")
	g.wait(time.Second)
	if v := g.r.View(); v.Name != "pr" {
		t.Fatalf("left the PR page before MERGED showed: %+v", v)
	}
	if f := g.face(12); f.Flash != "MERGED" {
		t.Fatalf("flash %q", f.Flash)
	}
	g.wait(3 * time.Second)
	if v := g.r.View(); v.Name != "prs" {
		t.Fatalf("after MERGED the page is %+v, want the list", v)
	}
}

// A copied-link start reads the clipboard on its own tap only, and starts only a link its launcher takes.
func TestClipStart(t *testing.T) {
	g := newRig(t)
	reads := 0
	clip := "https://example.com/not-a-case"
	g.r.cfg.Clip = func() string { reads++; return clip }
	cfg := &config.Config{Launchers: []config.Launcher{{Name: "Case", Match: `https://cases\.example\.com/c/\d+`, Dir: t.TempDir(), Prompt: "/investigate {link}"}}}
	b, _ := json.Marshal(cfg)
	path := filepath.Join(t.TempDir(), "config.json")
	os.WriteFile(path, b, 0o600)
	cfg, _ = config.Load(path)
	g.r.cfg.Cfg = cfg
	g.set(2, layout.Key{Face: face.Key{Kind: face.Tile}, Tap: &layout.Action{Kind: "clipstart", ID: "Case"}, Ident: "start:Case"})
	g.wait(5 * time.Second)
	if reads != 0 {
		t.Fatalf("the clipboard was read %d times without a tap", reads)
	}
	g.down(2)
	g.up(2)
	g.expect("")
	g.wait(Frame)
	if f := g.face(2); f.Name != "COPY A CASE LINK FIRST" {
		t.Fatalf("a link no launcher takes should ask for one, got %+v", f)
	}
	clip = "https://cases.example.com/c/42"
	g.wait(6 * time.Second)
	g.down(2)
	g.up(2)
	g.expect("start hold=false")
	if reads != 2 {
		t.Fatalf("reads %d, want one per tap", reads)
	}
}

func TestOnlyChangedKeysAreSent(t *testing.T) {
	g := newRig(t)
	g.wait(time.Second)
	before := g.sends
	g.wait(3 * time.Second)
	if g.sends != before {
		t.Fatalf("%d sends with nothing changed", g.sends-before)
	}
	g.set(3, layout.Key{Face: face.Key{Kind: face.Count, Name: "7"}, Ident: "x"})
	g.wait(Frame)
	if g.sends != before+1 {
		t.Fatalf("%d sends for one changed key", g.sends-before)
	}
}

// An apply says APPLYING while Atlantis works, then APPLIED (or APPLY FAILED) once the PR reports it.
func TestAnApplyReadsBack(t *testing.T) {
	for _, result := range []string{"applied", "failed"} {
		g := newRig(t)
		gate := gates.Gate{Kind: gates.Apply, Number: 7, Repo: "o/infra", Project: "prod"}
		var mu sync.Mutex
		snap := live.Snapshot{PRs: map[string]github.PR{}}
		g.r.cfg.Snap = func() live.Snapshot { mu.Lock(); defer mu.Unlock(); return snap }
		g.r.cfg.Perform = func(ctx context.Context, a layout.Action, hold bool) Outcome {
			g.done <- fmt.Sprintf("%s hold=%v", a.Kind, hold)
			return Outcome{OK: true, Pending: true}
		}
		g.set(12, layout.Key{Face: face.Key{Kind: face.Tile, Name: "HOLD TO APPLY"}, Hold: &layout.Action{Kind: "gate", Gate: &gate}, HoldMs: 1200, Ident: "apply"})
		g.wait(2 * time.Second)
		g.down(12)
		g.wait(1300 * time.Millisecond)
		if f := g.face(12); f.Flash != "APPLYING" || !f.FlashBusy {
			t.Fatalf("while held after firing: %+v", f)
		}
		g.up(12)
		g.expect("gate hold=true")
		g.wait(time.Second)
		if f := g.face(12); f.Flash != "APPLYING" || !f.FlashBusy {
			t.Fatalf("while Atlantis works: flash %q busy %v", f.Flash, f.FlashBusy)
		}
		mu.Lock()
		snap.PRs["o/infra#7"] = github.PR{Key: "o/infra#7", Atlantis: &github.Atlantis{Projects: []github.AtlantisProject{{Dir: "prod", Plan: "planned", Applied: result}}}}
		mu.Unlock()
		g.wait(time.Second)
		want := map[string]string{"applied": "APPLIED", "failed": "APPLY FAILED"}[result]
		if f := g.face(12); f.Flash != want || f.FlashOK != (result == "applied") {
			t.Fatalf("after Atlantis said %s: flash %q ok %v", result, f.Flash, f.FlashOK)
		}
	}
}

// A press on a key that became something else a moment ago does nothing: one press too many after BACK must not
// bring home's first chat forward. A moment later the same key works.
func TestAKeyJustChangedIgnoresATap(t *testing.T) {
	g := newRig(t)
	g.set(0, layout.Key{Face: face.Key{Kind: face.Tile}, Tap: &layout.Action{Kind: "raise", Tty: "ttys001"}, Ident: "back"})
	g.wait(2 * time.Second)
	g.set(0, layout.Key{Face: face.Key{Kind: face.Chat}, Tap: &layout.Action{Kind: "raise", Tty: "ttys001"}, Ident: "chat:aa01"})
	g.wait(Frame)
	g.down(0)
	g.up(0)
	g.expect("")
	g.wait(layout.TapGuard)
	g.down(0)
	g.up(0)
	g.expect("raise hold=false")
}

func TestTheLogSaysWhenTheKeysComeAndGo(t *testing.T) {
	var mu sync.Mutex
	var lines []string
	r := New(Config{
		Send:   func(msg any) error { return nil },
		Draw:   func(f face.Key) ([]byte, error) { return json.Marshal(f) },
		Snap:   func() live.Snapshot { return live.Snapshot{} },
		Layout: func(in layout.Input) [layout.N]layout.Key { return [layout.N]layout.Key{} },
		Log: func(format string, args ...any) {
			mu.Lock()
			defer mu.Unlock()
			lines = append(lines, fmt.Sprintf(format, args...))
		},
	})
	count := func(prefix string) int {
		mu.Lock()
		defer mu.Unlock()
		n := 0
		for _, l := range lines {
			if strings.HasPrefix(l, prefix) {
				n++
			}
		}
		return n
	}
	appear := func() {
		for i := 0; i < layout.N; i++ {
			ev := Event{Event: "willAppear", Context: fmt.Sprintf("ctx%d", i)}
			ev.Payload.Coordinates = &struct {
				Column int `json:"column"`
				Row    int `json:"row"`
			}{i % layout.Cols, i / layout.Cols}
			r.Handle(ev)
		}
	}
	if r.Shown() != 0 {
		t.Fatalf("shown before any key appeared: %d", r.Shown())
	}
	appear()
	if r.Shown() != layout.N || count("keys: the device shows") != 1 {
		t.Fatalf("after %d keys appeared: shown %d, lines %q", layout.N, r.Shown(), lines)
	}
	r.Handle(Event{Event: "willDisappear", Context: "not-a-key"})
	for i := 0; i < layout.N; i++ {
		r.Handle(Event{Event: "willDisappear", Context: fmt.Sprintf("ctx%d", i)})
	}
	if r.Shown() != 0 || count("keys: none shown") != 1 {
		t.Fatalf("after every key went: shown %d, lines %q", r.Shown(), lines)
	}
	r.Handle(Event{Event: "willDisappear", Context: "ctx0"}) // again: nothing was shown, so no second line
	appear()
	if count("keys: the device shows") != 2 || count("keys: none shown") != 1 {
		t.Fatalf("after the keys came back: lines %q", lines)
	}
}

// In a call he may listen for ten minutes or more without touching keyboard, mouse or deck, and the call's keys are
// what he presses then: quiet time in a call is not away, so the faces keep showing the mic and the first press
// acts. A deck that went away before the call wakes once the call's keys are up. A locked screen still only wakes.
func TestQuietTimeInACallIsNotAway(t *testing.T) {
	g := newRig(t)
	g.set(10, layout.Key{Face: face.Key{Kind: face.Chat}, Tap: &layout.Action{Kind: "raise"}, Ident: "s:1"})
	g.idle = 11 * time.Minute
	g.wait(11 * time.Minute) // away before the call
	g.r.checkIdle()
	g.wait(time.Second)
	g.set(10, layout.Key{Face: face.Key{Kind: face.Tile, Name: "MIC ON"}, Tap: &layout.Action{Kind: "call", Text: "mic"}, Ident: "call:mic:on"})
	g.wait(2 * time.Second) // the call starts: its keys come up
	g.down(10)
	g.up(10)
	g.expect("call hold=false")
	g.wait(11 * time.Minute) // still quiet, still in the call
	g.r.checkIdle()
	g.down(10)
	g.up(10)
	g.expect("call hold=false")
	g.lock = true
	g.r.checkIdle()
	g.wait(2 * time.Second)
	g.down(10)
	g.up(10)
	g.expect("")
}

func hintKey() layout.Key {
	k := gateKey()
	k.Tap = &layout.Action{Kind: "say", Lines: []string{"HOLD FOR", "1 SECOND", "TO MERGE"}}
	return k
}

// A tap on a merge key says to hold it; holding it right after is the next thing anyone does, and the hint must not
// hide the hold's fill (it stayed up for SayFor, 5 s, over the fill and the run's word).
func TestAHoldRightAfterTheHintShowsItsFill(t *testing.T) {
	g := newRig(t)
	g.set(6, hintKey())
	g.wait(2 * time.Second)
	g.down(6)
	g.wait(100 * time.Millisecond)
	g.up(6)
	g.expect("") // a hint runs nothing
	g.wait(Frame)
	if f := g.face(6); f.Name != "HOLD FOR 1 SECOND TO MERGE" {
		t.Fatalf("the tap shows %+v, want the hint", f)
	}
	g.wait(time.Second)
	g.down(6)
	g.wait(600 * time.Millisecond)
	if f := g.face(6); f.HoldFill <= 0 || f.Name != "HOLD TO MERGE" {
		t.Fatalf("held 0.6 s after the hint, the key shows %+v, want the key with its fill", f)
	}
	g.wait(700 * time.Millisecond)
	g.expect("gate hold=true")
	g.up(6)
}

// While a key's action runs, or shows its result, a tap on it changes nothing: the hint would cover MERGING or
// MERGED.
func TestATapDuringARunOrItsResultKeepsThatFace(t *testing.T) {
	g := newRig(t)
	g.set(6, hintKey())
	g.wait(2 * time.Second)
	g.down(6)
	g.wait(1300 * time.Millisecond)
	g.expect("gate hold=true")
	g.up(6)
	g.wait(500 * time.Millisecond) // the result shows for FlashFor
	g.down(6)
	g.wait(100 * time.Millisecond)
	g.up(6)
	g.wait(Frame)
	if f := g.face(6); f.Flash != "DONE" {
		t.Fatalf("a tap during the result shows %+v, want DONE kept", f)
	}
	g.wait(FlashFor)
	g.r.mu.Lock()
	g.r.inflight["gate:a"] = true // as while a merge runs
	g.r.mu.Unlock()
	g.down(6)
	g.wait(100 * time.Millisecond)
	g.up(6)
	g.expect("")
	g.wait(Frame)
	if f := g.face(6); f.Name == "HOLD FOR 1 SECOND TO MERGE" {
		t.Fatalf("a tap while it runs shows the hint over the run: %+v", f)
	}
}

// Words a key leaves stay where it was for SayFor. When another key moves in under them (an approved run leaves
// COMMANDS and the list closes up), a press there was meant for the words, not for a key nobody has seen: it does
// nothing and the words stay. Once they go, the key under them counts as just shown, so the press guards start then.
func TestWordsOverAnotherKeyTakeNoPress(t *testing.T) {
	g := newRig(t)
	g.set(6, hintKey())
	g.wait(2 * time.Second)
	g.down(6)
	g.wait(100 * time.Millisecond)
	g.up(6)
	g.expect("")
	g.wait(Frame)
	if f := g.face(6); f.Name != "HOLD FOR 1 SECOND TO MERGE" {
		t.Fatalf("the tap shows %+v, want its words", f)
	}
	other := gateKey()
	other.Ident, other.Face.Name = "gate:b", "HOLD TO APPROVE"
	g.set(6, other) // the list closes up under the words
	g.wait(2 * time.Second)
	g.down(6)
	g.wait(1300 * time.Millisecond)
	g.expect("") // past both guards since the key moved in, but it was never shown
	if f := g.face(6); f.Name != "HOLD FOR 1 SECOND TO MERGE" || f.HoldFill > 0 {
		t.Fatalf("held over the words, the key shows %+v, want the words with no fill", f)
	}
	g.up(6)
	g.wait(1700 * time.Millisecond) // the words, said 5.4 s ago, go: the key under them shows from now
	if f := g.face(6); f.Name != "HOLD TO APPROVE" {
		t.Fatalf("after the words the key shows %+v", f)
	}
	g.down(6)
	g.wait(1300 * time.Millisecond)
	g.expect("") // shown for less than HoldGuard: WAIT
	g.up(6)
	g.wait(layout.HoldGuard)
	g.down(6)
	g.wait(1300 * time.Millisecond)
	g.expect("gate hold=true")
	g.up(6)
}

func backKey() layout.Key {
	return layout.Key{Face: face.Key{Kind: face.Tile, Name: "BACK"}, Tap: &layout.Action{Kind: "back"}, Ident: "back"}
}

func approveKey() layout.Key {
	k := gateKey()
	k.Ident, k.Face.Name = "gate:b", "HOLD TO APPROVE"
	return k
}

// Words belong to the page they were said on. A tap's hint, then BACK: the next page's key in that place shows at once
// and takes a hold once it has shown for HoldGuard, though the words' 5 s are not over. They stayed, over a key of a
// page they had nothing to do with (MERGED IN THE CHAT on the list after a merge), and that key took no press.
func TestWordsEndWithTheirPage(t *testing.T) {
	g := newRig(t)
	g.set(0, backKey())
	g.set(6, hintKey())
	g.wait(2 * time.Second)
	g.down(6)
	g.wait(100 * time.Millisecond)
	g.up(6)
	g.expect("")
	g.wait(Frame)
	if f := g.face(6); f.Name != "HOLD FOR 1 SECOND TO MERGE" {
		t.Fatalf("the tap shows %+v, want its words", f)
	}
	g.down(0)
	g.wait(100 * time.Millisecond)
	g.up(0)
	g.set(6, approveKey()) // the page BACK went to has its own key here
	g.wait(Frame)
	if f := g.face(6); f.Name != "HOLD TO APPROVE" {
		t.Fatalf("after BACK the key shows %+v, want the new page's key", f)
	}
	g.wait(layout.HoldGuard)
	g.down(6)
	g.wait(1300 * time.Millisecond)
	g.expect("gate hold=true")
	g.up(6)
}

// A result with words shows them in its key's place, on the page it was pressed on.
func TestAResultShowsItsWordsOnItsPage(t *testing.T) {
	g := newRig(t)
	g.mu.Lock()
	g.lines = []string{"MERGED", "IN THE CHAT"}
	g.mu.Unlock()
	g.set(6, gateKey())
	g.wait(2 * time.Second)
	g.down(6)
	g.wait(1300 * time.Millisecond)
	g.up(6)
	g.expect("gate hold=true")
	g.wait(Frame)
	if f := g.face(6); f.Name != "MERGED IN THE CHAT" {
		t.Fatalf("the result shows %+v, want its words", f)
	}
}

// A result that lands after you left the page says nothing on the page you are on.
func TestAResultAfterThePageChangedShowsNoWords(t *testing.T) {
	g := newRig(t)
	g.mu.Lock()
	g.lines = []string{"MERGED", "IN THE CHAT"}
	g.mu.Unlock()
	g.set(0, backKey())
	g.set(6, gateKey())
	g.wait(2 * time.Second)
	g.down(6)
	g.wait(1300 * time.Millisecond) // the hold fires; its result waits to be read
	g.up(6)
	g.down(0)
	g.wait(100 * time.Millisecond)
	g.up(0)
	g.set(6, approveKey())
	g.expect("gate hold=true") // the result lands now, on the next page
	g.wait(Frame)
	if f := g.face(6); f.Name != "HOLD TO APPROVE" {
		t.Fatalf("the result shows %+v on the page BACK went to, want that page's key", f)
	}
}

// Settle waits for an action the deck started and takes its result, so with a fake clock a result lands on the next
// frame every time; the README's animations are drawn this way, with no sleeps.
func TestSettleTakesAStartedActionsResult(t *testing.T) {
	g := newRig(t)
	g.mu.Lock()
	g.lines = []string{"MERGED", "IN THE CHAT"}
	g.mu.Unlock()
	g.set(6, gateKey())
	g.wait(2 * time.Second)
	g.down(6)
	g.wait(1300 * time.Millisecond) // the hold fires
	g.r.Settle()
	g.wait(Frame)
	if f := g.face(6); f.Name != "MERGED IN THE CHAT" {
		t.Fatalf("after Settle the key shows %+v, want the result's words", f)
	}
	if got := <-g.done; got != "gate hold=true" {
		t.Fatalf("ran %q", got)
	}
	g.up(6)
}

// sendsTo counts the pictures sent to key i's place so far.
func (g *rig) sendsTo(i int) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.perCtx[fmt.Sprintf("ctx%d", i)]
}

// animate moves the clock by d and runs one pass of the motion clock, as Run's ticker would.
func (g *rig) animate(d time.Duration) {
	g.mu.Lock()
	g.now = g.now.Add(d)
	g.mu.Unlock()
	g.r.AnimFrame()
}

// A running action's circle turns: the key spins while the action runs, a tenth of a turn every 100 ms, and the
// motion clock runs at the default frame rate.
func TestARunningActionsCircleTurns(t *testing.T) {
	g := newRig(t)
	g.set(6, gateKey())
	g.wait(2 * time.Second)
	g.down(6)
	g.wait(1300 * time.Millisecond) // the hold fires; the action runs until its result is read
	f := g.face(6)
	if !f.FlashBusy || f.Anim != face.AnimSpin {
		t.Fatalf("running key %+v: want its circle spinning", f)
	}
	if g.r.Moving() != config.DefaultFrameRate {
		t.Fatalf("motion clock rate %d, want %d", g.r.Moving(), config.DefaultFrameRate)
	}
	before := f.Phase
	g.animate(100 * time.Millisecond)
	after := g.face(6).Phase
	// A frame's step is a whole number of nanoseconds (16666666 at 60 a second), so six of them fall short of 100 ms
	// by a few nanoseconds: a millionth of a turn is close enough.
	if d := math.Mod(after-before+1, 1); math.Abs(d-0.1) > 1e-6 {
		t.Fatalf("phase %v then %v: want a tenth of a turn in 100 ms", before, after)
	}
	g.expect("gate hold=true")
	g.up(6)
}

// The motion clock redraws only the keys that move, each at its own rate: a key at 30 frames a second takes a new
// picture every 33 ms, a still key none.
func TestTheMotionClockDrawsOnlyMovingKeys(t *testing.T) {
	g := newRig(t)
	moving := layout.Key{Face: face.Key{Kind: face.Tile, Icon: "circle-notch", Name: "SPIN", Anim: face.AnimSpin, Fps: 30}, Ident: "spin"}
	g.set(3, moving)
	g.set(4, layout.Key{Face: face.Key{Kind: face.Tile, Name: "STILL"}, Ident: "still"})
	g.wait(Frame)
	if g.r.Moving() != 30 {
		t.Fatalf("motion clock rate %d, want 30", g.r.Moving())
	}
	m, s := g.sendsTo(3), g.sendsTo(4)
	for range 3 {
		g.animate(time.Second / 30)
	}
	if got := g.sendsTo(3) - m; got != 3 {
		t.Fatalf("the moving key took %d pictures in three of its frames, want 3", got)
	}
	if got := g.sendsTo(4) - s; got != 0 {
		t.Fatalf("the still key took %d pictures from the motion clock", got)
	}
	// A key at 10 frames a second keeps its picture through its frame: any 100 ms holds one of its frame boundaries,
	// so ten 10 ms steps give it one new picture, wherever they start.
	g.set(5, layout.Key{Face: face.Key{Kind: face.Tile, Icon: "circle-notch", Name: "SLOW", Anim: face.AnimSpin, Fps: 10}, Ident: "slow"})
	g.wait(Frame)
	slow := g.sendsTo(5)
	for range 10 {
		g.animate(10 * time.Millisecond)
	}
	if got := g.sendsTo(5) - slow; got != 1 {
		t.Fatalf("a key at 10 frames a second took %d pictures in 100 ms, want 1", got)
	}
	g.set(3, layout.Key{Face: face.Key{Kind: face.Tile, Name: "STOPPED"}, Ident: "spin"})
	g.set(5, layout.Key{Face: face.Key{Kind: face.Tile, Name: "STOPPED"}, Ident: "slow"})
	g.wait(Frame)
	if g.r.Moving() != 0 {
		t.Fatalf("motion clock rate %d with nothing moving, want 0", g.r.Moving())
	}
}

// While the app is behind, a moving key's frame is dropped, not queued behind others, and counted; every ten seconds
// the log says how many went and how many were dropped.
func TestMovingFramesWaitWhileTheAppIsBehind(t *testing.T) {
	g := newRig(t)
	g.set(3, layout.Key{Face: face.Key{Kind: face.Tile, Icon: "circle-notch", Name: "SPIN", Anim: face.AnimSpin, Fps: 10}, Ident: "spin"})
	g.wait(Frame)
	n := g.sendsTo(3)
	g.mu.Lock()
	g.backlog = AnimBacklog + 1
	g.mu.Unlock()
	g.animate(100 * time.Millisecond)
	if got := g.sendsTo(3) - n; got != 0 {
		t.Fatalf("a moving frame went to an app that is behind (%d sent)", got)
	}
	g.mu.Lock()
	g.backlog = 0
	g.mu.Unlock()
	g.animate(100 * time.Millisecond)
	if got := g.sendsTo(3) - n; got != 1 {
		t.Fatalf("once the app caught up, %d frames went, want 1", got)
	}
	g.animate(10 * time.Second)
	g.mu.Lock()
	defer g.mu.Unlock()
	found := false
	for _, l := range g.logs {
		found = found || strings.HasPrefix(l, "frames: ") && strings.Contains(l, "1 dropped while the app was behind")
	}
	if !found {
		t.Fatalf("no frames line in the log: %q", g.logs)
	}
}

// A moving key on a deck that has gone away (nobody at the desk) stays still.
func TestAnAwayDeckDoesNotMove(t *testing.T) {
	g := newRig(t)
	k := layout.Key{Face: face.Key{Kind: face.Tile, Icon: "circle-notch", Name: "SPIN", Anim: face.AnimSpin, Away: true}, Ident: "spin"}
	g.set(3, k)
	g.wait(Frame)
	if f := g.face(3); f.Anim != "" || f.Phase != 0 {
		t.Fatalf("away key %+v moves", f)
	}
	if g.r.Moving() != 0 {
		t.Fatalf("motion clock rate %d for an away key, want 0", g.r.Moving())
	}
}

// Run's motion clock runs while a key moves, at that key's rate, and stops when nothing moves: on a real clock, a key
// at 60 frames a second takes far more pictures in half a second than a still deck does.
func TestRunsMotionClockFollowsTheMovingKeys(t *testing.T) {
	var mu sync.Mutex
	sends := 0
	moving := true
	r := New(Config{
		Send: func(msg any) error {
			if m, ok := msg.(map[string]any); ok && m["event"] == "setImage" {
				mu.Lock()
				sends++
				mu.Unlock()
			}
			return nil
		},
		Draw: func(f face.Key) ([]byte, error) { return json.Marshal(f) },
		Snap: func() live.Snapshot { return live.Snapshot{} },
		Layout: func(in layout.Input) [layout.N]layout.Key {
			var k [layout.N]layout.Key
			mu.Lock()
			defer mu.Unlock()
			if moving {
				k[0] = layout.Key{Face: face.Key{Kind: face.Tile, Icon: "circle-notch", Name: "SPIN", Anim: face.AnimSpin, Fps: 60}, Ident: "spin"}
			} else {
				k[0] = layout.Key{Face: face.Key{Kind: face.Tile, Name: "STILL"}, Ident: "spin"}
			}
			return k
		},
	})
	ev := Event{Event: "willAppear", Context: "ctx0"}
	ev.Payload.Coordinates = &struct {
		Column int `json:"column"`
		Row    int `json:"row"`
	}{0, 0}
	r.Handle(ev)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.Run(ctx); close(done) }()
	r.Kick()
	count := func(d time.Duration) int {
		mu.Lock()
		before := sends
		mu.Unlock()
		time.Sleep(d)
		mu.Lock()
		defer mu.Unlock()
		return sends - before
	}
	time.Sleep(50 * time.Millisecond)
	if n := count(500 * time.Millisecond); n < 10 {
		cancel()
		<-done
		t.Fatalf("a key at 60 frames a second took %d pictures in half a second", n)
	}
	mu.Lock()
	moving = false
	mu.Unlock()
	r.Kick()
	time.Sleep(100 * time.Millisecond)
	if n := count(500 * time.Millisecond); n > 2 {
		cancel()
		<-done
		t.Fatalf("a still deck took %d pictures in half a second: the motion clock did not stop", n)
	}
	cancel()
	<-done
}

// A playing picture's phase is seconds into its animation, in whole frames of its key's rate.
func TestAPicturePlaysInSeconds(t *testing.T) {
	g := newRig(t)
	g.set(3, layout.Key{Face: face.Key{Kind: face.Picture, Image: "x", Span: 1, Anim: face.AnimPlay, Fps: 10}, Ident: "pic"})
	g.wait(Frame)
	if p := g.face(3).Phase; math.Abs(p-0.1) > 1e-9 {
		t.Fatalf("phase %v after 100 ms, want 0.1 s", p)
	}
	g.animate(250 * time.Millisecond)
	if p := g.face(3).Phase; math.Abs(p-0.3) > 1e-9 {
		t.Fatalf("phase %v after 350 ms at 10 frames a second, want 0.3 s", p)
	}
}

// A key's picture moves only when it has frames to show: a still picture and one on its way take no pictures from the
// motion clock, and an animated one takes one each time its frame changes, not one each tick. A key drawn while its
// picture was on its way is drawn again when it arrives, and on an away deck a picture keeps still.
func TestAPictureMovesOnlyWithItsFrames(t *testing.T) {
	g := newRig(t)
	frame := map[string]float64{"still.png": 0, "anim.gif": 0.1, "late.png": -1} // -1 on its way, 0 still, else a frame's length
	g.mu.Lock()
	g.clock = func(k face.Key, t float64) (float64, bool) {
		g.mu.Lock()
		d := frame[k.Image]
		g.mu.Unlock()
		switch {
		case d < 0:
			return -1, false
		case d == 0:
			return 0, false
		}
		return math.Floor(t/d+1e-9) * d, true
	}
	g.mu.Unlock()
	g.set(3, layout.Key{Face: face.Key{Kind: face.Tile, Image: "still.png", Name: "STILL"}, Ident: "still"})
	g.set(4, layout.Key{Face: face.Key{Kind: face.Tile, Image: "anim.gif", Name: "ANIM"}, Ident: "anim"})
	g.set(5, layout.Key{Face: face.Key{Kind: face.Tile, Image: "late.png", Name: "LATE"}, Ident: "late"})
	g.wait(Frame)
	if g.r.Moving() != config.DefaultFrameRate {
		t.Fatalf("motion clock rate %d, want %d for the animated picture", g.r.Moving(), config.DefaultFrameRate)
	}
	still, anim := g.sendsTo(3), g.sendsTo(4)
	for range config.DefaultFrameRate {
		g.animate(time.Second / time.Duration(config.DefaultFrameRate))
	}
	if got := g.sendsTo(4) - anim; got != 10 {
		t.Fatalf("a picture of 100 ms frames took %d pictures in a second, want 10", got)
	}
	if got := g.sendsTo(3) - still; got != 0 {
		t.Fatalf("a still picture took %d pictures from the motion clock", got)
	}
	if f := g.face(5); f.Phase != -1 || f.Anim != "" {
		t.Fatalf("a picture on its way: %+v", f)
	}
	late := g.sendsTo(5)
	g.mu.Lock()
	frame["late.png"] = 0
	g.mu.Unlock()
	g.wait(Frame)
	if got := g.sendsTo(5) - late; got != 1 {
		t.Fatalf("the key took %d pictures when its picture arrived, want 1", got)
	}
	g.set(4, layout.Key{Face: face.Key{Kind: face.Tile, Image: "anim.gif", Name: "ANIM", Away: true}, Ident: "anim"})
	g.wait(Frame)
	if f := g.face(4); f.Anim != "" || f.Phase != 0 || g.r.Moving() != 0 {
		t.Fatalf("an away picture moves: %+v, clock %d", f, g.r.Moving())
	}
}

// A picture's frames step one a tick of the motion clock, though the ticks come a few milliseconds early or late: a
// frame taken from the moment itself showed twice and skipped the next when the ticks fell near the frames' starts,
// about seven times in ten seconds of a 24 fps video across the deck (2026-12-12).
func TestAnAnimationStepsOneFrameATick(t *testing.T) {
	g := newRig(t)
	g.mu.Lock()
	g.clock = func(k face.Key, at float64) (float64, bool) { return math.Floor(at*24) / 24, true } // a frame's start
	start := g.now                                                                                 // the clock starts with the runtime: its ticks fall on the frames' starts
	g.mu.Unlock()
	g.set(3, layout.Key{Face: face.Key{Kind: face.Picture, Image: "x", Span: 1, Anim: face.AnimPlay, Fps: 24}, Ident: "pic"})
	g.r.Frame()
	g.r.clockStarts(start, 24)
	every := time.Second / 24
	jitter := []time.Duration{-9, 4, -2, 11, -12, 7, 0, -5, 3, -11} // milliseconds, late and early
	prev := -1.0
	for k := 1; k <= 240; k++ {
		g.mu.Lock()
		g.now = start.Add(time.Duration(k)*every + jitter[k%len(jitter)]*time.Millisecond)
		g.mu.Unlock()
		g.r.AnimFrame()
		p := g.face(3).Phase
		if prev >= 0 && math.Abs(p-prev-1.0/24) > 1e-6 && !(p < prev && p < 1e-6) {
			t.Fatalf("tick %d: phase %.4f after %.4f, want one frame on", k, p, prev)
		}
		prev = p
		// A whole frame drawn late between this tick and the next, for a change or the layout's second, shows this
		// tick's frame: it showed the next one early and then held it.
		g.mu.Lock()
		g.now = start.Add(time.Duration(k)*every + every*7/10)
		g.mu.Unlock()
		g.r.Frame()
		if p2 := g.face(3).Phase; math.Abs(p2-p) > 1e-9 {
			t.Fatalf("tick %d: a frame between ticks moved the picture from %.4f to %.4f", k, p, p2)
		}
	}
	g.r.mu.Lock()
	missed, twice := g.r.frames.missed, g.r.frames.twice
	g.r.mu.Unlock()
	if missed != 0 || twice != 0 {
		t.Errorf("ticks up to 12 ms off: %d missed, %d twice, want none", missed, twice)
	}
}

// The frames line says how the motion clock kept time: ticks missed while the loop was busy over half a tick, and ticks
// that came twice.
func TestTheFramesLineCountsMissedTicks(t *testing.T) {
	g := newRig(t)
	g.mu.Lock()
	start := g.now
	g.mu.Unlock()
	g.set(3, layout.Key{Face: face.Key{Kind: face.Picture, Image: "x", Span: 1, Anim: face.AnimPlay, Fps: 24}, Ident: "pic"})
	g.r.Frame()
	g.r.clockStarts(start, 24)
	every := time.Second / 24
	for _, at := range []time.Duration{every, 2 * every, 4 * every, 7 * every, 7*every + every/3, 8 * every, 300 * every} {
		g.mu.Lock()
		g.now = start.Add(at)
		g.mu.Unlock()
		g.r.AnimFrame()
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	found := false
	for _, l := range g.logs {
		found = found || strings.HasPrefix(l, "frames: ") && strings.Contains(l, "; ticks missed 294, twice 1")
	}
	if !found {
		t.Errorf("no frames line with the missed and doubled ticks: %q", g.logs)
	}
}

// The five-second idle read runs beside the loop, not in it, and one at a time: it runs ioreg twice, about 50 ms, which
// held up the motion clock and made a video stutter every five seconds.
func TestTheIdleReadDoesNotHoldUpTheLoop(t *testing.T) {
	g := newRig(t)
	release := make(chan struct{})
	var reads atomic.Int32
	g.r.cfg.Idle = func() (time.Duration, bool) { reads.Add(1); <-release; return 0, false }
	done := make(chan struct{})
	go func() {
		g.r.checkIdleSoon()
		g.r.checkIdleSoon() // the first is still reading: no second read
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("checkIdleSoon waited for the idle read")
	}
	close(release)
	deadline := time.Now().Add(2 * time.Second)
	for g.r.idling.Load() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if n := reads.Load(); n != 1 {
		t.Fatalf("%d idle reads at once, want 1", n)
	}
	g.r.checkIdleSoon() // once the last read is done, the next one runs
	for g.r.idling.Load() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if n := reads.Load(); n != 2 {
		t.Fatalf("%d idle reads after the first ended, want 2", n)
	}
}
