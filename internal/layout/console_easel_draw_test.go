package layout

import (
	"bytes"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/easel"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/render"
)

func canvasExamples() []easel.Board {
	child := &easel.Panel{Kind: "list", Title: "Schema", Nodes: []easel.Node{{Label: "Payload"}, {Label: "Signature"}}}
	return []easel.Board{
		{ID: "plan", Kind: "plan", Title: "Release", Nodes: []easel.Node{
			{Label: "Read diff", State: "done"},
			{Label: "Run tests", State: "done"},
			{Label: "Check CI", State: "active"},
			{Label: "Peer review", State: "blocked"},
			{Label: "Stage build"},
			{Label: "Canary"},
			{Label: "Monitor"},
			{Label: "Roll out"},
		}},
		{ID: "flow", Kind: "flow", Title: "PR gate", Nodes: []easel.Node{
			{Label: "Push", Icon: "code", State: "done"},
			{Label: "CI OK?", Icon: "branch", State: "active"},
			{Label: "Review", Icon: "user"},
			{Label: "Fix tests", Icon: "test"},
			{Label: "Ship", Icon: "deploy"},
		}, Edges: []easel.Edge{{From: "1", To: "2"}, {From: "2", To: "3", Label: "Yes"}, {From: "2", To: "4", Label: "No"}, {From: "3", To: "5"}}},
		{ID: "system", Kind: "system", Title: "Ingress", Nodes: []easel.Node{
			{Label: "Browser", Icon: "web"},
			{Label: "Gateway", Icon: "api"},
			{Label: "Service", Icon: "server", Child: child},
			{Label: "Job queue", Icon: "queue", State: "warning", Child: child},
			{Label: "Storage", Icon: "db"},
			{Label: "Agent", Icon: "agent", State: "active"},
			{Label: "Reports", Icon: "file"},
		}, Edges: []easel.Edge{{From: "1", To: "2"}, {From: "2", To: "3"}, {From: "2", To: "4"}, {From: "3", To: "5"}, {From: "4", To: "6"}, {From: "6", To: "7"}, {From: "5", To: "7"}}},
		{ID: "fork", Kind: "flow", Title: "Bundle", Nodes: []easel.Node{
			{Label: "Source", Icon: "code"},
			{Label: "Tests", Icon: "test"},
			{Label: "Lint", Icon: "check"},
			{Label: "Ready?", Icon: "branch"},
			{Label: "Deploy", Icon: "deploy"},
		}, Edges: []easel.Edge{{From: "1", To: "2"}, {From: "1", To: "3"}, {From: "2", To: "4"}, {From: "3", To: "4"}, {From: "4", To: "5"}}},
		{ID: "short", Kind: "plan", Title: "PR", Nodes: []easel.Node{
			{Label: "Trace error", Icon: "code", State: "done"}, {Label: "Patch API", Icon: "file", State: "active"}, {Label: "Add test", Icon: "test"}, {Label: "Open PR", Icon: "deploy"},
		}},
		{ID: "list", Kind: "list", Title: "Integration checklist", Nodes: []easel.Node{
			{ID: "a", Label: "Read schema", State: "done"},
			{ID: "b", Label: "Map keys", Value: "24 keys", State: "done", Icon: "code", Child: child},
			{ID: "c", Label: "Sync staging", Value: "72%", State: "active", Icon: "db"},
			{ID: "d", Label: "Check SSO", Value: "Expired", State: "blocked", Icon: "lock"},
			{ID: "e", Label: "Test live"},
			{ID: "f", Label: "Review logs", State: "warning", Icon: "file"},
			{ID: "g", Label: "Deploy", Icon: "deploy"},
		}},
	}
}

