package device

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/layout"
)

// profileRig is a runtime whose sends and log lines are kept, on a clock the test moves a second at a time.
type profileRig struct {
	r     *Runtime
	mu    sync.Mutex
	now   time.Time
	asks  []string // "<context> <device> <profile>" of each switchToProfile sent
	lines []string
	again []string // why, for each relaunch the runtime asked for
	ran   []string // the kind of each action Perform was given
}

func newProfileRig(t *testing.T, profile string, leaveAlone ...string) *profileRig {
	t.Helper()
	g := &profileRig{now: time.Date(2026, 12, 8, 3, 38, 0, 0, time.UTC)}
	g.r = New(Config{
		Send: func(msg any) error {
			b, _ := json.Marshal(msg)
			var m struct {
				Event, Context, Device string
				Payload                struct{ Profile string }
			}
			_ = json.Unmarshal(b, &m)
			if m.Event == "switchToProfile" {
				g.mu.Lock()
				g.asks = append(g.asks, m.Context+" "+m.Device+" "+m.Payload.Profile)
				g.mu.Unlock()
			}
			return nil
		},
		Draw: func(face.Key) ([]byte, error) { return []byte("x"), nil },
		Snap: func() live.Snapshot { return live.Snapshot{} },
		Perform: func(_ context.Context, a layout.Action, _ bool) Outcome {
			g.mu.Lock()
			g.ran = append(g.ran, a.Kind)
			g.mu.Unlock()
			return Outcome{OK: true}
		},
		Now:    func() time.Time { g.mu.Lock(); defer g.mu.Unlock(); return g.now },
		Layout: func(layout.Input) [layout.N]layout.Key { return [layout.N]layout.Key{} },
		Log: func(format string, args ...any) {
			g.mu.Lock()
			g.lines = append(g.lines, fmt.Sprintf(format, args...))
			g.mu.Unlock()
		},
		Plugin:     "REG-UUID",
		Profile:    profile,
		LeaveAlone: leaveAlone,
		Relaunch: func(why string) {
			g.mu.Lock()
			g.again = append(g.again, why)
			g.mu.Unlock()
		},
	})
	return g
}

func (g *profileRig) relaunches() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.again...)
}

func (g *profileRig) wait(seconds int) {
	for range seconds {
		g.mu.Lock()
		g.now = g.now.Add(time.Second)
		g.mu.Unlock()
		g.r.Frame()
	}
}

func (g *profileRig) asked() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.asks...)
}

func (g *profileRig) logged(part string) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	n := 0
	for _, l := range g.lines {
		if strings.Contains(l, part) {
			n++
		}
	}
	return n
}

func connect(device string, typ, cols, rows int) Event {
	ev := Event{Event: "deviceDidConnect", Device: device}
	ev.DeviceInfo = &struct {
		Name string `json:"name"`
		Type int    `json:"type"`
		Size struct {
			Columns int `json:"columns"`
			Rows    int `json:"rows"`
		} `json:"size"`
	}{Name: "Stream Deck " + device, Type: typ}
	ev.DeviceInfo.Size.Columns, ev.DeviceInfo.Size.Rows = cols, rows
	return ev
}

func appearOn(device, ctx string, i int) Event {
	ev := Event{Event: "willAppear", Context: ctx, Device: device}
	ev.Payload.Coordinates = &struct {
		Column int `json:"column"`
		Row    int `json:"row"`
	}{i % layout.Cols, i / layout.Cols}
	return ev
}

// A deck that starts to a device showing none of its keys asks the app once for its own profile, 30 s after the
// device connected (seen 2026-12-08: 9 of 9 starts from 03:38 to 08:48 sat on another profile, for 5 h 46 min).
func TestTheDeckAsksOnceForItsProfileWhenItStartsToNoKeys(t *testing.T) {
	g := newProfileRig(t, "profiles/deckd")
	g.r.Handle(connect("D1", 0, 5, 3))
	g.wait(29)
	if a := g.asked(); len(a) != 0 {
		t.Fatalf("asked before 30 s: %q", a)
	}
	g.wait(2)
	if a := g.asked(); len(a) != 1 || a[0] != "REG-UUID D1 profiles/deckd" {
		t.Fatalf("30 s after start with no key: %q, want one switchToProfile with the plugin's id", a)
	}
	if g.logged("asked the Stream Deck app for deckd's profile") != 1 {
		t.Errorf("no log line says it asked: %q", g.lines)
	}
	// Once a run: a declined install, a wake or the device coming back never asks again.
	g.wait(60)
	g.r.Handle(Event{Event: "systemDidWakeUp"})
	g.r.Handle(Event{Event: "deviceDidDisconnect", Device: "D1"})
	g.r.Handle(connect("D1", 0, 5, 3))
	g.wait(60)
	if a := g.asked(); len(a) != 1 {
		t.Fatalf("asked again: %q", a)
	}
}

