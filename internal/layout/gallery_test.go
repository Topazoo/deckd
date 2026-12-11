package layout

import (
	"strings"
	"testing"

	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/render"
)

// The gallery: a key on MORE once the settings have pictures, and a page with PREVIOUS and NEXT (each end wraps), the
// picture's name and place, and the picture across the 3 x 3 square of keys on the right, playing.
func TestTheGalleryPage(t *testing.T) {
	x := inp(t, snapOf(), NewMemory())
	x.View = View{Name: "more"}
	if _, ok := keyWithIdent(Layout(x), "more:gallery"); ok {
		t.Fatal("a gallery key on MORE with no gallery")
	}
	items := []config.GalleryItem{{Name: "aurora-borealis", Image: "https://pictures.example.com/a.gif"},
		{Name: "Comet", Image: "/tmp/comet.gif"}, {Name: "Nebula", Image: "/tmp/nebula.gif"}}
	x.Cfg = testCfg(t, config.Config{Gallery: config.Gallery{Name: "fun", Items: items}})
	k, ok := keyWithIdent(Layout(x), "more:gallery")
	if !ok || k.Face.Name != "FUN" || k.Face.State != "3 PICTURES" || k.Tap == nil || k.Tap.View != "gallery" || k.Face.Mark != face.MarkPage {
		t.Fatalf("MORE's gallery key: %+v (found %v)", k, ok)
	}
	x.View = View{Name: "gallery"}
	for _, c := range []struct {
		page                 int
		caption, place       string
		previous, next, show int
	}{
		{0, "AURORA BOREALIS", "1 OF 3", 2, 1, 0},
		{2, "NEBULA", "3 OF 3", 1, 0, 2},
		{-1, "NEBULA", "3 OF 3", 1, 0, 2},
	} {
		x.View.Page = c.page
		p := Layout(x)
		if p[1].Face.Name != "FUN" || p[1].Face.State != "3 PICTURES" {
			t.Fatalf("page %d: title %+v", c.page, p[1].Face)
		}
		if p[5].Tap == nil || p[5].Tap.Kind != "page" || p[5].Tap.Page != c.previous || p[6].Tap == nil || p[6].Tap.Page != c.next {
			t.Fatalf("page %d: PREVIOUS %+v NEXT %+v", c.page, p[5].Tap, p[6].Tap)
		}
		if p[10].Face.Name != c.caption || p[10].Face.State != c.place {
			t.Fatalf("page %d: caption %+v", c.page, p[10].Face)
		}
		for r := range 3 {
			for col := range 3 {
				f := p[r*Cols+2+col].Face
				if f.Kind != face.Picture || f.Image != items[c.show].Image || f.Span != 3 || f.Col != col || f.Row != r || f.Anim != face.AnimPlay {
					t.Fatalf("page %d key %d,%d: %+v", c.page, col, r, f)
				}
			}
		}
		for i, k := range p {
			if k.Face.Kind == face.Picture {
				continue
			}
			if _, over := render.Draw(k.Face); len(over) > 0 {
				t.Fatalf("page %d key %d does not draw: %+v", c.page, i, over)
			}
		}
	}
}

// A picture's name on its key: capitals, dashes and underscores as spaces, as many whole words as fit.
func TestCaptionsFitTheirKey(t *testing.T) {
	if got := captionOf("north-star_cluster"); got != "NORTH STAR CLUSTER" {
		t.Fatalf("caption %q", got)
	}
	long := "the quick brown fox jumps over the lazy dog again and again and again"
	got := captionOf(long)
	if got == "" || !render.FlatFits(got) || !strings.HasPrefix(strings.ToUpper(long), got) || got == strings.ToUpper(long) {
		t.Fatalf("a long name became %q", got)
	}
}
