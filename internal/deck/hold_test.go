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

// mergeCommand is a COMMANDS key for a merge the deck will not do: a tap copies it and goes to its chat, and it has no
// hold, only why.
func mergeCommand() layout.Key {
	return layout.Key{Face: face.Key{Kind: face.Tile, Icon: "copy", Name: "MERGE WIDGETS #10", State: "RELEASE NOTES"},
		Tap:    &layout.Action{Kind: "handoff"},
		NoHold: &layout.Refusal{Word: "CAN'T MERGE", Why: "NOT YOUR PR"}, Ident: "cmd:s1:merge"}
}

// A hold on a key that cannot hold now says why and does nothing: six holds on a merge the deck would not do each
// copied the command and went to its chat, and read as a hold that does not work (note 87). A tap still taps.
func TestAHoldOnAKeyThatCannotHoldSaysWhy(t *testing.T) {
	g := newRig(t)
	g.set(2, mergeCommand())
	g.wait(2 * time.Second)
	g.down(2)
	if !g.r.holding() {
		t.Fatalf("a press on a key with a why does not draw on the tick")
	}
	g.wait(250 * time.Millisecond)
	if f := g.face(2); f.Flash != "" {
		t.Fatalf("a 0.25 s press already says %q", f.Flash)
	}
	g.wait(200 * time.Millisecond)
	if f := g.face(2); f.Flash != "CAN'T MERGE" || f.Subject != "NOT YOUR PR" || f.FlashOK || f.FlashBusy {
		t.Fatalf("held 0.45 s: flash %q subject %q ok %v busy %v", f.Flash, f.Subject, f.FlashOK, f.FlashBusy)
	}
	g.wait(2 * time.Second)
	g.up(2)
	g.expect("") // no copy, no trip to the chat
	if g.r.holding() {
		t.Fatalf("still drawing on the tick after the key went up")
	}
	g.wait(100 * time.Millisecond)
	if f := g.face(2); f.Flash != "CAN'T MERGE" || f.Subject != "NOT YOUR PR" {
		t.Fatalf("after letting go: flash %q subject %q", f.Flash, f.Subject)
	}
	g.wait(SayFor)
	if f := g.face(2); f.Flash != "" || f.Name != "MERGE WIDGETS #10" {
		t.Fatalf("why still shows after %v: %q %q", SayFor, f.Flash, f.Name)
	}
	g.down(2)
	g.wait(200 * time.Millisecond)
	g.up(2)
	g.expect("handoff hold=false")
}

// A hold that goes away under the finger because the key can no longer hold (its chat started working) says why,
// not CHANGED.
func TestAHoldThatGoesAwaySaysWhy(t *testing.T) {
	g := newRig(t)
	k := layout.Key{Face: face.Key{Kind: face.Chat, Name: "deck work", State: "RUN? 1M"}, Tap: &layout.Action{Kind: "raise"},
		Hold: &layout.Action{Kind: "runInChat"}, HoldMs: 1000, Ident: "chat:s1"}
	g.set(0, k)
	g.wait(2 * time.Second)
	g.down(0)
	g.wait(400 * time.Millisecond)
	k.Hold, k.HoldMs, k.NoHold = nil, 0, &layout.Refusal{Word: "CAN'T RUN", Why: "CHAT IS BUSY"}
	g.set(0, k)
	g.wait(200 * time.Millisecond)
	if f := g.face(0); f.Flash != "CHAT IS BUSY" {
		t.Fatalf("hold gone under the finger: flash %q", f.Flash)
	}
	g.wait(time.Second)
	g.up(0)
	g.expect("")
}
