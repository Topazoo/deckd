package device

import (
	"context"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/layout"
)

// A call key shows its press at once and takes only one: it says MUTING while the call has not reported, a second
// tap meanwhile sends nothing (two quick taps used to mute and unmute again), and the word the press ends with stays
// on the key when its face turns over to the new state (a mute that showed nothing read as one that had not worked).
func TestACallTapShowsItselfAndTakesOne(t *testing.T) {
	g := newRig(t)
	release := make(chan Outcome)
	g.r.mu.Lock()
	g.r.cfg.Perform = func(ctx context.Context, a layout.Action, hold bool) Outcome {
		g.done <- a.Kind + " " + a.Text + " " + a.Want
		return <-release
	}
	g.r.mu.Unlock()
	g.set(10, layout.Key{Face: face.Key{Kind: face.Tile, Name: "MIC ON", State: "TAP TO MUTE"},
		Tap: &layout.Action{Kind: "call", Text: "mic", Want: "off"}, Ident: "call:mic"})
	g.wait(2 * time.Second)
	g.down(10)
	g.wait(100 * time.Millisecond)
	g.up(10)
	select {
	case got := <-g.done:
		if got != "call mic off" {
			t.Fatalf("ran %q", got)
		}
	case <-time.After(time.Second):
		t.Fatal("the tap ran nothing")
	}
	g.wait(Frame)
	if f := g.face(10); f.Flash != "MUTING" || !f.FlashBusy {
		t.Fatalf("while the call has not reported: %q busy=%v, want MUTING", f.Flash, f.FlashBusy)
	}
	g.wait(500 * time.Millisecond)
	g.down(10)
	g.wait(100 * time.Millisecond)
	g.up(10)
	select {
	case got := <-g.done:
		t.Fatalf("a second tap before the call reported sent %q", got)
	case <-time.After(150 * time.Millisecond):
	}
	// The call reports: the key turns over to MUTED, and that is the press's answer: no word covers it.
	g.set(10, layout.Key{Face: face.Key{Kind: face.Tile, Name: "MUTED", State: "TAP TO UNMUTE"},
		Tap: &layout.Action{Kind: "call", Text: "mic", Want: "on"}, Ident: "call:mic"})
	release <- Outcome{OK: true, Word: "DONE"}
	time.Sleep(5 * time.Millisecond)
	g.r.Drain()
	g.wait(Frame)
	g.wait(WordWait)
	if f := g.face(10); f.Name != "MUTED" || f.Flash != "" || f.FlashBusy {
		t.Fatalf("after the report: %q with %q ok=%v busy=%v", f.Name, f.Flash, f.FlashOK, f.FlashBusy)
	}
	// And the next tap, on the new face, runs (it unmutes).
	g.wait(time.Second)
	g.down(10)
	g.wait(100 * time.Millisecond)
	g.up(10)
	select {
	case got := <-g.done:
		if got != "call mic on" {
			t.Fatalf("the next tap ran %q", got)
		}
	case <-time.After(time.Second):
		t.Fatal("the next tap ran nothing")
	}
	release <- Outcome{OK: true, Word: "DONE"}
}
