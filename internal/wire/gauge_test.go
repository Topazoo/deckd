package wire

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/topazoo/deckd/internal/face"
)

// progress is a number, kept as sent (it draws as the nearer end of 0 to 1), or "loading"; anything else is refused.
func TestProgressIsANumberOrLoading(t *testing.T) {
	for in, want := range map[string]Progress{`0.42`: {Share: 0.42}, `1.7`: {Share: 1.7}, `-2`: {Share: -2}, `"loading"`: {Loading: true}} {
		var p Progress
		if err := json.Unmarshal([]byte(in), &p); err != nil || p != want {
			t.Errorf("%s: %+v, %v", in, p, err)
		}
		b, _ := json.Marshal(want)
		var back Progress
		if err := json.Unmarshal(b, &back); err != nil || back != want {
			t.Errorf("%s: wrote %s, read back %+v", in, b, back)
		}
	}
	for _, bad := range []string{`"half"`, `true`, `[1]`} {
		var p Progress
		if json.Unmarshal([]byte(bad), &p) == nil {
			t.Errorf("took %s", bad)
		}
	}
}

// Each kind of gauge gets what it draws, and what it does not draw is left off its face.
func TestAGaugeFaceIsWhatItsKindDraws(t *testing.T) {
	var keys []Key
	if err := json.Unmarshal([]byte(`[
		{"face":{"kind":"meter","words":"BUILD","progress":0.426,"reading":"1.2 GB","warnAt":0.8,"alertAt":1.5,"colors":["#b48cff","blue"]}},
		{"face":{"kind":"dial","progress":"loading","bars":[{"label":"X","progress":1}]}},
		{"face":{"icon":"cloud","words":"UPLOAD","progress":0.5,"reading":"NOT ON A TILE"}},
		{"face":{"kind":"meter","bars":[{"label":"A","progress":0.7,"lane":"ok"},{"label":"B","progress":2,"lane":"nope"},{"label":"C","progress":0}]}},
		{"face":{"kind":"levels","levels":[0.5,1.5,-1],"segments":true,"peaks":true,"progress":0.3}},
		{"face":{"kind":"label","words":"NO GAUGE","levels":[1],"progress":0.5}}
	]`), &keys); err != nil {
		t.Fatal(err)
	}
	f := make([]face.Key, len(keys))
	for i, k := range keys {
		f[i] = toFace(k.Face)
	}
	if m := f[0]; m.Kind != face.Meter || m.Pct == nil || *m.Pct != 43 || m.Reading != "1.2 GB" || m.WarnAt != 0.8 || m.AlertAt != 1 ||
		len(m.Colors) != 1 || m.Colors[0] != "#b48cff" {
		t.Errorf("meter: %+v", m)
	}
	if d := f[1]; d.Kind != face.Dial || !d.Loading || d.Pct != nil || len(d.Bars) > 0 {
		t.Errorf("dial: %+v", d)
	}
	if r := f[2]; r.Kind != face.Tile || r.Progress == nil || *r.Progress != 0.5 || r.Reading != "" {
		t.Errorf("a tile's ring: %+v", r)
	}
	if b := f[3].Bars; len(b) != maxBars || b[0].Pct != 70 || b[0].Lane != face.OK || b[1].Pct != 100 || b[1].Lane != face.None {
		t.Errorf("rows: %+v", b)
	}
	if l := f[4]; l.Kind != face.Levels || len(l.Levels) != 3 || l.Levels[1] != 1 || l.Levels[2] != 0 || !l.Segments || !l.HoldPeaks ||
		l.Pct != nil || l.Loading {
		t.Errorf("levels: %+v", l)
	}
	if n := f[5]; n.Pct != nil || n.Progress != nil || len(n.Levels) > 0 {
		t.Errorf("a label: %+v", n)
	}
	var k Kind
	for _, name := range []string{"meter", "dial", "levels"} {
		if err := k.UnmarshalText([]byte(name)); err != nil || kindNames[k] != name {
			t.Errorf("kind %s: %v", name, err)
		}
	}
}

