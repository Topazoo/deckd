package layout

import (
	"bytes"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/easel"
	"github.com/topazoo/deckd/internal/render"
)

func TestEaselCustomSketchBinding(t *testing.T) {
	data, err := os.ReadFile("../../integrations/deck-easel/examples/orbit-transfer.json")
	if err != nil {
		t.Fatal(err)
	}
	var b easel.Board
	if err := easel.Decode(data, &b); err != nil {
		t.Fatal(err)
	}
	var store easel.Store
	now := time.Now()
	entry, _, err := store.Put("Claude", b, now, "")
	if err != nil {
		t.Fatal(err)
	}
	in := Input{Cfg: &config.Config{Console: true, ConsoleStill: true}, View: View{Name: "consoleeasel", ID: entry.ID}, Now: now}
	draw := func(want string) []byte {
		t.Helper()
		s := store.Snapshot("auto")
		in.Ext = map[string]any{easel.ExtKey: s}
		art, scene, advice := PrepareEasel(entry.Board, s, in.Now)
		if scene != "sketch" || advice != "" {
			t.Fatal("unexpected sketch feedback", scene, advice)
		}
		found := false
		for _, m := range art.Ink {
			if m.Op == "text" && m.Text == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing sketch label %q", want)
		}
		grid := Layout(in)
		if k := grid[7]; k.Tap == nil || k.Tap.Kind != "view" || k.Tap.ID != entry.ID+"/inspect" || k.Hold != nil || k.DoubleTap != nil {
			t.Fatal("missing drill-down or unexpected action on illustration")
		}
		raw, over := render.DrawAt(grid[9].Face, render.DevicePixels)
		if len(over) != 0 {
			t.Fatal(over)
		}
		return raw
	}
	before := draw("45 ms")
	value := "31 ms"
	for _, p := range []easel.Patch{
		{Value: &value},
		{Sample: &easel.Sample{At: now, Values: []float64{29, 31, 12}, Unit: "ms"}},
	} {
		p.Path, p.Revision = []string{"down"}, entry.Revision
		next, err := easel.Apply(entry, p)
		if err != nil {
			t.Fatal(err)
		}
		entry, _, err = store.Put("Claude", next, now, "")
		if err != nil || !reflect.DeepEqual(entry.Ink, b.Ink) {
			t.Fatal("patch changed the canvas", err)
		}
		if p.Value != nil && bytes.Equal(before, draw(value)) {
			t.Fatal("patch left old pixels on key")
		}
	}
	in.Now = now.Add(16 * time.Minute)
	draw("Stale")
}

func TestEaselScenePathsAndRender(t *testing.T) {
	var s easel.Store
	now := time.Now()
	demo := easel.Examples()[5]
	e, _, err := s.Put("Claude", demo, now, "")
	if err != nil {
		t.Fatal(err)
	}
	for path, kind := range map[string]string{"": "skyline", "/metro": "metro", "/trace": "waterfall", "/orbit": "orbit", "/metro/wait": "spotlight", "/trace/wait": "compare"} {
		view := e.ID + path
		b, _ := easel.Resolve(e.Board, view)
		out, style, note := PrepareEasel(b, s.Snapshot("auto"), now)
		if style != kind || note != "" || out.Kind != "sketch" {
			t.Fatalf("%s rendered %s (%s)", kind, style, note)
		}
		out.ID = "check"
		if _, err := easel.Validate(out); err != nil {
			t.Fatal("generated invalid art", path, err)
		}
		in := Input{Cfg: &config.Config{Console: true}, View: View{ID: view, Name: "consoleeasel"}, Now: now, Ext: map[string]any{easel.ExtKey: s.Snapshot("auto")}}
		grid := Layout(in)
		for _, n := range out.Nodes {
			k := grid[5+*n.X+*n.Y*5]
			if k.Tap == nil || k.Tap.Kind != "view" || k.Tap.ID != view+"/"+n.ID || k.Hold != nil || k.DoubleTap != nil {
				t.Fatalf("broken tap %s %s", view, n.ID)
			}
		}
		for _, k := range grid[5:] {
			if k.Face.Icon != "easel-sketch" {
				t.Fatal("missing illustration", kind)
			}
			if _, over := render.DrawAt(k.Face, render.DevicePixels); len(over) != 0 {
				t.Fatal(kind, over)
			}
		}
		if b.Nodes[0].X != nil {
			t.Fatal("render mutated source")
		}
	}
}

func TestEaselSceneFallbackAndTrend(t *testing.T) {
	now := time.Now()
	b, err := easel.Validate(easel.Board{ID: "a", Kind: "spotlight", Title: "Test", Nodes: []easel.Node{{Label: strings.Repeat("W", 17)}, {Label: "Work"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, style, note := PrepareEasel(b, easel.Snapshot{}, now); style != "list" || note == "" {
		t.Fatal("oversize label not acknowledged")
	}
	b, err = easel.Validate(easel.Board{ID: "b", Kind: "trend", Title: "Sample", Nodes: []easel.Node{{Label: "Delay", Sample: &easel.Sample{At: now, Unit: "ms", Values: []float64{8, 24, 3}}}}})
	if err != nil {
		t.Fatal(err)
	}
	live, _, _ := PrepareEasel(b, easel.Snapshot{}, now)
	old, _, _ := PrepareEasel(b, easel.Snapshot{}, now.Add(20*time.Minute))
	if reflect.DeepEqual(live.Ink, old.Ink) || old.Ink[len(old.Ink)-1].Text != "Stale" {
		t.Fatal("historical sample appears fresh")
	}
	if len(live.Ink) > 64 {
		t.Fatal("too many marks")
	}
}

func BenchmarkEaselSceneLayout(b *testing.B) {
	var s easel.Store
	now := time.Now()
	e, _, err := s.Put("Claude", easel.Examples()[5], now, "")
	if err != nil {
		b.Fatal(err)
	}
	panel, _ := easel.Resolve(e.Board, e.ID+"/metro")
	b.ReportAllocs()
	for b.Loop() {
		PrepareEasel(panel, s.Snapshot("auto"), now)
	}
}
