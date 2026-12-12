package device

import (
	"math"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/layout"
)

func ptr[T any](v T) *T { return &v }

// A gauge first seen shows its value at once; a new value is eased to, drawn as moving until the gauge is there, and
// then it stops moving (note 172: an extension that sends ten values a second still moves smoothly).
func TestAGaugeEasesToItsValue(t *testing.T) {
	g := newRig(t)
	k := layout.Key{Face: face.Key{Kind: face.Meter, Name: "BUILD", Pct: ptr(20)}, Ident: "build"}
	g.set(0, k)
	g.wait(Frame)
	if f := g.face(0); *f.Pct != 20 || f.Anim != "" {
		t.Fatalf("first seen: %d %q", *f.Pct, f.Anim)
	}
	k.Face.Pct = ptr(80)
	g.set(0, k)
	g.wait(Frame)
	if f := g.face(0); *f.Pct <= 20 || *f.Pct >= 80 || f.Anim != face.AnimGlide {
		t.Fatalf("a frame after the change: %d %q", *f.Pct, f.Anim)
	}
	g.wait(time.Second)
	if f := g.face(0); *f.Pct != 80 || f.Anim != "" {
		t.Fatalf("a second later: %d %q", *f.Pct, f.Anim)
	}
	ring := layout.Key{Face: face.Key{Kind: face.Tile, Name: "UPLOAD", Progress: ptr(0.1)}, Ident: "upload"}
	g.set(1, ring)
	g.wait(Frame)
	ring.Face.Progress = ptr(0.9)
	g.set(1, ring)
	g.wait(Frame)
	if f := g.face(1); *f.Progress <= 0.1 || *f.Progress >= 0.9 {
		t.Fatalf("a ring a frame after the change: %v", *f.Progress)
	}
}

// A bar's peak stays where the bar pushed it for peakHold, then falls at peakFall until it meets the bar.
func TestPeaksHoldThenFall(t *testing.T) {
	g := newRig(t)
	k := layout.Key{Face: face.Key{Kind: face.Levels, Levels: []float64{1}, HoldPeaks: true}, Ident: "eq"}
	g.set(0, k)
	g.wait(Frame)
	k.Face.Levels = []float64{0.2}
	g.set(0, k)
	g.wait(peakHold / 2)
	if f := g.face(0); len(f.Peaks) != 1 || f.Peaks[0] != 1 || f.Levels[0] > 0.25 {
		t.Fatalf("held: peaks %v, bar %v", f.Peaks, f.Levels)
	}
	g.wait(peakHold/2 + 500*time.Millisecond)
	if p := g.face(0).Peaks[0]; p > 1-peakFall*0.3 || p < 1-peakFall*0.7 {
		t.Fatalf("half a second into its fall: %v", p)
	}
	g.wait(2 * time.Second)
	if f := g.face(0); math.Abs(f.Peaks[0]-0.2) > 1e-9 || f.Anim != "" {
		t.Fatalf("fallen: peak %v, %q", f.Peaks[0], f.Anim)
	}
	k.Face.HoldPeaks = false
	g.set(0, k)
	g.wait(Frame)
	if f := g.face(0); f.Peaks != nil {
		t.Fatalf("peaks on a key that did not ask: %v", f.Peaks)
	}
}

// A gauge that cannot tell how far along it is slides, one pass a slideTurn; the gauges of keys gone are forgotten.
func TestALoadingGaugeSlidesAndGoneGaugesAreForgotten(t *testing.T) {
	g := newRig(t)
	g.set(0, layout.Key{Face: face.Key{Kind: face.Meter, Name: "SYNC", Loading: true}, Ident: "sync"})
	g.set(1, layout.Key{Face: face.Key{Kind: face.Dial, Name: "CPU", Pct: ptr(40)}, Ident: "cpu"})
	g.wait(Frame)
	a := g.face(0)
	g.wait(slideTurn / 4)
	b := g.face(0)
	if a.Anim != face.AnimSlide || b.Anim != face.AnimSlide || a.Phase == b.Phase {
		t.Fatalf("a loading meter: %q %v, then %q %v", a.Anim, a.Phase, b.Anim, b.Phase)
	}
	g.r.mu.Lock()
	_, kept := g.r.gauges["cpu"]
	g.r.mu.Unlock()
	if !kept {
		t.Fatal("the dial's gauge was not kept")
	}
	g.set(1, layout.Key{Face: face.Key{Kind: face.Blank}})
	g.wait(Frame)
	g.r.mu.Lock()
	n := len(g.r.gauges)
	g.r.mu.Unlock()
	if n != 0 {
		t.Fatalf("%d gauges kept after their keys went", n)
	}
}