func TestEaselCanvasScreens(t *testing.T) {
	for _, example := range canvasExamples() {
		b, err := easel.Validate(example)
		if err != nil {
			t.Fatal(err)
		}
		in := Input{Cfg: &config.Config{Console: true}}
		cells := drawEasel(in, b)
		screen := image.NewRGBA(image.Rect(0, 0, Cols*81+9, 2*81+9))
		draw.Draw(screen, screen.Bounds(), &image.Uniform{C: image.Black.C}, image.Point{}, draw.Src)
		seen := map[string]bool{}
		starts, ends := 0, 0
		for i, k := range cells {
			f := k.Face
			if f.Diagram == nil || !f.Console {
				t.Fatalf("empty cell %d", i)
			}
			for _, w := range f.Diagram.Wires {
				if w.From == face.NodePort {
					starts++
				}
				if w.To == face.NodePort {
					ends++
				}
			}
			if f.Kind == face.Tile {
				if k.Tap == nil || k.Tap.Kind != "view" || k.Tap.View != "consoleeaseldetail" || seen[k.Tap.ID] || k.Hold != nil || k.DoubleTap != nil {
					t.Fatalf("invalid node action %d", i)
				}
				if f.Diagram.Child != (b.Nodes[f.N-1].Child != nil) {
					t.Error("missing or spurious child indicator")
				}
				seen[k.Tap.ID] = true
			} else if f.Kind != face.Flat || k.Tap != nil || k.Hold != nil || k.DoubleTap != nil {
				t.Fatal("active backdrop")
			}
			raw, over := render.DrawAt(f, render.DevicePixels)
			if len(over) > 0 {
				t.Fatal(over)
			}
			im, err := png.Decode(bytes.NewReader(raw))
			if err != nil {
				t.Fatal(err)
			}
			x, y := 9+i%Cols*81, 9+i/Cols*81
			draw.Draw(screen, im.Bounds().Add(image.Pt(x, y)), im, image.Point{}, draw.Src)
			if f.Lane == face.Work {
				f.Phase = .5
				after, _ := render.DrawAt(f, render.DevicePixels)
				if f.Fps > 10 || f.Anim == "" || bytes.Equal(raw, after) {
					t.Error("active animation")
				}
			}
		}
		if starts != len(b.Edges) || ends != starts || len(seen) != len(b.Nodes) {
			t.Errorf("lost endpoints on %s", b.ID)
		}
		for _, n := range b.Nodes {
			if !seen[b.ID+"/"+n.ID] {
				t.Error("missing", n.ID)
			}
		}
		if dir := os.Getenv("DECKD_EASEL_PROOF_DIR"); dir != "" {
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			var buf bytes.Buffer
			if err := png.Encode(&buf, screen); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, b.ID+".png"), buf.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
		}
		in.Cfg.ConsoleStill = true
		for i, k := range drawEasel(in, b) {
			if k.Face.Anim != "" || !reflect.DeepEqual(k.Tap, cells[i].Tap) {
				t.Error("still setting ignored, or identity changed")
			}
		}
	}
}

func TestEaselCanvasExplicit(t *testing.T) {
	b := canvasExamples()[2]
	for i := range b.Nodes {
		x, y := 4-i%Cols, 1-i/Cols
		b.Nodes[i].X, b.Nodes[i].Y = &x, &y
	}
	b, err := easel.Validate(b)
	if err != nil {
		t.Fatal(err)
	}
	ks := drawEasel(Input{}, b)
	for i, n := range b.Nodes {
		if ks[9-i].Face.Name != n.Label {
			t.Fatal("ignored coordinate", i)
		}
	}
}

func TestEaselCanvasList(t *testing.T) {
	b := canvasExamples()[5]
	b.ID = "chat/working"
	cells := drawEasel(Input{}, b)
	for i, k := range cells {
		if len(k.Face.Diagram.Wires) > 0 {
			t.Fatal("list item joined to another")
		}
		if i < len(b.Nodes) {
			n := b.Nodes[i]
			if k.Face.N != i+1 || k.Face.Name != n.Label || k.Tap == nil || k.Tap.ID != b.ID+"/"+n.ID {
				t.Fatalf("list order or nested detail id at %d", i)
			}
		}
	}
}

func TestEaselCanvasDenseCycle(t *testing.T) {
	b := easel.Board{Kind: "system", Title: "Services", ID: "cycle"}
	for i := range 10 {
		b.Nodes = append(b.Nodes, easel.Node{ID: itoa(i), Label: "Service " + itoa(i), Icon: "server"})
		b.Edges = append(b.Edges, easel.Edge{From: itoa(i), To: itoa((i + 1) % 10)})
	}
	for i := range 4 {
		b.Edges = append(b.Edges, easel.Edge{From: itoa(i), To: itoa(4 + i)})
	}
	b, err := easel.Validate(b)
	if err != nil {
		t.Fatal(err)
	}
	for i, k := range drawEasel(Input{}, b) {
		if k.Tap == nil {
			t.Error(i)
		}
		if _, over := render.DrawAt(k.Face, render.DevicePixels); len(over) > 0 {
			t.Fatal(over)
		}
	}
}

func BenchmarkEaselCanvas(b *testing.B) {
	board, err := easel.Validate(canvasExamples()[2])
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		drawEasel(Input{}, board)
	}
}

func TestEaselCanvasTracedBranches(t *testing.T) {
	b, err := easel.Validate(easel.Examples()[4])
	if err != nil {
		t.Fatal(err)
	}
	selected := drawEasel(Input{}, b)
	if selected[3].Face.Diagram.Value != "Timeout" || selected[3].Face.Lane != face.Warn {
		t.Error("lost the warning or its value")
	}
	b.Trace = nil
	original := drawEasel(Input{}, b)
	for i, k := range selected {
		if !reflect.DeepEqual(k.Tap, original[i].Tap) {
			t.Error("highlight changed destination", i)
		}
		if k.Face.Kind != face.Tile {
			continue
		}
		want := face.TracePath
		if i == 4 || i == 6 {
			want = face.TraceOther
		}
		if k.Face.Diagram.Trace != want {
			t.Errorf("cell %d trace", i)
		}
		a, _ := render.DrawAt(k.Face, render.DevicePixels)
		z, _ := render.DrawAt(original[i].Face, render.DevicePixels)
		if bytes.Equal(a, z) {
			t.Errorf("highlight missing on %d", i)
		}
	}
	for _, w := range selected[3].Face.Diagram.Wires {
		if (w.To == face.EastPort) != (w.Trace == face.TraceOther) {
			t.Error("wrong branch illuminated")
		}
	}
}