// Problems names what a key's gauge gets wrong, so an extension's tests catch it before the deck leaves it out.
func TestGaugeProblemsAreNamed(t *testing.T) {
	cases := map[string]Face{
		"progress: a label key":                    {Kind: Label, Progress: &Progress{Share: 0.5}},
		"reading: a tile key":                      {Kind: Tile, Reading: "1 GB"},
		"bars: a dial key":                         {Kind: Dial, Bars: []Bar{{Label: "A"}}},
		"bars: 3, the most":                        {Kind: Meter, Bars: []Bar{{Label: "A"}, {Label: "B"}, {Label: "C"}}},
		"row 1's lane":                             {Kind: Meter, Bars: []Bar{{Label: "A", Lane: "purple"}}},
		"levels: a meter key":                      {Kind: Meter, Levels: []float64{1}},
		"levels: 65, the most":                     {Kind: Levels, Levels: make([]float64, 65)},
		"levels: bar 2 is 1.5":                     {Kind: Levels, Levels: []float64{0, 1.5}},
		"warnAt: 2 is not":                         {Kind: Meter, WarnAt: 2},
		"colors: 9, the most":                      {Kind: Meter, Colors: []string{"#000000", "#000000", "#000000", "#000000", "#000000", "#000000", "#000000", "#000000", "#000000"}},
		`colors: "teal" is not`:                    {Kind: Meter, Colors: []string{"teal"}},
		"progress: 42 is not 0 to 1 (42% is 0.42)": {Kind: Meter, Progress: &Progress{Share: 42}},
		"row 1's progress: 80 is not 0 to 1":       {Kind: Meter, Bars: []Bar{{Label: "A", Progress: 80}}},
		"progress: -1 is below 0":                  {Kind: Dial, Progress: &Progress{Share: -1}},
	}
	for want, f := range cases {
		ps := gaugeProblems(f)
		found := false
		for _, p := range ps {
			found = found || strings.Contains(p, want)
		}
		if !found {
			t.Errorf("%q: got %q", want, ps)
		}
	}
	good := Face{Kind: Meter, Words: "BUILD", Progress: &Progress{Share: 0.4}, Reading: "4/10", WarnAt: 0.8, AlertAt: 0.95,
		Colors: []string{"#22b83a", "#e8321e"}, Bars: nil}
	if ps := gaugeProblems(good); len(ps) > 0 {
		t.Errorf("a meter with nothing wrong: %q", ps)
	}
}

// Not a number draws as 0 and is named; "loading" on a key with no gauge does nothing; and parts a key draws in place
// of another are named (review of PR 62).
func TestGaugeEdgesFromTheReview(t *testing.T) {
	nan := math.NaN()
	if f := toFace(Face{Kind: Meter, Progress: &Progress{Share: nan}}); f.Pct == nil || *f.Pct != 0 {
		t.Errorf("a NaN progress: %v", f.Pct)
	}
	if f := toFace(Face{Kind: Label, Progress: &Progress{Loading: true}}); f.Loading {
		t.Error("a label took loading")
	}
	cases := map[string]Face{
		"progress: not a number":               {Kind: Meter, Progress: &Progress{Share: nan}},
		"state: a dial shows its words":        {Kind: Dial, Words: "DISK", State: "SSD"},
		"progress: a meter with rows":          {Kind: Meter, Progress: &Progress{Share: 0.5}, Bars: []Bar{{Label: "A"}}},
		"reading: a meter with rows":           {Kind: Meter, Reading: "1 GB", Bars: []Bar{{Label: "A"}}},
		"colors: a label key with no progress": {Kind: Label, Colors: []string{"#ffffff"}},
		"colors: a tile key with no progress":  {Kind: Tile, WarnAt: 0.8},
	}
	for want, f := range cases {
		found := false
		for _, p := range gaugeProblems(f) {
			found = found || strings.Contains(p, want)
		}
		if !found {
			t.Errorf("%q: got %q", want, gaugeProblems(f))
		}
	}
}