// A device that shows the deck's keys is never asked, whichever event comes first; and a profile picked by hand
// later in the run stays.
func TestTheDeckLeavesAChosenProfileAlone(t *testing.T) {
	g := newProfileRig(t, "profiles/deckd")
	g.r.Handle(connect("D1", 0, 5, 3))
	g.r.Handle(appearOn("D1", "c0", 0))
	g.wait(40)
	g.r.Handle(Event{Event: "willDisappear", Context: "c0", Device: "D1"}) // switched away by hand
	g.wait(90)
	if a := g.asked(); len(a) != 0 {
		t.Fatalf("asked although its keys showed: %q", a)
	}
	h := newProfileRig(t, "profiles/deckd")
	h.r.Handle(appearOn("D2", "c0", 0)) // the key before the device's connect
	h.r.Handle(connect("D2", 0, 5, 3))
	h.wait(90)
	if a := h.asked(); len(a) != 0 {
		t.Fatalf("asked although its keys showed first: %q", a)
	}
}

// deckd's profile is for a 5 x 3 Stream Deck: another device is never switched to it, and the log says why it shows
// no keys. With no profile set (preview), nothing is asked.
func TestTheDeckAsksOnlyWhereItsProfileFits(t *testing.T) {
	g := newProfileRig(t, "profiles/deckd")
	g.r.Handle(connect("XL", 2, 8, 4))
	g.r.Handle(connect("D1", 0, 5, 3))
	g.wait(35)
	if a := g.asked(); len(a) != 1 || a[0] != "REG-UUID D1 profiles/deckd" {
		t.Fatalf("asks: %q, want only the 5 x 3 device", a)
	}
	if g.logged("this one has 8 x 4 keys") != 1 {
		t.Errorf("no line says the 8 x 4 device does not fit: %q", g.lines)
	}
	h := newProfileRig(t, "")
	h.r.Handle(connect("D1", 0, 5, 3))
	h.wait(90)
	if a := h.asked(); len(a) != 0 {
		t.Fatalf("asked with no profile set: %q", a)
	}
}

// A device that is gone before its 30 s is not asked.
func TestAGoneDeviceIsNotAsked(t *testing.T) {
	g := newProfileRig(t, "profiles/deckd")
	g.r.Handle(connect("D1", 0, 5, 3))
	g.wait(10)
	g.r.Handle(Event{Event: "deviceDidDisconnect", Device: "D1"})
	g.wait(60)
	if a := g.asked(); len(a) != 0 {
		t.Fatalf("asked a gone device: %q", a)
	}
}

// When deckd starts itself again, the decks the last run left on another profile, chosen by hand or by a Smart Profile,
// are not asked for deckd's profile 30 s in; a deck the last run did not hand over still is.
func TestDecksTheLastRunLeftOnAnotherProfileAreNotAsked(t *testing.T) {
	g := newProfileRig(t, "deckd Profile", "DECK-THEIRS")
	g.r.Handle(connect("DECK-THEIRS", 0, 5, 3))
	g.r.Handle(connect("DECK-NEW", 0, 5, 3))
	g.wait(31)
	if got := g.asked(); !slices.Equal(got, []string{"REG-UUID DECK-NEW deckd Profile"}) {
		t.Fatalf("asks %v, want only the deck not handed over", got)
	}
	if g.logged("the last run left 1 Stream Deck(s) on another profile") != 1 {
		t.Error("no line saying a deck was left alone")
	}
}

// OnOtherProfiles names the connected decks that show none of deckd's keys, and not those that show some.
func TestOnOtherProfilesNamesDecksWithoutDeckdKeys(t *testing.T) {
	g := newProfileRig(t, "deckd Profile")
	g.r.Handle(connect("DECK-MINE", 0, 5, 3))
	g.r.Handle(connect("DECK-THEIRS", 0, 5, 3))
	ev := Event{Event: "willAppear", Context: "ctx0", Device: "DECK-MINE"}
	ev.Payload.Coordinates = &struct {
		Column int `json:"column"`
		Row    int `json:"row"`
	}{0, 0}
	g.r.Handle(ev)
	if got := g.r.OnOtherProfiles(); !slices.Equal(got, []string{"DECK-THEIRS"}) {
		t.Fatalf("on other profiles: %v", got)
	}
}

