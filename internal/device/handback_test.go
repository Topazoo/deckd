package device

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/layout"
)

// showAll announces the deck's keys on device d, as the app does while deckd's profile is on it.
func showAll(g *profileRig, d string) {
	for i := range layout.N {
		g.r.Handle(appearOn(d, d+"-k"+strconv.Itoa(i), i))
	}
}

func waitFor(g *profileRig, d time.Duration) { g.wait(int(d / time.Second)) }

// Seen 2026-12-09 with Stream Deck 7.6.1, twice: closing the lid disconnected the deck, opening it attached the deck
// again, and for an hour the app neither announced deckd's keys again nor sent deckd a press from them. A restart of
// deckd made the app announce them within half a second, both times. So a deck that comes back and is handed none of
// its keys within HandBack asks, once, to be started again.
func TestTheDeckRestartsWhenTheAppKeepsItsKeysAfterAReattach(t *testing.T) {
	g := newProfileRig(t, "profiles/deckd")
	g.r.Handle(connect("D1", 0, 5, 3))
	showAll(g, "D1")
	g.wait(5)
	g.r.Handle(Event{Event: "deviceDidDisconnect", Device: "D1"}) // the lid closes
	g.wait(600)
	if a := g.relaunches(); len(a) != 0 {
		t.Fatalf("asked to start again while the deck was away: %q", a)
	}
	g.r.Handle(connect("D1", 0, 5, 3)) // the lid opens
	waitFor(g, HandBack-time.Second)
	if a := g.relaunches(); len(a) != 0 {
		t.Fatalf("asked to start again before HandBack: %q", a)
	}
	g.wait(2)
	a := g.relaunches()
	if len(a) != 1 || !strings.Contains(a[0], "Stream Deck D1") {
		t.Fatalf("asked %q, want once, naming the deck", a)
	}
	g.wait(120)
	if a := g.relaunches(); len(a) != 1 {
		t.Fatalf("asked again: %q", a)
	}
}

// An app that does hand the keys back after the reconnect keeps the run.
func TestKeysHandedBackInTimeKeepTheRun(t *testing.T) {
	g := newProfileRig(t, "profiles/deckd")
	g.r.Handle(connect("D1", 0, 5, 3))
	showAll(g, "D1")
	g.wait(5)
	g.r.Handle(Event{Event: "deviceDidDisconnect", Device: "D1"})
	g.wait(60)
	g.r.Handle(connect("D1", 0, 5, 3))
	g.wait(2)
	showAll(g, "D1")
	g.wait(120)
	if a := g.relaunches(); len(a) != 0 {
		t.Fatalf("asked to start again although the keys came back: %q", a)
	}
}

// A deck that showed none of deckd's keys when it left (another profile, picked by hand) is not deckd's to restart for,
// and neither is a deck that never showed one.
func TestADeckThatShowedNoKeysIsNotRestartedFor(t *testing.T) {
	g := newProfileRig(t, "profiles/deckd")
	g.r.Handle(connect("D1", 0, 5, 3))
	showAll(g, "D1")
	g.wait(5)
	for i := range layout.N {
		g.r.Handle(Event{Event: "willDisappear", Context: "D1-k" + strconv.Itoa(i), Device: "D1"})
	}
	g.r.Handle(Event{Event: "deviceDidDisconnect", Device: "D1"})
	g.wait(60)
	g.r.Handle(connect("D1", 0, 5, 3))
	g.r.Handle(connect("D2", 0, 5, 3))
	g.r.Handle(Event{Event: "deviceDidDisconnect", Device: "D2"})
	g.r.Handle(connect("D2", 0, 5, 3))
	g.wait(120)
	if a := g.relaunches(); len(a) != 0 {
		t.Fatalf("asked to start again for decks that showed none of its keys: %q", a)
	}
}

// A start again cancels what deckd runs, so it waits for a merge or an apply under way to finish.
func TestTheRestartWaitsForARunningAction(t *testing.T) {
	g := newProfileRig(t, "profiles/deckd")
	g.r.Handle(connect("D1", 0, 5, 3))
	showAll(g, "D1")
	g.wait(5)
	g.r.Handle(Event{Event: "deviceDidDisconnect", Device: "D1"})
	g.wait(60)
	g.r.Handle(connect("D1", 0, 5, 3))
	g.r.mu.Lock()
	g.r.inflight["gate:merge"] = true
	g.r.mu.Unlock()
	waitFor(g, HandBack+30*time.Second)
	if a := g.relaunches(); len(a) != 0 {
		t.Fatalf("asked to start again during a merge: %q", a)
	}
	if g.logged("waiting for the action under way") != 1 {
		t.Errorf("no single line says the restart waits: %q", g.lines)
	}
	g.r.mu.Lock()
	delete(g.r.inflight, "gate:merge")
	g.r.mu.Unlock()
	g.wait(2)
	if a := g.relaunches(); len(a) != 1 {
		t.Fatalf("after the merge: asked %q, want once", a)
	}
}

