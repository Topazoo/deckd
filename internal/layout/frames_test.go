package layout

import (
	"fmt"
	"testing"

	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/render"
)

func keyWithIdent(keys [N]Key, ident string) (Key, bool) {
	for _, k := range keys {
		if k.Ident == ident {
			return k, true
		}
	}
	return Key{}, false
}

// FRAME RATE is on MORE only when the settings ask for it. Its page names your frameRate and has four keys turning at
// 10, 20, 30 and 60 frames a second, each fitting its key; they do nothing when pressed.
func TestTheFrameRatePage(t *testing.T) {
	x := inp(t, snapOf(), NewMemory())
	x.View = View{Name: "more"}
	if _, ok := keyWithIdent(Layout(x), "more:frames"); ok {
		t.Fatal("FRAME RATE is on MORE without frameTest")
	}
	x.Cfg = testCfg(t, config.Config{FrameTest: true, FrameRate: 30})
	k, ok := keyWithIdent(Layout(x), "more:frames")
	if !ok || k.Tap == nil || k.Tap.Kind != "view" || k.Tap.View != "frames" || k.Face.Mark != face.MarkPage {
		t.Fatalf("FRAME RATE on MORE: %+v (found %v)", k, ok)
	}
	x.View = View{Name: "frames"}
	page := Layout(x)
	if page[1].Face.Name != "FRAME RATE" || page[1].Face.State != "YOURS: 30 A SECOND" {
		t.Fatalf("title %+v", page[1].Face)
	}
	for i, fps := range frameTestRates {
		k := page[2+i]
		if k.Face.Anim != face.AnimSpin || k.Face.Fps != fps || k.Face.Name != fmt.Sprintf("%d A SECOND", fps) || k.Tap != nil || k.Hold != nil {
			t.Fatalf("key %d: %+v", i, k)
		}
		for _, f := range []face.Key{k.Face, page[1].Face} {
			if _, over := render.Draw(f); len(over) > 0 {
				t.Fatalf("%q does not fit: %+v", f.Name, over)
			}
		}
	}
}
