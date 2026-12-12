package device

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/topazoo/deckd/internal/face"
)

// Keys go to a Stream Deck MK.2 at its own size (DrawSmall) while every connected deck is one deckd's profile is made
// for; a deck of another size connected beside it brings back the large pictures, and every key is drawn again.
func TestSmallPicturesWhileEveryDeckFits(t *testing.T) {
	g := newRig(t)
	var small, large int
	g.r.cfg.DrawSmall = func(f face.Key) ([]byte, error) { small++; return json.Marshal(f) }
	draw := g.r.cfg.Draw
	g.r.cfg.Draw = func(f face.Key) ([]byte, error) { large++; return draw(f) }
	for i := range g.keys {
		g.keys[i].Face = face.Key{Kind: face.Tile, Name: fmt.Sprintf("K%d", i)}
	}

	g.r.Handle(connect("mk2", 0, 5, 3))
	g.r.Frame()
	if small != 15 || large != 0 {
		t.Fatalf("an MK.2 alone: %d small and %d large pictures, want 15 and 0", small, large)
	}

	small, large = 0, 0
	g.r.Handle(connect("xl", 2, 8, 4))
	g.r.Frame()
	if small != 0 || large != 15 {
		t.Fatalf("with an XL beside it: %d small and %d large pictures, want 0 and 15", small, large)
	}

	small, large = 0, 0
	g.r.cfg.DrawSmall = nil
	g.r.Handle(Event{Event: "deviceDidDisconnect", Device: "xl"})
	g.r.Frame()
	if small != 0 || large != 0 {
		t.Fatalf("without DrawSmall nothing changes size: %d small and %d large pictures", small, large)
	}
}