// The app's device events go to the log, so the next deck that goes dead shows what the app said.
func TestTheDeckLogsTheAppsDeviceEvents(t *testing.T) {
	g := newProfileRig(t, "profiles/deckd")
	g.r.Handle(connect("D1", 0, 5, 3))
	showAll(g, "D1")
	g.r.Handle(Event{Event: "deviceDidDisconnect", Device: "D1"})
	g.r.Handle(Event{Event: "systemDidWakeUp"})
	g.r.Handle(connect("D1", 0, 5, 3))
	for _, want := range []string{
		"device: Stream Deck D1 connected, 5 x 3 keys",
		"device: Stream Deck D1 disconnected while showing deckd's keys",
		"app: the Mac woke",
		"device: Stream Deck D1 is back; waiting",
	} {
		if g.logged(want) != 1 {
			t.Errorf("no single line %q in %q", want, g.lines)
		}
	}
}

// An app that keeps deckd's keys through a disconnect and sends their presses still reaches the deck: the keys stay
// known, and every key is drawn again when the deck is back. The build installed on 2026-12-08 forgot every key on a
// disconnect, so no press counted after the screen locked and unlocked (2026-12-09).
func TestKeysStayKnownThroughADisconnect(t *testing.T) {
	g := newProfileRig(t, "profiles/deckd")
	g.r.Handle(connect("D1", 0, 5, 3))
	showAll(g, "D1")
	g.wait(5)
	g.r.Handle(Event{Event: "deviceDidDisconnect", Device: "D1"})
	g.r.Handle(connect("D1", 0, 5, 3))
	g.r.mu.Lock()
	known, redraw := len(g.r.ctxAt), 0
	for c := range g.r.ctxAt {
		if g.r.sent[c] == "" { // nothing sent yet: drawn at the next frame
			redraw++
		}
	}
	g.r.mu.Unlock()
	if known != layout.N || redraw != layout.N {
		t.Fatalf("after the reconnect: %d keys known, %d to draw again; want %d and %d", known, redraw, layout.N, layout.N)
	}
	g.wait(1)
	g.r.Handle(Event{Event: "keyDown", Context: "D1-k3", Device: "D1"})
	g.r.mu.Lock()
	p := g.r.press[3]
	g.r.mu.Unlock()
	if p == nil {
		t.Fatal("a press on a key shown before the disconnect was not taken")
	}
}

// Keys handed back before the app says the deck connected count too: the app may announce a key first (see
// TestTheDeckLeavesAChosenProfileAlone).
func TestKeysHandedBackBeforeTheConnectKeepTheRun(t *testing.T) {
	g := newProfileRig(t, "profiles/deckd")
	g.r.Handle(connect("D1", 0, 5, 3))
	showAll(g, "D1")
	g.wait(5)
	g.r.Handle(Event{Event: "deviceDidDisconnect", Device: "D1"})
	g.wait(60)
	showAll(g, "D1")
	g.r.Handle(connect("D1", 0, 5, 3))
	g.wait(120)
	if a := g.relaunches(); len(a) != 0 {
		t.Fatalf("asked to start again although the keys came back first: %q", a)
	}
}

// A press on one of deckd's keys after the deck is back shows the app hands them to this run, so it keeps the run
// even when the app announced no key again.
func TestAPressAfterTheReconnectKeepsTheRun(t *testing.T) {
	g := newProfileRig(t, "profiles/deckd")
	g.r.Handle(connect("D1", 0, 5, 3))
	showAll(g, "D1")
	g.wait(5)
	g.r.Handle(Event{Event: "deviceDidDisconnect", Device: "D1"})
	g.r.Handle(connect("D1", 0, 5, 3))
	g.wait(2)
	g.r.Handle(Event{Event: "keyDown", Context: "D1-k3", Device: "D1"})
	g.r.Handle(Event{Event: "keyUp", Context: "D1-k3", Device: "D1"})
	g.wait(120)
	if a := g.relaunches(); len(a) != 0 {
		t.Fatalf("asked to start again although a press came through: %q", a)
	}
}
