package layout

import (
	"slices"
	"strings"
	"testing"

	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/face"
)

// pageKeys are keys as an extension's page gives them, with the libraries' ids: "<page>/<key>".
func pageKeys(page string, names ...string) []Key {
	out := make([]Key, len(names))
	for i, n := range names {
		out[i] = Key{Face: face.Key{Kind: face.Tile, Name: strings.ToUpper(n)}, Ident: page + "/" + n}
	}
	return out
}

// keyIdents are the keys' idents in order, "" for an empty key.
func keyIdents(k [N]Key) []string {
	out := make([]string, N)
	for i, key := range k {
		out[i] = key.Ident
		if key.Face.Name == "" && key.Tap == nil {
			out[i] = ""
		}
	}
	return out
}

// A page laid out in its extension's code: BACK, the title and the keys named go where the rows say, and its other
// keys fill the "" spots in reading order. The settings' layout for it wins. A layout without BACK still gets one.
func TestAPageByItsLayout(t *testing.T) {
	keys := pageKeys("counter", "add-one", "reset", "extra")
	RegisterPage("lt1:counter", func(Input) (string, string, []Key) { return "COUNTER", "3 CHATS WAIT", keys })
	t.Cleanup(func() { SetExtensionLayouts("lt1", nil, nil) })
	SetExtensionLayouts("lt1", nil, map[string][][]string{"counter": {
		{"back", "title", "add-one", "", ""},
		{"", "", "", "", ""},
		{"", "", "", "", "reset"},
	}})
	x := inp(t, snapOf(), NewMemory())
	x.View = View{Name: "lt1:counter"}
	k := Layout(x)
	if got := keyIdents(k); got[0] != "back" || got[1] != "title:COUNTER" || got[2] != "counter/add-one" || got[3] != "counter/extra" ||
		got[14] != "counter/reset" || got[4] != "" || got[13] != "" {
		t.Fatalf("by the code's layout: %q", got)
	}
	if k[1].Face.State != "3 CHATS WAIT" {
		t.Fatalf("the title's line: %+v", k[1].Face)
	}
	if LayoutSource(x.Cfg, "lt1:counter") != "extension lt1" {
		t.Fatalf("source %q", LayoutSource(x.Cfg, "lt1:counter"))
	}

	x.Cfg = testCfg(t, config.Config{Layouts: map[string][][]string{"lt1:counter": {
		{"reset", "", "", "", ""},
		{"", "", "", "", ""},
		{"", "", "", "add-one", "title"},
	}}})
	k = Layout(x)
	if got := keyIdents(k); got[0] != "counter/reset" || got[1] != "back" || got[2] != "counter/extra" || got[13] != "counter/add-one" ||
		got[14] != "title:COUNTER" {
		t.Fatalf("the settings' layout, without BACK, wins: %q", got)
	}
	if LayoutSource(x.Cfg, "lt1:counter") != "settings" {
		t.Fatalf("source %q", LayoutSource(x.Cfg, "lt1:counter"))
	}
}

// Keys with no place that do not fit its free spots: the last free spot is NEXT, and the rest come on further parts,
// the placed keys on every part. A key named but not on the page this time leaves its spot empty; "blank" stays empty.
func TestALaidOutPageWithMoreKeysThanSpots(t *testing.T) {
	names := []string{"pinned"}
	for i := 0; i < 7; i++ {
		names = append(names, "k"+string(rune('a'+i)))
	}
	keys := pageKeys("long", names...)
	RegisterPage("lt2:long", func(Input) (string, string, []Key) { return "LONG", "", keys })
	t.Cleanup(func() { SetExtensionLayouts("lt2", nil, nil) })
	SetExtensionLayouts("lt2", nil, map[string][][]string{"long": {
		{"back", "title", "pinned", "gone", "blank"},
		{"", "", "", "", "blank"},
		{"blank", "blank", "blank", "blank", "blank"},
	}})
	x := inp(t, snapOf(), NewMemory())
	x.View = View{Name: "lt2:long"}
	first := keyIdents(Layout(x))
	if first[2] != "long/pinned" || first[3] != "" || first[4] != "" || !slices.Equal(first[5:8], []string{"long/ka", "long/kb", "long/kc"}) ||
		first[8] != "page:lt2:long:next" {
		t.Fatalf("part one: %q", first)
	}
	x.View.Page = 1
	second := keyIdents(Layout(x))
	if second[2] != "long/pinned" || !slices.Equal(second[5:8], []string{"long/kd", "long/ke", "long/kf"}) {
		t.Fatalf("part two: %q", second)
	}
	x.View.Page = 2
	if third := keyIdents(Layout(x)); third[5] != "long/kg" || third[8] != "page:lt2:long:next" {
		t.Fatalf("part three, which goes back to the first: %q", third)
	}
}

