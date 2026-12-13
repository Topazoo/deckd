package layout

import (
	"testing"

	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/face"
)

// A block is the places of a whole rectangle; an L, one place, or a place twice is not one.
func TestABlockIsAWholeRectangle(t *testing.T) {
	if c, r, w, h, ok := spanBlock([]int{2, 3, 4, 7, 8, 9, 12, 13, 14}); !ok || c != 2 || r != 0 || w != 3 || h != 3 {
		t.Errorf("the right three by three: %d %d %d %d %v", c, r, w, h, ok)
	}
	if _, _, w, h, ok := spanBlock([]int{4, 9, 14}); !ok || w != 1 || h != 3 {
		t.Errorf("a column: %d %d %v", w, h, ok)
	}
	for _, bad := range [][]int{{0}, {0, 1, 5}, {0, 0}, {0, 2}, {14, 15}} {
		if _, _, _, _, ok := spanBlock(bad); ok {
			t.Errorf("%v made a block", bad)
		}
	}
}

// A Levels key named over a rectangle of a page's layout stands across it, each place with its part and an ident of
// its own; any other key named twice keeps its first place, as before.
func TestALevelsKeyStandsAcrossItsBlockOnAPage(t *testing.T) {
	eq := Key{Face: face.Key{Kind: face.Levels, Levels: []float64{0.5, 1}}, Ident: "sound/eq"}
	vol := Key{Face: face.Key{Kind: face.Tile, Name: "VOLUME"}, Ident: "sound/vol"}
	rows := [][]string{
		{"back", "title", "eq", "eq", "eq"},
		{"vol", "", "eq", "eq", "eq"},
		{"vol", "", "eq", "eq", "eq"},
	}
	k := laidOutPage(Input{}, "SOUND", "", []Key{eq, vol}, rows)
	idents := map[string]bool{}
	for r := 0; r < Rows; r++ {
		for c := 2; c < Cols; c++ {
			f := k[r*Cols+c].Face
			if f.Kind != face.Levels || f.Wide != 3 || f.Tall != 3 || f.Col != c-2 || f.Row != r {
				t.Errorf("place %d,%d: %+v", c, r, f)
			}
			idents[k[r*Cols+c].Ident] = true
		}
	}
	if len(idents) != 9 || !idents["sound/eq"] || !idents["sound/eq@2.1"] {
		t.Errorf("idents: %v", idents)
	}
	if k[5].Ident != "sound/vol" || k[10].Face.Kind != face.Blank {
		t.Errorf("VOLUME named twice: %q then %+v", k[5].Ident, k[10].Face)
	}
	l := laidOutPage(Input{}, "SOUND", "", []Key{eq}, [][]string{
		{"back", "title", "eq", "eq", ""},
		{"", "", "eq", "", ""},
		{"", "", "", "", ""},
	})
	if l[2].Face.Wide != 0 || l[3].Face.Kind != face.Blank || l[7].Face.Kind != face.Blank {
		t.Errorf("an L: %+v %+v %+v", l[2].Face, l[3].Face, l[7].Face)
	}
}

// On home, a tile whose one key is a Levels key, named over a rectangle of the grid, stands across it.
func TestALevelsTileStandsAcrossItsPlacesOnHome(t *testing.T) {
	RegisterTile("test-eq", TileFunc(func(in Input, n int) []Key {
		return []Key{{Face: face.Key{Kind: face.Levels, Levels: []float64{0.2, 0.9, 0.4, 0.7}}, Ident: "eq"}}
	}))
	cfg := testCfg(t, config.Config{Grid: [][]string{
		{"chats", "chats", "chats", "test-eq", "test-eq"},
		{"aws", "commands", "plans", "test-eq", "test-eq"},
		{"docs", "sites", "artifacts", "prs", "more"},
	}})
	x := inp(t, snapOf(), NewMemory())
	x.Cfg = cfg
	k := Layout(x)
	for _, at := range []int{3, 4, 8, 9} {
		if f := k[at].Face; f.Kind != face.Levels || f.Wide != 2 || f.Tall != 2 || f.Col != at%Cols-3 || f.Row != at/Cols {
			t.Errorf("place %d: %+v", at, f)
		}
	}
}

// A Levels key with no id still gets an ident of its own on every part of its block, so each part keeps its easing and
// its peaks (review of PR 62: the top left part kept "", and showed none).
func TestEveryPartOfABlockHasItsOwnIdent(t *testing.T) {
	parts, ok := spread(Key{Face: face.Key{Kind: face.Levels, Levels: []float64{1}}}, []int{3, 4, 8, 9})
	if !ok {
		t.Fatal("no block")
	}
	seen := map[string]bool{}
	for _, p := range parts {
		if p.Ident == "" || seen[p.Ident] {
			t.Fatalf("idents: %+v", parts)
		}
		seen[p.Ident] = true
	}
}

// A picture key named over a rectangle stands across it too, as a gallery's picture does across its square: each place
// shows its part of one picture.
func TestAPictureKeyStandsAcrossItsBlock(t *testing.T) {
	pic := Key{Face: face.Key{Kind: face.Picture, Image: "~/art/banner.png"}, Ident: "show/banner"}
	rows := [][]string{
		{"back", "title", "", "", ""},
		{"banner", "banner", "banner", "", ""},
		{"banner", "banner", "banner", "", ""},
	}
	k := laidOutPage(Input{}, "SHOW", "", []Key{pic}, rows)
	for i := 5; i < 13; i++ {
		c, r := i%Cols, i/Cols-1
		if c > 2 {
			continue
		}
		f := k[i].Face
		if f.Kind != face.Picture || f.Image != "~/art/banner.png" || f.Wide != 3 || f.Tall != 2 || f.Col != c || f.Row != r {
			t.Fatalf("place %d: %+v", i, f)
		}
	}
}
