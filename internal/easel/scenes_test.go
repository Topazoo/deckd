package easel

import (
	"encoding/json"
	"testing"
	"time"
)

func TestSceneInferenceAndLimits(t *testing.T) {
	chart := []Node{{Label: "Cold", Value: "60 ms"}, {Label: "Warm", Value: "20 ms"}}
	path := []Node{{Label: "Client"}, {Label: "API"}, {Label: "Origin"}, {Label: "Cache"}}
	sample := []Node{{Label: "Delay", Sample: &Sample{At: time.Now(), Values: []float64{1, 4, 3}}}}
	for _, c := range []struct {
		want, kind string
		nodes      []Node
		edges      []Edge
	}{
		{"compare", "", chart, nil}, {"waterfall", "waterfall", chart, nil}, {"compare", "list", chart, nil},
		{"trend", "auto", sample, nil}, {"spotlight", "auto", path[:3], nil}, {"skyline", "auto", nightExample().Nodes, nil},
		{"metro", "system", path, nil}, {"metro", "flow", path, []Edge{{"1", "2", ""}, {"2", "3", ""}, {"2", "4", ""}}},
		{"orbit", "", path, []Edge{{"1", "2", ""}, {"1", "3", ""}, {"1", "4", ""}}},
		{"", "flow", path, []Edge{{"1", "2", ""}, {"2", "3", "Yes"}, {"2", "4", "No"}}},
		{"", "system", path, []Edge{{"1", "2", ""}, {"2", "3", ""}, {"3", "4", ""}, {"4", "1", ""}}},
	} {
		b, err := Validate(Board{Kind: c.kind, Nodes: c.nodes, Title: "Scene", ID: "draw", Purpose: "What changed here?", Edges: c.edges})
		if err != nil || Scene(b) != c.want || ManualReason(b) != "" {
			t.Errorf("%q %s to %s: %v %q", c.kind, Scene(b), c.want, err, ManualReason(b))
		}
		again, err := Validate(b)
		if err != nil || Scene(again) != c.want {
			t.Errorf("unstable revalidation %v %+v", err, c)
		}
	}
	for _, b := range []Board{
		{Kind: "compare", Nodes: []Node{{Label: "A", Value: "1 ms"}, {Label: "B", Value: "1 s"}}},
		{Kind: "waterfall", Nodes: []Node{{Label: "A", Value: "0"}, {Label: "B", Value: "0"}}},
		{Kind: "waterfall", Nodes: []Node{{Label: "A", Value: "-2"}, {Label: "B", Value: "4"}}},
		{Kind: "trend", Nodes: chart}, {Kind: "metro", Nodes: path, Edges: []Edge{{"1", "2", ""}}},
		{Kind: "orbit", Nodes: path, Edges: []Edge{{"1", "2", ""}, {"2", "3", ""}, {"3", "4", ""}}},
		{Kind: "skyline", Nodes: chart}, {Kind: "spotlight", Nodes: path},
	} {
		b.Title, b.ID = "Invalid", "bad"
		if _, err := Validate(b); err == nil {
			t.Errorf("invalid %s accepted", b.Kind)
		}
	}
}

func TestScenePatchAndSymbols(t *testing.T) {
	var store Store
	e, _, err := store.Put("Claude", nightExample(), time.Now(), "")
	if err != nil {
		t.Fatal(err)
	}
	patch := func(v string) (Board, error) {
		return Apply(e, Patch{Revision: 1, Path: []string{"trace", "wait"}, Value: &v})
	}
	if _, err = patch("45 MB"); err == nil {
		t.Fatal("changed unit in numeric scene")
	}
	b, err := patch("75 ms")
	if err != nil || b.Nodes[1].Child.Nodes[1].Value != "75 ms" || e.Nodes[1].Child.Nodes[1].Value != "600 ms" {
		t.Fatal("patch isolation", err)
	}
	for _, m := range []Mark{{Op: "glyph", Points: []int{12, 10}, Text: "unknown"}, {Op: "badge", Points: []int{39, 10}, Text: "Seam"}, {Op: "station", Points: []int{19, 10}}, {Op: "glyph", Points: []int{10, 4}, Text: "api"}} {
		if validMark(m) {
			t.Fatal("accepted invalid symbol", m)
		}
	}
	glyph := Mark{Op: "glyph", Points: []int{10, 10}, Text: "agent"}
	if !validMark(glyph) {
		t.Fatal("missing glyph")
	}
	repeated := Board{ID: "scene", Title: "Test", Kind: "sketch"}
	for range 17 {
		repeated.Ink = append(repeated.Ink, glyph)
	}
	if _, err := Validate(repeated); err == nil {
		t.Fatal("expanded symbol budget")
	}
}

