package label

import (
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"reflect"
	"testing"

	"github.com/topazoo/deckd/internal/render"
)

type fixture struct {
	Items []struct {
		In     Item   `json:"in"`
		Out    *Label `json:"out"`
		Throws string `json:"throws"`
		Fixed  *Label `json:"fixed"`
	} `json:"items"`
	Decks []struct {
		In     []Item `json:"in"`
		Out    []deck `json:"out"`
		Throws string `json:"throws"`
		Fixed  []deck `json:"fixed"`
	} `json:"decks"`
}

type deck struct {
	L   Label    `json:"l"`
	All []string `json:"all"`
}

func norm(l Label) Label {
	if l.Lines == nil {
		l.Lines = []string{}
	}
	return l
}

func normAll(ws []string) []string {
	if ws == nil {
		return []string{}
	}
	return ws
}

// check compares Of and Distinct with label.mjs. Where label.mjs throws (the "constructor" word), the Go result must
// match label.mjs with that bug taken out.
func check(t *testing.T, path string) (items, decks, throws int) {
	t.Helper()
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		t.Skipf("%s not present (run node tools/render-fixtures.mjs labels)", path)
	}
	if err != nil {
		t.Fatal(err)
	}
	var fx fixture
	if err := json.Unmarshal(b, &fx); err != nil {
		t.Fatal(err)
	}
	bad := 0
	report := func(format string, args ...any) {
		bad++
		if bad <= 20 {
			t.Errorf(format, args...)
		}
	}
	for i, c := range fx.Items {
		want := c.Out
		if c.Throws != "" {
			throws++
			want = c.Fixed
		}
		if want == nil {
			t.Fatalf("item %d has no expected label", i)
		}
		if got := norm(Of(c.In)); !reflect.DeepEqual(got, norm(*want)) {
			report("item %d: Of = %+v, JS %+v", i, got, *want)
		}
	}
	for i, c := range fx.Decks {
		want := c.Out
		if c.Throws != "" {
			throws++
			want = c.Fixed
		}
		got := Distinct(c.In)
		if len(got) != len(want) {
			report("deck %d: %d labels, JS %d", i, len(got), len(want))
			continue
		}
		for j := range got {
			if !reflect.DeepEqual(norm(got[j].L), norm(want[j].L)) || !reflect.DeepEqual(normAll(got[j].All), normAll(want[j].All)) {
				report("deck %d item %d: %+v %q, JS %+v %q", i, j, got[j].L, got[j].All, want[j].L, want[j].All)
			}
		}
	}
	return len(fx.Items), len(fx.Decks), throws
}

func needFonts(t *testing.T) {
	if err := render.FontError(); err != nil {
		t.Skipf("fonts not available: %v", err)
	}
}

func TestLabelsMatchJS(t *testing.T) {
	needFonts(t)
	items, decks, throws := check(t, "../testdata/local/labels-parity.json")
	t.Logf("committed corpus: %d items, %d decks (%d where label.mjs throws)", items, decks, throws)
}

// TestLabelsMatchJSLocal runs the same check over real session titles. That fixture lives only on the author's Mac
// (testdata/local is gitignored, because real titles contain customer names); nothing from it is logged.
func TestLabelsMatchJSLocal(t *testing.T) {
	needFonts(t)
	withLocalGeneric(t)
	items, decks, throws := check(t, "../testdata/local/labels.json")
	t.Logf("local corpus: %d items, %d decks (%d where label.mjs throws)", items, decks, throws)
}

// withLocalGeneric adds the owner's own generic words (his company's name, which the JavaScript engine dropped and
// the Go code takes from the settings' labelDrop) from testdata/local/generic.json, for this test only.
func withLocalGeneric(t *testing.T) {
	b, err := os.ReadFile("../testdata/local/generic.json")
	if err != nil {
		return
	}
	var ws []string
	if err := json.Unmarshal(b, &ws); err != nil {
		t.Fatalf("generic.json: %v", err)
	}
	saved := maps.Clone(GENERIC)
	AddGeneric(ws...)
	t.Cleanup(func() { GENERIC = saved })
}

func TestLowerLikeJS(t *testing.T) {
	cases := map[string]string{
		"ABC":       "abc",
		"İN":        "i\u0307n", // not the stop word "in"
		"ΟΔΟΣ":      "οδος",
		"ΟΔΟΣ ΟΔΟΣ": "οδος οδος",
		"Σ":         "σ",
		"ΑΣ.":       "ας.",
		"K":         "k",
	}
	for in, want := range cases {
		if got := Lower(in); got != want {
			t.Errorf("Lower(%q) = %q, want %q", in, got, want)
		}
	}
	// "İN" must not be dropped as the stop word "in".
	if got := Words("İN Globex", ""); len(got) != 2 {
		t.Errorf("Words kept %q", got)
	}
}

func TestSlice16(t *testing.T) {
	if got := slice16("abcdefghij", 9); got != "abcdefghi" {
		t.Errorf("got %q", got)
	}
	if got := slice16("abcdefgh\U0001F600x", 9); got != "abcdefgh�" {
		t.Errorf("got %q", got)
	}
	if got := slice16("ab", 9); got != "ab" {
		t.Errorf("got %q", got)
	}
}

func TestNoPanics(t *testing.T) {
	needFonts(t)
	for _, s := range []string{"", " ", "constructor", "__proto__", "toString", "hasOwnProperty", "-", "#", "http://", "20", "\x00", "�", "a\u0301"} {
		_ = Of(Item{Name: s})
		_ = Of(Item{Name: "repos-ab", Title: s, Hint: s})
		_ = Distinct([]Item{{Name: s, ShortID: s}, {Name: s, Hint: s}})
	}
}
