package render

import (
	"bytes"
	"image"
	"image/draw"
	"image/png"
	"os"
	"sync"
	"testing"

	"github.com/topazoo/deckd/internal/easel"
	"github.com/topazoo/deckd/internal/face"
)

func sampleSketch() []easel.Mark {
	return []easel.Mark{
		{Op: "line", Points: []int{0, 10, 99, 10}, Color: "slate"},
		{Op: "path", Points: []int{30, 16, 30, 30, 45, 30}, Color: "amber"},
		{Op: "arrow", Points: []int{45, 30, 45, 17}, Color: "amber"},
		{Op: "arrow", Points: []int{16, 10, 23, 10}},
		{Op: "arrow", Points: []int{36, 10, 43, 10}},
		{Op: "arrow", Points: []int{56, 10, 63, 10}, Color: "violet"},
		{Op: "arrow", Points: []int{76, 10, 83, 10}, Color: "mint"},
		{Op: "rect", Points: []int{3, 4, 16, 16}, Color: "blue"},
		{Op: "circle", Points: []int{30, 10, 6}, Color: "cyan"},
		{Op: "box", Points: []int{43, 4, 56, 16}, Color: "violet"},
		{Op: "rect", Points: []int{63, 4, 76, 16}, Color: "violet"},
		{Op: "circle", Points: []int{90, 10, 6}, Color: "mint"},
		{Op: "dot", Points: []int{90, 30, 6}, Color: "mint"},
		{Op: "text", Points: []int{10, 10}, Text: "Query"},
		{Op: "text", Points: []int{30, 10}, Text: "API"},
		{Op: "text", Points: []int{50, 10}, Text: "Cache", Color: "black"},
		{Op: "text", Points: []int{70, 10}, Text: "Index"},
		{Op: "text", Points: []int{90, 10}, Text: "DB"},
		{Op: "text", Points: []int{10, 30}, Text: "Write path", Color: "amber"},
		{Op: "text", Points: []int{90, 30}, Text: "OK", Color: "black"},
		{Op: "path", Points: []int{52, 35, 54, 31, 59, 33, 64, 23, 66, 27, 71, 25, 77, 28, 84, 30}, Color: "orange"},
		{Op: "text", Points: []int{70, 36}, Text: "Load"},
	}
}

