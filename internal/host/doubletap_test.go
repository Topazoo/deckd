package host

import (
	"testing"

	"github.com/topazoo/deckd/internal/wire"
)

// An extension key's double tap is vetted as its tap is: one of the extension's own actions, named as deckd registered
// it, or deckd's open, copy and page; any other is dropped.
func TestADoubleTapIsVettedAsATap(t *testing.T) {
	x := &ext{name: "sky", log: func(string, ...any) {}, warned: map[string]bool{},
		man: Manifest{Actions: []ActionSpec{{Kind: "press", Effect: wire.Go}, {Kind: "doubletap", Effect: wire.Go}}}}
	x.mu.Lock()
	got := x.vetLocked([]wire.Key{
		{Face: wire.Face{Words: "COUNT"}, DoubleTap: &wire.Action{Kind: "doubletap", ID: "count"}, ID: "count"},
		{Face: wire.Face{Words: "SKY"}, DoubleTap: &wire.Action{Kind: "gate", ID: "x"}, ID: "sky"},
		{Face: wire.Face{Words: "DOCS"}, DoubleTap: wire.Open("https://example.com", "DOCS"), ID: "docs"},
	})
	x.mu.Unlock()
	if a := got[0].DoubleTap; a == nil || a.Kind != "sky:doubletap" {
		t.Errorf("its own double tap: %+v", a)
	}
	if a := got[1].DoubleTap; a != nil {
		t.Errorf("another's action on a double tap reached the deck: %+v", a)
	}
	if a := got[2].DoubleTap; a == nil || a.Kind != "open" {
		t.Errorf("deckd's open on a double tap: %+v", a)
	}
}