// A hold on PREVIOUS PROFILE asks the app for the profile that showed before deckd's, on the deck the press came from:
// switchToProfile with no profile named.
func TestPreviousProfileAsksForTheProfileBefore(t *testing.T) {
	g := newProfileRig(t, "deckd Profile")
	g.r.Handle(connect("DECK-MINE", 0, 5, 3))
	ev := Event{Event: "willAppear", Context: "ctx14", Device: "DECK-MINE"}
	ev.Payload.Coordinates = &struct {
		Column int `json:"column"`
		Row    int `json:"row"`
	}{4, 2}
	g.r.Handle(ev)
	key := layout.Key{Ident: "more:profile:back", Hold: &layout.Action{Kind: "profileBack"}}
	g.r.mu.Lock()
	g.r.press[14] = &press{ctx: "ctx14", key: key}
	g.r.mu.Unlock()
	g.r.act(14, key, key.Hold)
	if got := g.asked(); !slices.Equal(got, []string{"REG-UUID DECK-MINE "}) {
		t.Fatalf("asks %v, want one with no profile named, to DECK-MINE", got)
	}
}

// previousProfileHold is a deck showing deckd's key 14, and a hold of PREVIOUS PROFILE there.
func previousProfileHold(t *testing.T) *profileRig {
	g := newProfileRig(t, "deckd Profile")
	g.r.Handle(connect("DECK-MINE", 0, 5, 3))
	ev := Event{Event: "willAppear", Context: "ctx14", Device: "DECK-MINE"}
	ev.Payload.Coordinates = &struct {
		Column int `json:"column"`
		Row    int `json:"row"`
	}{4, 2}
	g.r.Handle(ev)
	key := layout.Key{Ident: "more:profile:back", Hold: &layout.Action{Kind: "profileBack"}}
	g.r.mu.Lock()
	g.r.press[14] = &press{ctx: "ctx14", key: key}
	g.r.keys[14] = key
	g.r.mu.Unlock()
	g.r.act(14, key, key.Hold)
	return g
}

func (g *profileRig) performed() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.ran...)
}

// A hold whose deck still shows deckd's keys BackLook later did nothing, as on a deck whose own profile is deckd's
// (3 of 3 holds on 2026-12-12): the key says so and the Stream Deck app comes forward, where a profile is picked.
func TestPreviousProfileWithNoneBeforeSaysSoAndOpensTheApp(t *testing.T) {
	g := previousProfileHold(t)
	g.wait(1)
	if got := g.performed(); len(got) != 0 {
		t.Fatalf("acted before BackLook: %v", got)
	}
	g.wait(2)
	deadline := time.Now().Add(5 * time.Second)
	for len(g.performed()) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := g.performed(); !slices.Equal(got, []string{"streamdeckApp"}) {
		t.Fatalf("performed %v, want the Stream Deck app brought forward", got)
	}
	g.r.mu.Lock()
	say, ok := g.r.says[14]
	g.r.mu.Unlock()
	if !ok || !strings.Contains(say.f.Name, "NO PROFILE") || !strings.Contains(say.f.Name, "OPENING THE APP") {
		t.Fatalf("the key says %+v", say.f)
	}
	if g.logged("bringing the Stream Deck app forward") != 1 {
		t.Fatal("not logged")
	}
}

// A hold that worked, its deck leaving deckd's profile, is left alone: nothing said, nothing opened.
func TestPreviousProfileThatWorkedIsLeftAlone(t *testing.T) {
	g := previousProfileHold(t)
	g.r.Handle(Event{Event: "willDisappear", Context: "ctx14", Device: "DECK-MINE"})
	g.wait(3)
	time.Sleep(50 * time.Millisecond)
	if got := g.performed(); len(got) != 0 {
		t.Fatalf("performed %v after the deck left", got)
	}
	g.r.mu.Lock()
	_, said := g.r.says[14]
	g.r.mu.Unlock()
	if said {
		t.Fatal("the key said something after the deck left")
	}
}
