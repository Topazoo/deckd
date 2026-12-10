package render

import (
	"encoding/json"
	"errors"
	"io/fs"
	"math"
	"os"
	"reflect"
	"strconv"
	"testing"
)

func loadJSON(t testing.TB, path string, v any) {
	t.Helper()
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		// Parity fixtures from the earlier renderer hold real titles, so they stay on the machine that made them.
		t.Skipf("%s not present: parity fixtures are local only", path)
	}
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
}

func needFonts(t testing.TB) {
	t.Helper()
	if err := FontError(); err != nil {
		t.Skipf("fonts not available: %v", err)
	}
}

// TestWidthsMatchJS checks Advance against advance() in ui/font.mjs (opentype.js) for every string, size and weight
// of the fixture: within 0.5 px.
func TestWidthsMatchJS(t *testing.T) {
	needFonts(t)
	var fx struct {
		Sizes   []float64 `json:"sizes"`
		Weights []int     `json:"weights"`
		Strings []struct {
			S string               `json:"s"`
			W map[string][]float64 `json:"w"`
		} `json:"strings"`
	}
	loadJSON(t, "testdata/local/widths.json", &fx)
	if len(fx.Strings) < 500 {
		t.Fatalf("fixture has %d strings, want at least 500", len(fx.Strings))
	}
	worst, worstAt, n, bad := 0.0, "", 0, 0
	for _, row := range fx.Strings {
		for _, wt := range fx.Weights {
			ws := row.W[strconv.Itoa(wt)]
			for i, size := range fx.Sizes {
				got := Advance(row.S, size, wt)
				d := math.Abs(got - ws[i])
				n++
				if d > worst {
					worst, worstAt = d, strconv.Quote(row.S)+" at "+strconv.FormatFloat(size, 'f', -1, 64)+"/"+strconv.Itoa(wt)
				}
				if d > 0.5 {
					bad++
					if bad <= 20 {
						t.Errorf("Advance(%q, %v, %d) = %.4f, JS %.4f", row.S, size, wt, got, ws[i])
					}
				}
			}
		}
	}
	t.Logf("%d widths over %d strings; largest difference %.2g px (%s); %d over 0.5 px", n, len(fx.Strings), worst, worstAt, bad)
}

type jsPack struct {
	Lines []string `json:"lines"`
	Size  float64  `json:"size"`
	Used  int      `json:"used"`
	Of    int      `json:"of"`
}

// TestPackMatchesJS checks Pack against pack() in ui/label.mjs: the same lines, size and word count, or the same
// failure.
func TestPackMatchesJS(t *testing.T) {
	needFonts(t)
	var fx struct {
		Cases []struct {
			Words    []string  `json:"words"`
			Sizes    []float64 `json:"sizes"`
			Weight   int       `json:"weight"`
			MaxWidth float64   `json:"maxWidth"`
			Result   *jsPack   `json:"result"`
		} `json:"cases"`
	}
	loadJSON(t, "testdata/local/pack.json", &fx)
	if len(fx.Cases) < 300 {
		t.Fatalf("fixture has %d word lists, want at least 300", len(fx.Cases))
	}
	bad := 0
	for _, c := range fx.Cases {
		lines, size, used, ok := Pack(c.Words, c.Sizes, c.Weight, c.MaxWidth)
		var got *jsPack
		if ok {
			if lines == nil {
				lines = []string{}
			}
			got = &jsPack{Lines: lines, Size: size, Used: used, Of: len(c.Words)}
		}
		if !reflect.DeepEqual(got, c.Result) {
			bad++
			if bad <= 20 {
				t.Errorf("Pack(%q, %v, %d, %v) = %+v, JS %+v", c.Words, c.Sizes, c.Weight, c.MaxWidth, got, c.Result)
			}
		}
	}
	t.Logf("%d word lists, %d differ", len(fx.Cases), bad)
}

func TestSplitLikeJS(t *testing.T) {
	cases := map[string][]string{
		"":            {""},
		"a b":         {"a", "b"},
		" a":          {"", "a"},
		"a-":          {"a", ""},
		"a - b":       {"a", "b"},
		"a\u00a0b":    {"a", "b"},
		"a\u3000\tb ": {"a", "b", ""},
	}
	for in, want := range cases {
		if got := splitSpaceDash(in); !reflect.DeepEqual(got, want) {
			t.Errorf("splitSpaceDash(%q) = %q, want %q", in, got, want)
		}
	}
	if got := splitSpace("  one\u2028two  "); !reflect.DeepEqual(got, []string{"one", "two"}) {
		t.Errorf("splitSpace = %q", got)
	}
}

// Drawable takes out what no font draws (an emoji and the marks that join or vary it) and closes up the spaces, and
// leaves the words the deck draws as they are.
func TestDrawableTakesOutWhatNoFontDraws(t *testing.T) {
	for in, want := range map[string]string{
		"\U0001F4AC Team notes":    "Team notes",
		"Ship it \u2764\ufe0f now": "Ship it now",
		"a\u200db":                 "ab",
		"  Release   notes ":       "Release notes",
		"Caf\u00e9 #12 (draft)":    "Caf\u00e9 #12 (draft)",
		"\U0001F4AC":               "",
	} {
		if got := Drawable(in); got != want {
			t.Errorf("Drawable(%q) = %q, want %q", in, got, want)
		}
	}
}
