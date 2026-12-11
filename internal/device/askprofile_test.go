package device

import (
	"context"
	"encoding/json"
	"fmt"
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
}

func newProfileRig(t *testing.T, profile string) *profileRig {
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
		Draw:    func(face.Key) ([]byte, error) { return []byte("x"), nil },
		Snap:    func() live.Snapshot { return live.Snapshot{} },
		Perform: func(context.Context, layout.Action, bool) Outcome { return Outcome{} },
		Now:     func() time.Time { g.mu.Lock(); defer g.mu.Unlock(); return g.now },
		Layout:  func(layout.Input) [layout.N]layout.Key { return [layout.N]layout.Key{} },
		Log: func(format string, args ...any) {
			g.mu.Lock()
			g.lines = append(g.lines, fmt.Sprintf(format, args...))
			g.mu.Unlock()
		},
		Plugin:  "REG-UUID",
		Profile: profile,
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
