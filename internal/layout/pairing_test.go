package layout

import (
	"testing"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/render"
)

// A browser waiting to pair takes home's bottom right, and leads MORE: its code large in amber, which a hold accepts
// naming that code, and a tap only says to hold. It goes when the browser stops waiting.
func TestThePairingKey(t *testing.T) {
	x := inp(t, snapOf(), NewMemory())
	if k := Layout(x)[N-1]; k.Ident == "pair:123 456" {
		t.Fatal("a pairing key with nobody waiting")
	}
	x.Apps.Pairing = apps.Pairing{Code: "123 456", Browser: "Google Chrome"}
	k := Layout(x)[N-1]
	if k.Ident != "pair:123 456" || k.Face.Kind != face.Tile || k.Face.Name != "123 456" || k.Face.State != "HOLD TO PAIR" || k.Face.Lane != face.Decide ||
		k.Hold == nil || k.Hold.Kind != "pairBrowser" || k.Hold.Text != "123 456" || k.HoldMs != int(DoHold.Milliseconds()) ||
		k.Tap == nil || k.Tap.Kind != "say" {
		t.Fatalf("the pairing key: %+v / tap %+v / hold %+v", k.Face, k.Tap, k.Hold)
	}
	if _, over := render.Draw(k.Face); len(over) > 0 {
		t.Errorf("the key draws with words left out: %v", over)
	}
	x.View = View{Name: "more"}
	if m := Layout(x); m[2].Ident != "pair:123 456" {
		t.Fatalf("MORE's first key: %s", m[2].Ident)
	}
	x.View, x.Apps.Pairing = View{}, apps.Pairing{}
	if k := Layout(x)[N-1]; k.Ident == "pair:123 456" {
		t.Fatal("the key stayed after the browser stopped waiting")
	}
}
