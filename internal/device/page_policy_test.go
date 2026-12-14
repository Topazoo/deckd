package device

import (
	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/easel"
	"github.com/topazoo/deckd/internal/layout"
	"testing"
)

func TestRegisteredPageUsesTheSameCallTransition(t *testing.T) {
	g := deckRig(t)
	page := "metrics:focus"
	layout.SetPagePolicy(page, layout.PagePolicy{YieldToCall: true})
	t.Cleanup(func() { layout.SetPagePolicy(page, layout.PagePolicy{}) })
	g.r.view = layout.View{Name: page, Entered: g.now}
	g.r.Frame()
	g.down(14)
	c := easelJoin(g, "meet")
	g.r.Frame()
	easelWantView(g, "consolemeeting")
	easelWantControls(g, c)
	g.up(14)
	g.r.Settle()
	if len(g.ran) > 0 {
		t.Fatal("stale key activated an action")
	}
	g.r.act(0, layout.Key{}, &layout.Action{Kind: "view", View: page})
	easelWantView(g, "consolemeeting")
	easelTap(g, 0)
	easelWantView(g, "home")
	// A page that happens to have a similar prefix must never inherit
	// another page's input, privacy or call policy.
	other := "consoleeasel-tools:detail"
	g.r.act(0, layout.Key{}, &layout.Action{Kind: "view", View: other})
	g.r.Frame()
	easelWantView(g, other)
	if p := layout.Policy(other); p.Private || p.Easel || p.YieldToCall {
		t.Fatal("accidental prefix match")
	}
}

func TestEaselWithoutConsoleAndDisposition(t *testing.T) {
	g := deckRig(t)
	g.r.cfg.Cfg.Console = false
	if s := g.r.Easel(reqBoard()); s.OK || s.Ready || s.Disposition != "unavailable" {
		t.Fatal("should be opt-in", s)
	}
	g.r.cfg.Cfg.Easel = true
	g.r.cfg.Cfg.Grid[0][0] = "easel"
	g.r.Frame()
	if k := g.r.keys[0]; k.Tap == nil || k.Tap.View != "consoleeasels" {
		t.Fatal("library tile missing", k.Ident)
	}
	q := reqBoard()
	g.r.view = layout.View{Name: "more", Entered: g.now}
	if s := g.r.Easel(q); s.Disposition != "waiting_for_home" {
		t.Fatal(s)
	}
	g.r.view = layout.View{Name: "home", Entered: g.now}
	g.r.Frame()
	status := easel.Request{Op: "status", ID: q.Board.ID, Source: q.Source}
	if s := g.r.Easel(status); s.Disposition != "visible" || !g.r.keys[2].Face.Console {
		t.Fatal(s)
	}
	easelTap(g, 0)
	if s := g.r.Easel(status); s.Disposition != "dismissed" {
		t.Fatal(s)
	}
	g.r.cfg.Apps = func() apps.State { return apps.State{Call: apps.Call{App: "zoom", Joined: true}} }
	q.Source = "ChatGPT"
	if s := g.r.Easel(q); s.Disposition != "library_only" || s.Visible {
		t.Fatal(s)
	}
}
