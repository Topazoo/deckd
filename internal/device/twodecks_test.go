package device

import (
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/layout"
)

func (g *rig) appearOn(ctx, device string, i int) {
	ev := Event{Event: "willAppear", Context: ctx, Device: device}
	ev.Payload.Coordinates = &struct {
		Column int `json:"column"`
		Row    int `json:"row"`
	}{i % layout.Cols, i / layout.Cols}
	g.r.Handle(ev)
}

func (g *rig) image(ctx string) string { g.mu.Lock(); defer g.mu.Unlock(); return g.sent[ctx] }

// Two decks on deckd's profile both work: each key's picture goes to both, and a press on either acts. The second
// deck's keys used to take the first deck's places, so the first stopped updating and its presses did nothing (audit
// 2026-12-08, lifecycle 9). A deck's newer key at a place replaces its older one, and one deck's key leaving does not
// end a press on the other.
func TestTwoDecksBothWork(t *testing.T) {
	g := newRig(t)
	g.set(0, layout.Key{Face: face.Key{Kind: face.Chat, Name: "billing"}, Tap: &layout.Action{Kind: "raise"}, Ident: "s:1"})
	g.appearOn("second0", "D2", 0)
	g.wait(time.Second)
	if a, b := g.image("ctx0"), g.image("second0"); a == "" || a != b {
		t.Fatalf("the decks show different pictures for key 0 (%d and %d bytes)", len(a), len(b))
	}
	g.down(0)
	g.wait(100 * time.Millisecond)
	g.up(0)
	g.expect("raise hold=false")
	g.wait(time.Second)
	g.r.Handle(Event{Event: "keyDown", Context: "second0"})
	g.wait(100 * time.Millisecond)
	g.r.Handle(Event{Event: "keyUp", Context: "second0"})
	g.expect("raise hold=false")
	g.wait(time.Second)

	g.down(0)
	g.r.Handle(Event{Event: "willDisappear", Context: "second0"})
	g.wait(100 * time.Millisecond)
	g.up(0)
	g.expect("raise hold=false")
	g.wait(time.Second)

	g.appearOn("second0", "D2", 0)
	g.appearOn("second0b", "D2", 0) // the second deck's newer key there
	g.wait(time.Second)
	old := g.image("second0")
	g.set(0, layout.Key{Face: face.Key{Kind: face.Chat, Name: "payments"}, Tap: &layout.Action{Kind: "raise"}, Ident: "s:2"})
	g.wait(time.Second)
	if g.image("second0b") == "" || g.image("second0b") != g.image("ctx0") || g.image("ctx0") == old {
		t.Fatal("the newer key and the first deck did not get the new picture")
	}
	if g.image("second0") != old {
		t.Fatal("the second deck's older key still gets pictures")
	}
}
