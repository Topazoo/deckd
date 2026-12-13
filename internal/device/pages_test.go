package device

import (
	"fmt"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/layout"
)

func (g *rig) tap(i int) {
	g.down(i)
	g.wait(100 * time.Millisecond)
	g.up(i)
}

func (g *rig) viewNow() layout.View {
	g.r.mu.Lock()
	defer g.r.mu.Unlock()
	return g.r.view
}

// pagesRig has home with a waiting chat at key 0 and the PR list at key 8; a page has BACK at key 0 and NEXT at key
// 14 with one ident for every part of the list, as layout's listPage gives it.
func pagesRig(t *testing.T) *rig {
	g := newRig(t)
	g.r.mu.Lock()
	g.r.cfg.Layout = func(in layout.Input) [layout.N]layout.Key {
		var ks [layout.N]layout.Key
		for i := range ks {
			ks[i] = layout.Key{Face: face.Key{Kind: face.Blank}}
		}
		if in.View.Name == "home" {
			ks[0] = layout.Key{Face: face.Key{Kind: face.Chat, Name: "billing-api", State: "YOUR TURN"}, Tap: &layout.Action{Kind: "raise"}, Ident: "chat:s1"}
			ks[8] = layout.Key{Face: face.Key{Kind: face.Count, Name: "9"}, Tap: &layout.Action{Kind: "view", View: "prs"}, Ident: "prs"}
			return ks
		}
		ks[0] = layout.Key{Face: face.Key{Kind: face.Tile, Name: "BACK"}, Tap: &layout.Action{Kind: "back"}, Ident: "back"}
		ks[14] = layout.Key{Face: face.Key{Kind: face.Tile, Name: "NEXT", State: fmt.Sprintf("PAGE %d", in.View.Page+1)},
			Tap: &layout.Action{Kind: "page", Page: in.View.Page + 1}, Ident: "page:" + in.View.Name + ":next"}
		return ks
	}
	g.r.mu.Unlock()
	g.wait(2 * time.Second)
	return g
}

// After a page goes home on its own, a press meant for the page (BACK, a second later) must not raise the chat that
// now sits there and grey it as seen; the key says the deck is on home (audit 2026-12-08).
func TestAPressJustAfterThePageWentHomeDoesNothing(t *testing.T) {
	g := pagesRig(t)
	g.tap(8)
	g.wait(200 * time.Millisecond)
	if v := g.viewNow(); v.Name != "prs" {
		t.Fatalf("view %q, want prs", v.Name)
	}
	for waited := time.Duration(0); g.viewNow().Name != "home"; waited += 100 * time.Millisecond { // reading the list
		if waited > layout.ViewTimeout+5*time.Second {
			t.Fatalf("the page did not go home on its own")
		}
		g.wait(100 * time.Millisecond)
	}
	g.wait(time.Second)
	g.tap(0)
	g.expect("")
	g.wait(100 * time.Millisecond)
	if f := g.face(0); f.Name != "ON HOME" {
		t.Fatalf("the dropped press shows %q, want ON HOME", f.Name)
	}
	g.wait(2 * time.Second)
	g.tap(0)
	g.expect("raise hold=false")
}

// Two quick taps on NEXT move two parts of the list: NEXT keeps one ident, so the guard after a key changes does not
// drop the second tap (audit 2026-12-08).
func TestTwoQuickTapsOnNextMoveTwoParts(t *testing.T) {
	g := pagesRig(t)
	g.tap(8)
	g.wait(time.Second) // the page is read before NEXT
	g.tap(14)
	g.wait(150 * time.Millisecond)
	g.tap(14)
	g.wait(200 * time.Millisecond)
	if p := g.viewNow().Page; p != 2 {
		t.Fatalf("two quick NEXT taps: part %d, want 2", p)
	}
}

// A page that stays (a dashboard, a timer, the gallery) is still on show long after the last press; a press leaves it
// as any other (customization review, S4).
func TestAPageThatStaysDoesNotGoHome(t *testing.T) {
	layout.SetStays("prs", true)
	defer layout.SetStays("prs", false)
	g := pagesRig(t)
	g.tap(8)
	g.wait(3 * layout.ViewTimeout)
	if v := g.viewNow(); v.Name != "prs" {
		t.Fatalf("view %q three minutes on, want prs: it stays", v.Name)
	}
	g.tap(0)
	g.wait(200 * time.Millisecond)
	if v := g.viewNow(); v.Name != "home" {
		t.Fatalf("BACK left it on %q", v.Name)
	}
}

// A page that stays goes home in a call, a minute after the last press, as any page does: muting is one press from home.
func TestAPageThatStaysGoesHomeInACall(t *testing.T) {
	layout.SetStays("prs", true)
	defer layout.SetStays("prs", false)
	g := pagesRig(t)
	g.r.mu.Lock()
	g.r.cfg.Apps = func() apps.State { return apps.State{Call: apps.Call{App: "zoom"}} }
	g.r.mu.Unlock()
	g.tap(8)
	g.wait(3 * layout.ViewTimeout)
	if v := g.viewNow(); v.Name != "home" {
		t.Fatalf("view %q three minutes into a call, want home", v.Name)
	}
}
