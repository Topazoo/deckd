package deck

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/layout"
)

// A key as JSON, as an extension in another language sends it: names for the kind and effect, the hold in
// milliseconds, and the same key back.
func TestAKeyAsJSON(t *testing.T) {
	k := Key{Face: Face{Kind: Count, Icon: "cloud", Words: "3", State: "UNREAD", Lane: Turn, Mark: MarkPage, Spin: true},
		Tap: GoTo("sky", "north"), Hold: Run("clear", "7", "all", "clear it"), HoldFor: 1500 * time.Millisecond,
		NoHold: &Refusal{Word: "CAN'T", Why: "OFFLINE"}, ID: "sky"}
	b, err := json.Marshal(k)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"kind":"count"`, `"holdMs":1500`, `"tap":{"kind":"page","page":"sky","id":"north","label":"sky"}`,
		`"lane":"turn"`, `"mark":"page"`, `"spin":true`, `"noHold":{"word":"CAN'T","why":"OFFLINE"}`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("%s has no %s", b, want)
		}
	}
	if strings.Contains(string(b), "HoldFor") || strings.Contains(string(b), "Now") {
		t.Errorf("a Go-only field reached the JSON: %s", b)
	}
	var back Key
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back.Face, k.Face) || *back.Tap != *k.Tap || *back.Hold != *k.Hold || back.HoldFor != k.HoldFor || *back.NoHold != *k.NoHold || back.ID != k.ID {
		t.Fatalf("came back as %+v", back)
	}
	var tile Key
	if err := json.Unmarshal([]byte(`{"face":{"words":"SKY"}}`), &tile); err != nil || tile.Face.Kind != Tile || tile.HoldFor != 0 {
		t.Fatalf("a key with no kind is a tile: %+v %v", tile, err)
	}
	for _, bad := range []string{`{"face":{"kind":"meter"}}`, `{"holdMs":-1}`, `{"holdMs":5001}`} {
		if err := json.Unmarshal([]byte(bad), &tile); err == nil {
			t.Errorf("took %s", bad)
		}
	}
	for e, want := range map[Effect]string{Go: `"go"`, Do: `"do"`} {
		if b, err := json.Marshal(e); err != nil || string(b) != want {
			t.Errorf("effect %d: %s %v", e, b, err)
		}
	}
	var e Effect
	if json.Unmarshal([]byte(`"maybe"`), &e) == nil {
		t.Error("took an effect named maybe")
	}
	if _, err := json.Marshal(Effect(9)); err == nil {
		t.Error("wrote effect 9")
	}
	s, _ := json.Marshal(State{Now: time.Now(), Page: "home", Data: map[string]any{"x": 1}})
	if string(s) != `{"page":"home"}` {
		t.Errorf("state as JSON: %s", s)
	}
}

// The deck's own kinds reach the core under its names and come back as the public ones; a hold is five seconds at
// most; a lane or mark the deck does not have draws as none, and Problems says so.
func TestKindsLanesAndHoldsAtTheEdges(t *testing.T) {
	for public, internal := range map[string]string{"open": "url", "copy": "copy", "page": "view", "mine": "mine"} {
		a := toAction(&Action{Kind: public})
		if a.Kind != internal || fromAction(*a).Kind != public {
			t.Errorf("%s: %s, back %s", public, a.Kind, fromAction(*a).Kind)
		}
	}
	if got := toKey(Key{Hold: Run("x", "", "", ""), HoldFor: time.Minute}).HoldMs; got != 5000 {
		t.Fatalf("a minute's hold: %d ms", got)
	}
	f := toFace(Face{Lane: "purple", Mark: "star"})
	if f.Lane != face.Quiet || f.Mark != "" {
		t.Fatalf("an unknown lane and mark: %+v", f)
	}
	p := Problems(Key{Face: Face{Kind: Kind(9), Icon: "cloud", Words: "SKY", Lane: "purple", Mark: "star"},
		Tap: Open("http://example.com", ""), Hold: Open("https://example.com", "")})
	if len(p) != 4 || !strings.HasPrefix(p[0], "kind: 9") || !strings.HasPrefix(p[1], "lane:") || !strings.HasPrefix(p[2], "mark:") ||
		!strings.HasPrefix(p[3], `tap: "http://example.com"`) {
		t.Fatalf("problems %q", p)
	}
	for _, own := range []string{"open", "copy", "page"} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("registered an action named %s", own)
				}
			}()
			RegisterAction(own, Go, func(context.Context, Env, Action) Outcome { return Outcome{} })
		}()
	}
}

// A family of tiles answers every name in the grid that starts with its prefix, with the part after the colon.
func TestAFamilyOfTiles(t *testing.T) {
	RegisterTiles("test-city", func(name string, s State, n int) []Key {
		return []Key{{Face: Face{Words: strings.ToUpper(name), State: s.Page}, ID: name}}
	})
	cfg, err := config.Parse([]byte(`{"grid": [["test-city:london","test-city:paris","blank","blank","more"], ["blank","blank","blank","blank","blank"], ["blank","blank","blank","blank","blank"]]}`))
	if err != nil {
		t.Fatal(err)
	}
	if bad := layout.CheckGrid(cfg.Grid); len(bad) > 0 {
		t.Fatalf("the grid: %q", bad)
	}
	home := layout.Layout(layout.Input{Now: time.Now(), Cfg: cfg, Mem: layout.NewMemory()})
	if home[0].Face.Name != "LONDON" || home[1].Face.Name != "PARIS" || home[0].Face.State != "home" {
		t.Fatalf("home %+v %+v", home[0].Face, home[1].Face)
	}
	if !slices.Contains(layout.Tiles(), "test-city:<name>") {
		t.Fatalf("tiles %q", layout.Tiles())
	}
	for _, bad := range []string{"", "a:b", "script", "link", "test-city"} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("registered a family %q", bad)
				}
			}()
			RegisterTiles(bad, func(string, State, int) []Key { return nil })
		}()
	}
}