func TestEaselSketchKeys(t *testing.T) {
	ink := sampleSketch()
	grid := image.NewRGBA(image.Rect(0, 0, 5*sketchPitch/2-9, 2*sketchPitch/2-9))
	draw.Draw(grid, grid.Bounds(), image.Black, image.Point{}, draw.Src)
	for i := range 10 {
		k := face.Key{Kind: face.Flat, Console: true, Icon: "easel-sketch", Col: i % 5, Row: i / 5, Ink: ink}
		if i == 0 {
			k.Name = "Query"
		}
		raw, of := DrawAt(k, DevicePixels)
		if len(of) > 0 {
			t.Fatal(of)
		}
		im, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		dst := im.Bounds().Add(image.Pt(k.Col*sketchPitch/2, k.Row*sketchPitch/2))
		draw.Draw(grid, dst, im, image.Point{}, draw.Src)
		if i == 0 {
			k.Name = ""
			plain, _ := DrawAt(k, DevicePixels)
			k.Pressed = true
			pressed, _ := DrawAt(k, DevicePixels)
			if bytes.Equal(raw, plain) || bytes.Equal(plain, pressed) {
				t.Fatal("missing hotspot or pressed feedback")
			}
		}
	}
	if out := os.Getenv("DECKD_SKETCH_PNG"); out != "" {
		if err := os.WriteFile(out, encodePNG(grid), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestEaselSketchSeamsAndCache(t *testing.T) {
	marks := []easel.Mark{{Op: "line", Points: []int{10, 10, 90, 10}, Color: "cyan"}, {Op: "line", Points: []int{30, 0, 30, 39}, Color: "cyan"}}
	im := sketchImage(marks)
	if im != sketchImage(marks) {
		t.Fatal("cache miss for identical marks")
	}
	for i := range 4 {
		for _, x := range []int{i*sketchPitch + keySize - 1, (i + 1) * sketchPitch} {
			if im.RGBAAt(x, 72).G < 200 {
				t.Fatal("stroke missed horizontal seam", x)
			}
		}
	}
	for _, y := range []int{keySize - 1, sketchPitch} {
		if im.RGBAAt(sketchPitch+72, y).G < 200 {
			t.Fatal("stroke missed vertical seam", y)
		}
	}
	marks[0].Color = "red"
	next := sketchImage(marks)
	if next == im || next.RGBAAt(75, 72).R < 200 {
		t.Fatal("stale art")
	}
	marks[0].Points[0] = 50
	if sketchImage(marks).RGBAAt(75, 72).R >= 200 {
		t.Fatal("mutated point stayed cached")
	}
}

func TestEaselSketchDiagonal(t *testing.T) {
	im := sketchImage([]easel.Mark{{Op: "line", Points: []int{10, 10, 90, 30}, Color: "mint"}})
	// Across four key pitches the ray gains one pitch of height. Skip
	// the hidden gutters and check the visible endpoints on both sides.
	for x := 72; x <= 4*sketchPitch+72; x++ {
		y := 72 + (x-72)/4
		if x%sketchPitch < keySize && y%sketchPitch < keySize && im.RGBAAt(x, y).G < 190 {
			t.Fatalf("diagonal discontinuity at (%d,%d)", x, y)
		}
	}
}

func TestEaselSketchCustomGeometry(t *testing.T) {
	ink := []easel.Mark{
		{Op: "polygon", Points: []int{1, 2, 19, 2, 10, 18}, Color: "#Ff1020"},
		{Op: "curve", Points: []int{10, 10, 20, 10, 40, 10, 50, 10}, Color: "#00ff00", Width: 6},
		{Op: "arc", Points: []int{70, 10, 5, 270, 180}, Color: "#ff00ff", Width: 2},
	}
	im := sketchImage(ink)
	if c := im.RGBAAt(72, 40); c.R != 255 || c.G != 16 || c.B != 32 {
		t.Fatalf("custom polygon color rendered as %v", c)
	}
	if c := im.RGBAAt(72, 72); c.G != 255 || c.R != 0 {
		t.Fatal("the later curve should paint over the polygon", c)
	}
	for _, x := range []int{keySize - 1, sketchPitch, sketchPitch + keySize - 1, 2 * sketchPitch} {
		if im.RGBAAt(x, 77).G < 225 {
			t.Fatal("wide curve missed a seam", x)
		}
	}
	ink[1].Width = 1
	if sketchImage(ink).RGBAAt(sketchPitch, 77).G > 120 {
		t.Fatal("stroke width did not affect pixels")
	}
	cx := 3*sketchPitch + 72
	if im.RGBAAt(cx+36, 72).R < 200 || im.RGBAAt(cx-36, 72).R > 100 || im.RGBAAt(cx, 72).R > 100 {
		t.Fatal("arc must sweep clockwise via the right edge with its center cut out")
	}
}

func TestEaselSketchBoundedAndConcurrent(t *testing.T) {
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			k := face.Key{Console: true, Kind: face.Tile, Icon: "easel-sketch", Col: i % 5, Row: i / 5, Ink: sampleSketch()}
			k.Ink = append(k.Ink, easel.Mark{Op: "path", Points: []int{0, 0, 1}}, easel.Mark{Op: "dot", Points: []int{0, 0, 1 << 30}}, easel.Mark{Op: "text", Points: []int{99, 39}, Text: "a long label near edge"})
			k.Ink[0].Points[0] = i
			if _, of := DrawAt(k, DevicePixels); len(of) != 0 {
				t.Error(of)
			}
		})
	}
	wg.Wait()
}

func BenchmarkEaselSketch(b *testing.B) {
	marks := sampleSketch()
	b.Run("new", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			marks[0].Points[1] = i % 20
			sketchImage(marks)
		}
	})
	b.Run("dense", func(b *testing.B) {
		// The maximum 256 path vertices across eight 32-point polylines.
		dense := make([]easel.Mark, 8)
		for i := range dense {
			dense[i].Op = "path"
			for j := range 32 {
				dense[i].Points = append(dense[i].Points, 99*(j%2), (i*17+j*13)%40)
			}
		}
		for i := 0; i < b.N; i++ {
			dense[0].Points[1] = i % 20
			sketchImage(dense)
		}
	})
	b.Run("cached", func(b *testing.B) {
		for b.Loop() {
			sketchImage(marks)
		}
	})
}
