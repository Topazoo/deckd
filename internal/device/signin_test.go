package device

import (
	"context"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/layout"
)

// The sign-in key stays in flight, saying IN BROWSER, until the deck reads a new sign-in (then SIGNED IN), so its
// face does not ask for a sign-in again while the browser waits; it used to show BROWSER for 3 s and then SIGN IN.
func TestTheSignInKeyWaitsForTheSignIn(t *testing.T) {
	g := newRig(t)
	var sso time.Time
	g.r.mu.Lock()
	g.r.cfg.Perform = func(ctx context.Context, a layout.Action, hold bool) Outcome {
		g.done <- a.Kind
		return Outcome{OK: true, Word: "IN BROWSER", Pending: true}
	}
	g.r.cfg.Snap = func() live.Snapshot { g.mu.Lock(); defer g.mu.Unlock(); return live.Snapshot{SSO: sso} }
	g.r.mu.Unlock()
	g.set(3, layout.Key{Face: face.Key{Kind: face.Tile, Name: "AWS", State: "SIGN IN"}, Tap: &layout.Action{Kind: "sso"}, Ident: "aws:expired"})
	g.wait(2 * time.Second)
	g.down(3)
	g.up(3)
	select {
	case <-g.done:
	case <-time.After(time.Second):
		t.Fatal("the tap ran nothing")
	}
	time.Sleep(5 * time.Millisecond)
	g.r.Drain()
	g.wait(10 * time.Second)
	if f := g.face(3); f.Flash != "IN BROWSER" || !f.FlashBusy {
		t.Fatalf("10 s on: %q busy=%v, want IN BROWSER", f.Flash, f.FlashBusy)
	}
	g.down(3)
	g.up(3)
	select {
	case k := <-g.done:
		t.Fatalf("a second tap ran %s", k)
	case <-time.After(200 * time.Millisecond):
	}
	g.mu.Lock()
	sso = g.now.Add(8 * time.Hour) // he approved in the browser: a new sign-in
	g.mu.Unlock()
	g.wait(2 * time.Second)
	if f := g.face(3); f.Flash != "SIGNED IN" || f.FlashBusy {
		t.Fatalf("after the sign-in: %q busy=%v, want SIGNED IN", f.Flash, f.FlashBusy)
	}
}
