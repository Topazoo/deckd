package pictures

import (
	"github.com/topazoo/deckd/internal/face"
	"image"
	"image/color"
	"image/draw"
	"testing"
	"time"
)

func TestLandscapeMarginsPreserveFrame(t *testing.T) {
	for _, rows := range []int{2, 3} {
		for _, size := range []image.Point{{96, 96}, {12, 72}, {512, 24}, {792, 468}, {1, 1024}, {1024, 1}} {
			src := image.NewRGBA(image.Rectangle{Max: size})
			for y := range size.Y {
				for x := range size.X {
					if (x+y)%3 != 0 {
						src.SetRGBA(x, y, color.RGBA{200, 100, 0, 255})
					}
				}
			}
			want := blockOf(src, 5, rows)
			got := clone(want)
			at := fitFrame(size, got.Bounds().Size())
			fillLandscape(got, at)
			for y := range got.Bounds().Dy() {
				for x := range got.Bounds().Dx() {
					c := got.RGBAAt(x, y)
					if image.Pt(x, y).In(at) {
						if c != want.RGBAAt(x, y) {
							t.Fatalf("%v at %d rows changed source at %d %d", size, rows, x, y)
						}
					} else if c.A != 255 || c.R|c.G|c.B == 0 || c.R > 115 || c.G > 130 || c.B > 145 {
						t.Fatalf("bad margin for %v across %d rows at %d %d = %v", size, rows, x, y, c)
					}
				}
			}
		}
	}
}

func landscapeFrames() (*Store, *picture) {
	src := image.NewRGBA(image.Rect(0, 0, 96, 96))
	draw.Draw(src, src.Bounds(), image.NewUniform(color.RGBA{230, 0, 0, 255}), image.Point{}, draw.Src)
	next := image.NewRGBA(src.Bounds())
	draw.Draw(next, next.Bounds(), image.NewUniform(color.RGBA{0, 230, 0, 255}), image.Point{}, draw.Src)
	p := &picture{state: ready, frames: []*image.RGBA{src, next}, ends: []time.Duration{50 * time.Millisecond, 100 * time.Millisecond}, total: 100 * time.Millisecond}
	s := New("", nil, nil, nil)
	s.pics["test"] = p
	return s, p
}

func TestLandscapeClockAndCache(t *testing.T) {
	s, p := landscapeFrames()
	k := face.Key{Kind: face.Picture, Image: "test", Wide: 5, Tall: 2, Console: true}
	sample := func() color.RGBA {
		part, ok, msg := s.Part(k)
		if !ok {
			t.Fatal(msg)
		}
		return part.(*image.RGBA).RGBAAt(120, 80)
	}
	if c := sample(); c.R <= c.G {
		t.Fatalf("red source has wrong margin %v", c)
	}
	cached := p.shown.img
	for i := range 10 {
		k.Col, k.Row = i%5, i/5
		sample()
		if p.shown.img != cached {
			t.Fatal("same frame scaled twice")
		}
	}
	k.Col, k.Row = 0, 0
	k.Phase, _ = s.Clock(k, .05)
	if c := sample(); c.G <= c.R || p.shown.img == cached {
		t.Fatalf("second frame margin %v", c)
	}
	k.Phase, _ = s.Clock(k, .1)
	if c := sample(); c.R <= c.G {
		t.Fatalf("wraparound margin %v", c)
	}
	k.Console = false
	if c := sample(); c != (color.RGBA{A: 255}) {
		t.Fatalf("console tint leaked to an extension %v", c)
	}
	k.Console = true
	if c := sample(); c.R <= c.G {
		t.Fatalf("missed restored tint %v", c)
	}
}

func BenchmarkLandscape(b *testing.B) {
	for _, tc := range []struct {
		name           string
		console, cache bool
	}{{"Fitted", false, false}, {"Margins", true, false}, {"Cached", true, true}} {
		b.Run(tc.name, func(b *testing.B) {
			s, _ := landscapeFrames()
			k := face.Key{Kind: face.Picture, Image: "test", Wide: 5, Tall: 3, Console: tc.console}
			s.Part(k)
			b.ReportAllocs()
			for i := 0; b.Loop(); i++ {
				if !tc.cache {
					k.Phase = float64((i+1)%2) * .05
				}
				for n := range 15 {
					k.Col, k.Row = n%5, n/5
					s.Part(k)
				}
			}
		})
	}
}