// Home's grid: the settings' (layouts' "home", else grid), else one an extension's code gives, else the default.
func TestWhereHomeComesFrom(t *testing.T) {
	code := [][]string{{"chats", "chats", "chats", "allchats", "newchat"}, {"aws", "commands", "plans", "prs", "usage"}, {"slack", "browser", "mic", "more", "camera"}}
	t.Cleanup(func() { SetExtensionLayouts("lt3", nil, nil) })
	SetExtensionLayouts("lt3", code, nil)
	x := inp(t, snapOf(), NewMemory())
	if k := Layout(x); k[13].Ident != "more" || LayoutSource(x.Cfg, "home") != "extension lt3" {
		t.Fatalf("home from the code: %s, %q", k[13].Ident, LayoutSource(x.Cfg, "home"))
	}
	settings := [][]string{{"more", "chats", "chats", "allchats", "newchat"}, {"aws", "commands", "plans", "prs", "usage"}, {"slack", "browser", "mic", "camera", "chats"}}
	x.Cfg = testCfg(t, config.Config{Layouts: map[string][][]string{"home": settings}})
	if k := Layout(x); k[0].Ident != "more" || LayoutSource(x.Cfg, "home") != "settings" {
		t.Fatalf("home from the settings: %s, %q", k[0].Ident, LayoutSource(x.Cfg, "home"))
	}
	SetExtensionLayouts("lt3", nil, nil)
	x.Cfg = testCfg(t, config.Config{})
	if LayoutSource(x.Cfg, "home") != "" || Layout(x)[14].Ident != "more" {
		t.Fatalf("the default: %q", LayoutSource(x.Cfg, "home"))
	}
	if screens := LaidOutScreens(testCfg(t, config.Config{Layouts: map[string][][]string{"home": settings, "b:x": nil, "a:y": nil}})); !slices.Equal(screens, []string{"home", "a:y", "b:x"}) {
		t.Fatalf("screens: %q", screens)
	}
}

// What doctor says of a layout: a shape other than the device's, a page without BACK, deckd's own page.
func TestALayoutIsChecked(t *testing.T) {
	good := [][]string{{"back", "title", "", "", ""}, {"", "", "", "", ""}, {"", "", "", "", "reset"}}
	if p := CheckLayout("counter:counter", good); len(p) != 0 {
		t.Fatalf("good: %q", p)
	}
	for _, c := range []struct {
		screen string
		rows   [][]string
		want   string
	}{
		{"counter:counter", [][]string{{"back", "title"}}, "rows of"},
		{"counter:counter", [][]string{{"title", "", "", "", ""}, {"", "", "", "", ""}, {"", "", "", "", ""}}, `no "back"`},
		{"more", good, "deckd's own pages"},
		{"home", [][]string{{"chats", "chats", "chats", "allchats", "nonsense"}, {"aws", "commands", "plans", "prs", "usage"}, {"slack", "browser", "mic", "camera", "more"}}, "no tile"},
	} {
		got := strings.Join(CheckLayout(c.screen, c.rows), "; ")
		if !strings.Contains(got, c.want) {
			t.Errorf("%s %v: %q, want %q", c.screen, c.rows, got, c.want)
		}
	}
}
