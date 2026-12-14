package layout

import (
	"bytes"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/topazoo/deckd/internal/easel"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/render"
)

func chartFixture(kind string, labels, quantities []string, t *testing.T) *easelArt {
	t.Helper()
	a := &easelArt{}
	for i, v := range quantities {
		a.nodes = append(a.nodes, easel.Node{ID: "n" + strconv.Itoa(i), Label: labels[i], Value: v})
	}
	values, unit, ok := easel.Quantities(a.nodes)
	if !ok {
		t.Fatal("bad chart fixture")
	}
	if kind == "waterfall" {
		waterfallArt(a, values, unit)
	} else {
		compareArt(a, values, unit)
	}
	return a
}

func TestEaselChartLegends(t *testing.T) {
	for _, data := range []struct {
		name           string
		labels, values []string
	}{
		{"two", []string{"Now", "Proposed"}, []string{"800 ms", "500 ms"}},
		{"three", []string{"API", "Queue", "Worker"}, []string{"80 ms", "600 ms", "120 ms"}},
		{"four", []string{"API", "Queue", "Worker", "Send"}, []string{"80 ms", "600 ms", "80 ms", "40 ms"}},
		{"zero", []string{"Ingest", "Query", "Cache", "Flush"}, []string{"0 ms", "0.01 ms", "0 ms", "100 ms"}},
		{"equal", []string{"Blue", "Gold", "Teal"}, []string{"68.5%", "68.5%", "68.5%"}},
		{"wide", []string{"Processor", "API check", "Data sync", "Run tasks"}, []string{"125.5 ms", "103.6 ms", "313.5 ms", "3.6 ms"}},
	} {
		for _, kind := range []string{"waterfall", "compare"} {
			t.Run(data.name+"-"+kind, func(t *testing.T) {
				a := chartFixture(kind, data.labels, data.values, t)
				if _, err := easel.Validate(easel.Board{ID: "demo", Title: "Chart", Kind: "sketch", Nodes: a.nodes, Ink: a.ink}); err != nil {
					t.Fatal(err)
				}
				for i, n := range a.nodes {
					if n.X == nil || n.Y == nil || n.ID != "n"+strconv.Itoa(i) {
						t.Fatal("lost tap", n)
					}
					label, caption := false, false
					for _, m := range a.ink {
						if m.Op != "text" {
							continue
						}
						if m.Points[0]/20 != *n.X {
							continue
						}
						label = label || m.Text == n.Label && m.Points[1]/20 == *n.Y
						caption = caption || m.Text == n.Value
					}
					if !label || !caption {
						t.Fatalf("key lost a label or original reading, node %+v", n)
					}
				}
				if dir := os.Getenv("DECKD_CHART_DIR"); dir != "" {
					writeEaselChart(t, a, filepath.Join(dir, data.name+"-"+kind+".png"))
				}
			})
		}
	}
}

func writeEaselChart(t *testing.T, a *easelArt, path string) {
	t.Helper()
	const size = render.DevicePixels
	const gap = size / 8
	const step = size + gap
	grid := image.NewRGBA(image.Rect(0, 0, 5*step+gap, 2*step+gap))
	draw.Draw(grid, grid.Bounds(), image.Black, image.Point{}, draw.Src)
	for i := range 10 {
		k := face.Key{Kind: face.Flat, Icon: "easel-sketch", Console: true, Ink: a.ink, Col: i % 5, Row: i / 5}
		for _, n := range a.nodes {
			if *n.X == k.Col && *n.Y == k.Row {
				k.Name = n.Label
			}
		}
		raw, of := render.DrawAt(k, size)
		if len(of) > 0 {
			t.Fatal(of)
		}
		im, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		draw.Draw(grid, im.Bounds().Add(image.Pt(gap+k.Col*step, gap+k.Row*step)), im, image.Point{}, draw.Src)
	}
	var b bytes.Buffer
	if err := png.Encode(&b, grid); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestEaselChartProportions(t *testing.T) {
	values := []string{"0 ms", "1 ms", "2 ms", "3 ms"}
	labels := []string{"Cache", "API", "DB", "UI"}
	for _, kind := range []string{"waterfall", "compare"} {
		a := chartFixture(kind, labels, values, t)
		sizes := []int{}
		for _, m := range a.ink {
			if m.Op != "box" {
				continue
			}
			if kind == "waterfall" {
				sizes = append(sizes, m.Points[2]-m.Points[0])
			} else {
				sizes = append(sizes, m.Points[3]-m.Points[1])
			}
		}
		if kind == "waterfall" && !slices.Equal(sizes, []int{9, 18, 27}) || kind == "compare" && !slices.Equal(sizes, []int{7, 15, 22}) {
			t.Fatal(kind, "biased geometry", sizes)
		}
	}
}

func TestEaselChartFacts(t *testing.T) {
	for _, tc := range []struct {
		kind         string
		values, want []string
	}{
		{"waterfall", []string{"80 ms", "600 ms", "80 ms", "40 ms"}, []string{"800ms", "75%", "of total"}},
		{"waterfall", []string{"0.1 s", "0.2 s"}, []string{"0.3s", "33.3%", "66.7%"}},
		{"waterfall", []string{"0 MB", "1 MB"}, []string{"0%", "100%"}},
		{"compare", []string{"68.5%", "51.25%"}, []string{"17.25pp", "74.8%"}},
		{"compare", []string{"0.001 s", "0.003 s"}, []string{"0.002s", "33.3%"}},
		{"compare", []string{"7", "7"}, []string{"Gap", "0", "100%"}},
	} {
		a := chartFixture(tc.kind, []string{"API", "Queue", "Worker", "Send"}, tc.values, t)
		for _, want := range tc.want {
			if !slices.ContainsFunc(a.ink, func(m easel.Mark) bool { return m.Op == "text" && m.Text == want }) {
				t.Errorf("%s%v missing %q", tc.kind, tc.values, want)
			}
		}
		for _, mark := range a.ink {
			if mark.Color == "red" {
				t.Error("inferred alarm from magnitude")
			}
		}
	}
}
