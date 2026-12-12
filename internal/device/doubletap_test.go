package device

import (
	"context"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/layout"
)

func doubleRig(t *testing.T) *rig {
	g := newRig(t)
	g.r.mu.Lock()
	g.r.cfg.Perform = func(ctx context.Context, a layout.Action, hold bool) Outcome {
		g.done <- a.Kind
		return Outcome{OK: true}
	}
	g.r.mu.Unlock()
	return g
}

func tapOnce(g *rig, i int) {
	g.down(i)
	g.wait(50 * time.Millisecond)
	g.up(i)
}

// A key with a double tap waits a moment after a tap: two taps in that moment run its double tap, not its tap twice;
// one tap runs its tap once the moment has passed. A key with none fires at once, as before.
func TestADoubleTap(t *testing.T) {
	g := doubleRig(t)
	k := layout.Key{Face: face.Key{Kind: face.Tile, Icon: "plus-circle", Name: "COUNT"}, Tap: &layout.Action{Kind: "single"},
		DoubleTap: &layout.Action{Kind: "double"}, Ident: "count"}
	plain := layout.Key{Face: face.Key{Kind: face.Tile, Icon: "copy", Name: "COPY"}, Tap: &layout.Action{Kind: "plain"}, Ident: "copy"}
	g.set(0, k)
	g.set(1, plain)
	g.wait(2 * time.Second)

	tapOnce(g, 0) // one tap: nothing yet
	g.expect("")
	g.wait(DoubleWait + Frame)
	g.expect("single")
	g.wait(2 * time.Second)

	tapOnce(g, 0) // two taps: the double tap, once
	g.wait(100 * time.Millisecond)
	tapOnce(g, 0)
	g.expect("double")
	g.wait(DoubleWait + 2*Frame)
	g.expect("")
	g.wait(2 * time.Second)

	tapOnce(g, 1) // a key with no double tap: at once
	g.expect("plain")
}

// A second press that becomes a hold takes the waiting tap with it, and a waiting tap whose key changed does not run.
func TestADoubleTapThatIsNot(t *testing.T) {
	g := doubleRig(t)
	k := layout.Key{Face: face.Key{Kind: face.Tile, Icon: "plus-circle", Name: "COUNT"}, Tap: &layout.Action{Kind: "single"},
		DoubleTap: &layout.Action{Kind: "double"}, Hold: &layout.Action{Kind: "reset"}, HoldMs: 1000, Ident: "count"}
	g.set(0, k)
	g.wait(2 * time.Second)
	tapOnce(g, 0)
	g.wait(100 * time.Millisecond)
	g.down(0) // the second press is held: the hold, and no tap
	g.wait(1200 * time.Millisecond)
	g.expect("reset")
	g.up(0)
	g.wait(DoubleWait + 2*Frame)
	g.expect("")
	g.wait(3 * time.Second)

	tapOnce(g, 0) // the key becomes another before the wait is over: its tap does not run
	other := k
	other.Ident, other.Face.Name = "count:5", "COUNT 5"
	g.set(0, other)
	g.wait(DoubleWait + 2*Frame)
	g.expect("")
}
