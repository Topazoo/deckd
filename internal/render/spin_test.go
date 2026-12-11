package render

import (
	"bytes"
	"testing"

	"github.com/topazoo/deckd/internal/face"
)

// A spinning key's icon turns with its phase, and is where it began after a whole turn; a key that does not move
// draws as it always did.
func TestASpinningIconTurns(t *testing.T) {
	if err := FontError(); err != nil {
		t.Skip(err)
	}
	busy := face.Key{Kind: face.Tile, Flash: "MERGING", FlashBusy: true, Subject: "LEDGER #640", Anim: face.AnimSpin}
	at := func(phase float64) []byte {
		k := busy
		k.Phase = phase
		png, over := Draw(k)
		if len(over) > 0 {
			t.Fatalf("phase %v: %+v", phase, over)
		}
		return png
	}
	if bytes.Equal(at(0), at(0.25)) {
		t.Fatal("a quarter turn drew the same picture")
	}
	if !bytes.Equal(at(0), at(1)) {
		t.Fatal("a whole turn did not come back to the start")
	}
	tile := face.Key{Kind: face.Tile, Icon: "circle-notch", Name: "30 A SECOND", Lane: face.Quiet}
	still, _ := Draw(tile)
	tile.Anim, tile.Phase = face.AnimSpin, 0
	first, _ := Draw(tile)
	if !bytes.Equal(still, first) {
		t.Fatal("a spinning key's first frame differs from the same key standing still")
	}
	tile.Phase = 0.5
	if half, _ := Draw(tile); bytes.Equal(still, half) {
		t.Fatal("a tile's icon did not turn")
	}
}
