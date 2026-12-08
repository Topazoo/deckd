package ask

import (
	"encoding/json"
	"os"
	"testing"
)

// The JavaScript extractor's answers on the author's real recaps and reply endings (tools/engine-fixtures.mjs). Real text,
// so the fixture lives in testdata/local (gitignored) and the test skips when it is absent.
func TestParityWithTheJavaScriptAsk(t *testing.T) {
	raw, err := os.ReadFile("testdata/local/ask.json")
	if err != nil {
		t.Skip("no local fixture: run node tools/engine-fixtures.mjs")
	}
	var cases []struct {
		Text   string `json:"text"`
		Ending string `json:"ending"`
		Ask    *struct {
			Verb string  `json:"verb"`
			Obj  *string `json:"obj"`
		} `json:"ask"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	bad, endings := 0, 0
	for _, c := range cases {
		in := c.Text
		if c.Ending != "" {
			if e := Ending(c.Text); e != c.Ending {
				endings++
				if endings <= 3 {
					t.Errorf("ending differs:\n go %q\n js %q", clip(e), clip(c.Ending))
				}
			}
			in = c.Ending
		}
		got := Ask(in)
		want := ""
		if c.Ask != nil {
			want = c.Ask.Verb + "|"
			if c.Ask.Obj != nil {
				want += *c.Ask.Obj
			}
		}
		g := ""
		if got != nil {
			g = got.Verb + "|" + got.Obj
		}
		if g != want {
			bad++
			if bad <= 5 {
				t.Errorf("%q: go %q, js %q", clip(in), g, want)
			}
		}
	}
	t.Logf("%d of %d asks agree; %d endings differ", len(cases)-bad, len(cases), endings)
}

func clip(s string) string {
	if r := []rune(s); len(r) > 140 {
		return string(r[:140]) + "..."
	}
	return s
}