func TestCustomInkAndBounds(t *testing.T) {
	x, y := 4, 1
	b := Board{
		ID: "demo", Title: "Signal",
		Nodes: []Node{{ID: "ms", X: &x, Y: &y, Label: "Delay", Value: "32 ms"}},
		Ink: []Mark{
			{Op: "polygon", Points: []int{0, 39, 50, 0, 99, 39}, Color: "#Ffa523"},
			{Op: "curve", Points: []int{0, 0, 10, 39, 85, 28, 99, 0}, Width: 1},
			{Op: "arc", Points: []int{90, 30, 50, 359, 360}, Color: "#Ff0099", Width: 6},
			{Op: "value", Points: []int{90, 30}, Text: "ms"},
		},
	}
	panel, err := Validate(b)
	if err != nil || panel.Kind != "sketch" {
		t.Fatal("inferred sketch", err)
	}
	b.Ink[1].Points[0] = 50
	if panel.Ink[1].Points[0] != 0 {
		t.Fatal("curve did not get its own control points")
	}
	for i, m := range []Mark{
		{Op: "polygon", Points: []int{3, 4, 5, 6}},
		{Op: "polygon", Points: []int{3, 4, 5, 6, 7, 8, 9}},
		{Op: "curve", Points: []int{0, 0, 10, 10, 80, 30}},
		{Op: "curve", Points: []int{0, 0, 10, 40, 80, 30, 99, 39}},
		{Op: "arc", Points: []int{10, 10, 6, 0, 0}},
		{Op: "arc", Points: []int{10, 10, 6, 0, 361}},
		{Op: "arc", Points: []int{10, 10, 6, 360, 90}},
		{Op: "arc", Points: []int{10, 10, 0, 0, 90}},
		{Op: "arc", Points: []int{10, 10, 51, 0, 90}},
		{Op: "line", Points: []int{1, 2, 3, 4}, Width: 7},
		{Op: "circle", Points: []int{1, 2, 3}, Width: -1},
		{Op: "dot", Points: []int{10, 10, 1}, Width: 2},
		{Op: "line", Points: []int{1, 2, 3, 4}, Color: "#fff"},
		{Op: "line", Points: []int{1, 2, 3, 4}, Color: "#12345g"},
		{Op: "line", Points: []int{1, 2, 3, 4}, Color: "#12345678"},
		{Op: "value", Points: []int{10, 10}, Text: "missing"},
		{Op: "value", Points: []int{10, 10}, Text: "ms/child"},
	} {
		b.Ink = []Mark{m}
		if _, err := Validate(b); err == nil {
			t.Fatalf("accepted malformed mark %d", i)
		}
	}
	b.Ink = make([]Mark, 8)
	for i := range b.Ink {
		b.Ink[i] = Mark{Op: "polygon", Points: make([]int, 64)}
	}
	if _, err := Validate(b); err != nil {
		t.Fatal("256 polygon vertices rejected", err)
	}
	b.Ink = append(b.Ink, panel.Ink[1])
	if _, err := Validate(b); err == nil {
		t.Fatal("curve must share the path and polygon vertex budget")
	}
}

func TestSketchClarityPerKey(t *testing.T) {
	b := Board{Kind: "sketch"}
	for col := range 5 {
		for _, line := range []int{6, 13} {
			b.Ink = append(b.Ink, Mark{Op: "text", Text: "Test", Points: []int{10 + 20*col, line}})
		}
	}
	if note := ClarityAdvice(b); note != "" {
		t.Fatal("separate LCDs were counted as crowded", note)
	}
	b.Ink[1].Points[1] = 9
	if note := ClarityAdvice(b); note == "" {
		t.Fatal("missing warning on overlapping labels")
	}
}

func TestPreviewNeverPublishes(t *testing.T) {
	for _, provider := range []string{"Claude", "ChatGPT"} {
		got := mcpExchange(t, provider, func(Request) Response { t.Fatal("preview reached IPC"); return Response{} }, mcpInitLine,
			`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"deck_draw","arguments":{"id":"test","title":"Test","preview":true,"nodes":[{"label":"A"},{"label":"B"}]}}}`)
		if len(got) != 2 || !got[1].Result.IsError {
			t.Fatal("unavailable preview must never publish")
		}
	}
}

func BenchmarkSceneValidation(b *testing.B) {
	raw, _ := json.Marshal(nightExample())
	b.ReportAllocs()
	for b.Loop() {
		var board Board
		if err := Decode(raw, &board); err != nil {
			b.Fatal(err)
		}
		if _, err := Validate(board); err != nil {
			b.Fatal(err)
		}
	}
}
