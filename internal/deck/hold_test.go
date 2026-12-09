package deck

import (
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/layout"
)

func waitingChat() layout.Key {
	return layout.Key{Face: face.Key{Kind: face.Chat, Name: "billing-api", State: "YOUR TURN", Lane: face.Turn, HoldWord: "SET ASIDE"},
		Tap: &layout.Action{Kind: "raise"}, Hold: &layout.Action{Kind: "later", Session: "s1"}, HoldMs: 1000, Ident: "chat:s1"}
}

func awakeKey() layout.Key {
	return layout.Key{Face: face.Key{Kind: face.Tile, Lines: []string{"HOLD TO", "KEEP AWAKE"}}, Tap: &layout.Action{Kind: "say", Lines: []string{"HOLD TO", "KEEP AWAKE"}},
		Hold: &layout.Action{Kind: "awake"}, HoldMs: 1000, Ident: "more:awake"}
}

// A tap on a key with a hold shows nothing of the hold: KEEP HOLDING / LET GO = CANCEL flashed on every tap (taps
// were 8 of 8 presses in a day, the longest 253 ms). Past TapMax the hold's face shows (audit 2026-12-08).
func TestATapOnAHoldKeyShowsNoHoldFace(t *testing.T) {
	g := newRig(t)
	g.set(2, awakeKey())
	g.wait(2 * time.Second)
	g.down(2)
	g.wait(250 * time.Millisecond)
	if f := g.face(2); f.HoldFill > 0 {
		t.Fatalf("a 0.25 s tap showed the hold face (fill %.2f)", f.HoldFill)
	}
	g.wait(200 * time.Millisecond)
	if f := g.face(2); f.HoldFill <= 0 {
		t.Fatalf("a 0.45 s hold shows no hold face")
	}
	g.up(2)
}

// A hold let go before it fires says CANCELLED for a second: a silent let-go read as a key that does not work.
func TestAHoldLetGoEarlySaysCancelled(t *testing.T) {
	g := newRig(t)
	g.set(2, awakeKey())
	g.wait(2 * time.Second)
	g.down(2)
	g.wait(500 * time.Millisecond)
	g.up(2)
	g.expect("")
	g.wait(100 * time.Millisecond)
	if f := g.face(2); f.Name != "CANCELLED" {
		t.Fatalf("after letting go early the key shows %q %q, want CANCELLED", f.Name, f.Flash)
	}
	g.wait(time.Second)
	if f := g.face(2); f.Name == "CANCELLED" {
		t.Fatalf("CANCELLED still shows after a second")
	}
}

// A held waiting chat shows its hold and what it does, and once it fires says SET ASIDE, not RUNNING with a ring;
// after the finger lifts, the word stays a moment where the chat was, as the chat has left home (audit 2026-12-08).
func TestAHeldChatSaysItIsSetAside(t *testing.T) {
	g := newRig(t)
	g.set(0, waitingChat())
	g.wait(2 * time.Second)
	g.down(0)
	g.wait(500 * time.Millisecond)
	if f := g.face(0); f.HoldFill <= 0 || f.HoldWord != "SET ASIDE" {
		t.Fatalf("a held chat shows fill %.2f and %q, want its hold and SET ASIDE", f.HoldFill, f.HoldWord)
	}
	g.wait(600 * time.Millisecond)
	if f := g.face(0); f.Flash != "SET ASIDE" || f.FlashBusy || !f.FlashOK {
		t.Fatalf("once fired the chat shows %q (busy %v, ok %v), want SET ASIDE done", f.Flash, f.FlashBusy, f.FlashOK)
	}
	g.set(0, layout.Key{Face: face.Key{Kind: face.Chat, Name: "web-app", State: "YOUR TURN"}, Tap: &layout.Action{Kind: "raise"}, Ident: "chat:s2"})
	g.wait(100 * time.Millisecond)
	g.up(0)
	g.wait(100 * time.Millisecond)
	if f := g.face(0); f.Flash != "SET ASIDE" {
		t.Fatalf("right after letting go the key shows %q %q, want SET ASIDE where the chat was", f.Name, f.Flash)
	}
	g.wait(2 * time.Second)
	if f := g.face(0); f.Name != "web-app" {
		t.Fatalf("the next chat does not show after the word: %q %q", f.Name, f.Flash)
	}
}
