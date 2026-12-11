package device

import (
	"context"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/layout"
)

// A tap whose action succeeds with no word of its own says what happened for a second: a tap that brought a window
// forward left the key as it was, 33 of 40 actions in a day, and a press that seemed to do nothing was pressed
// again (audit 2026-12-08).
func TestATapThatWorksSaysSo(t *testing.T) {
	g := newRig(t)
	g.r.mu.Lock()
	g.r.cfg.Perform = func(ctx context.Context, a layout.Action, hold bool) Outcome {
		g.done <- a.Kind
		return Outcome{OK: true}
	}
	g.r.mu.Unlock()
	keys := []struct {
		kind, want string
	}{{"raise", "IN FRONT"}, {"tab", "IN FRONT"}, {"url", "OPENED"}, {"file", "OPENED"}, {"frob", "DONE"}}
	for i, k := range keys {
		g.set(i, layout.Key{Face: face.Key{Kind: face.Tile, Name: k.kind}, Tap: &layout.Action{Kind: k.kind}, Ident: "k:" + k.kind})
	}
	g.wait(2 * time.Second)
	for i, k := range keys {
		g.down(i)
		g.wait(100 * time.Millisecond)
		g.up(i)
		g.expect(k.kind)
		g.wait(100 * time.Millisecond)
		if f := g.face(i); f.Flash != k.want || !f.FlashOK {
			t.Errorf("%s: the key shows %q (ok %v), want %s", k.kind, f.Flash, f.FlashOK, k.want)
		}
	}
	g.wait(time.Second)
	for i, k := range keys {
		if f := g.face(i); f.Flash != "" {
			t.Errorf("%s: %q still shows after a second", k.kind, f.Flash)
		}
	}
}
