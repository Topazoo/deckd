package device

import (
	"fmt"
	"slices"
	"testing"
)

// The deck tells deckd when nobody can see it: the screen is locked, or no deckd key shows (another profile, or the
// device asleep or unplugged), and when it is seen again. deckd's reads slow down in between (audit 2026-12-08,
// lifecycle 10). Each change is told once.
func TestTheDeckSaysWhenNobodyCanSeeIt(t *testing.T) {
	g := newRig(t)
	var got []string
	g.r.mu.Lock()
	g.r.cfg.Quiet = func(quiet bool, why string) { got = append(got, fmt.Sprintf("%v %s", quiet, why)) }
	g.r.mu.Unlock()
	g.lock = true
	g.r.checkIdle()
	g.r.checkIdle()
	g.lock = false
	g.r.checkIdle()
	for i := 0; i < 15; i++ {
		g.r.Handle(Event{Event: "willDisappear", Context: fmt.Sprintf("ctx%d", i)})
	}
	g.r.checkIdle()
	ev := Event{Event: "willAppear", Context: "ctx0"}
	ev.Payload.Coordinates = &struct {
		Column int `json:"column"`
		Row    int `json:"row"`
	}{0, 0}
	g.r.Handle(ev)
	want := []string{"true the screen is locked", "false ", "true no deckd key shows", "false "}
	if !slices.Equal(got, want) {
		t.Fatalf("told %q, want %q", got, want)
	}
}

// Before the app shows any key the deck counts as not seen, so deckd's reads start slow and the first key shown
// brings them up at once; a deck that never shows deckd's keys never reads at full pace.
func TestTheDeckIsNotSeenBeforeItsKeysShow(t *testing.T) {
	r := New(Config{})
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.quiet {
		t.Fatal("a new deck counts as seen")
	}
}
