package device

import (
	"fmt"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/easel"
	"github.com/topazoo/deckd/internal/layout"
)

// Advance the fake clock by exactly d and inspect the first frame. Waiting
// several frames would miss a flash of Home on the way out of a menu.
func easelFrameAfter(g *rig, d time.Duration) {
	g.mu.Lock()
	g.now = g.now.Add(d)
	g.mu.Unlock()
	g.r.Frame()
}

func easelTap(g *rig, key int) {
	g.tap(key)
	g.r.Frame()
}

func easelWantView(g *rig, name string) {
	g.t.Helper()
	if v := g.r.View(); v.Name != name {
		g.t.Fatalf("got view %+v, want %s", v, name)
	}
}

func easelWantBoard(g *rig, q easel.Request) {
	g.t.Helper()
	easelWantView(g, "consoleeasel")
	s := g.r.Easel(easel.Request{Op: "status", Source: q.Source, ID: q.Board.ID})
	if !s.Visible || s.Queued || !s.OK || g.face(1).Name != q.Board.Title {
		g.t.Fatalf("want %s's %q on the keys, got %q, status %+v", q.Source, q.Board.Title, g.face(1).Name, s)
	}
}

func easelDefer(g *rig, q easel.Request) {
	g.t.Helper()
	if s := g.r.Easel(q); !s.OK || !s.Queued || s.Visible {
		g.t.Fatalf("drawing should wait, got %+v", s)
	}
}

func TestEaselAutoHomeAfterPress(t *testing.T) {
	for _, mode := range []string{"full", "reduced"} {
		t.Run(mode, func(t *testing.T) {
			g := deckRig(t)
			easelTap(g, 9) // Tools
			easelTap(g, 2) // Reduced Home
			if mode == "full" {
				easelTap(g, 7) // center of the landscape restores Full Home
			}
			easelWantView(g, "home")
			if g.r.cfg.Memory.ReducedHome != (mode == "reduced") {
				t.Fatal("Home switch failed")
			}
			q := reqBoard()
			if s := g.r.Easel(q); !s.OK || !s.Visible || s.Queued {
				t.Fatal("release must not impose a cooldown on Home", s)
			}
			g.r.Frame()
			easelWantBoard(g, q)
		})
	}
}

func TestEaselAutoHomeProtectsGestures(t *testing.T) {
	t.Run("finger down", func(t *testing.T) {
		g := deckRig(t)
		easelTap(g, 9)
		easelTap(g, 2)
		g.down(7)
		q := reqBoard()
		easelDefer(g, q)
		easelFrameAfter(g, 2*time.Second)
		easelWantView(g, "home")
		g.up(7)
		g.r.Frame()
		if g.r.cfg.Memory.ReducedHome {
			t.Fatal("drawing swallowed the landscape press")
		}
		easelWantBoard(g, q)
	})
	t.Run("pending tap", func(t *testing.T) {
		g := deckRig(t)
		// Give Tools a second gesture. Its single tap must still open
		// Tools when the double-tap window closes.
		g.r.cfg.Layout = func(in layout.Input) [layout.N]layout.Key {
			k := layout.Layout(in)
			if in.View.Name == "home" {
				k[9].DoubleTap = &layout.Action{Kind: "view", View: "consoleusage"}
			}
			return k
		}
		easelFrameAfter(g, layout.TapGuard+Frame)
		g.tap(9)
		q := reqBoard()
		easelDefer(g, q)
		easelFrameAfter(g, DoubleWait-time.Millisecond)
		easelWantView(g, "home")
		easelFrameAfter(g, time.Millisecond)
		g.r.Frame()
		easelWantView(g, "consolesystem")
		easelTap(g, 0)
		easelWantBoard(g, q)
	})
}

func TestEaselAutoHomeFirstFrame(t *testing.T) {
	for _, exit := range []string{"back", "timeout"} {
		t.Run(exit, func(t *testing.T) {
			g := deckRig(t)
			easelTap(g, 9)
			easelWantView(g, "consolesystem")
			first, last := reqBoard(), reqBoard()
			last.Source, last.Board.Title = "ChatGPT", "Latest plan"
			easelDefer(g, first)
			easelDefer(g, last)
			easelDefer(g, first) // identical retry must not displace the newest work
			easelFrameAfter(g, layout.ViewTimeout-time.Second)
			easelWantView(g, "consolesystem")
			if exit == "timeout" {
				easelFrameAfter(g, time.Second+Frame)
			} else {
				easelTap(g, 0)
			}
			easelWantBoard(g, last)
			easelFrameAfter(g, layout.HomeGuard+Frame)
			easelTap(g, 0)
			easelWantView(g, "home")
		})
	}
}

func TestEaselAutoHomeCancellation(t *testing.T) {
	for _, cause := range []string{"manual", "off", "clear all", "delete", "lock", "disconnect", "meeting", "stale", "lost purpose"} {
		t.Run(cause, func(t *testing.T) {
			g := deckRig(t)
			easelTap(g, 9)
			easelWantView(g, "consolesystem")
			q := reqBoard()
			easelDefer(g, q)
			g.r.Frame()
			status := func() easel.Response {
				return g.r.Easel(easel.Request{Op: "status", Source: q.Source, ID: q.Board.ID})
			}
			switch cause {
			case "manual", "off", "clear all":
				for i, k := range g.r.keys {
					if k.Tap != nil && k.Tap.View == "consoleeasels" {
						easelTap(g, i)
						break
					}
				}
				easelWantView(g, "consoleeasels")
				easelFrameAfter(g, layout.HoldGuard+Frame)
				if cause == "clear all" {
					g.down(14)
					easelFrameAfter(g, layout.DoHold+Frame)
					g.up(14)
					g.r.Frame()
				} else {
					easelTap(g, map[string]int{"manual": 3, "off": 4}[cause])
					if s := status(); s.Mode != cause {
						t.Fatal("mode switch failed", s)
					}
					easelTap(g, 2) // re-enable Auto before returning Home
				}
				easelTap(g, 0)
			case "delete":
				if s := g.r.Easel(easel.Request{Op: "clear", Source: q.Source, ID: q.Board.ID}); !s.OK {
					t.Fatal(s)
				}
			case "lock":
				// The lock can come and go between two drawing frames.
				g.lock = true
				g.r.checkIdle()
				g.lock = false
				g.r.checkIdle()
			case "disconnect":
				g.r.Handle(Event{Event: "deviceDidDisconnect", Device: "physical"})
				g.r.Handle(connect("physical", 0, 5, 3))
				for i := range layout.N {
					g.r.Handle(appearOn("physical", fmt.Sprintf("ctx%d", i), i))
				}
			case "meeting":
				g.r.cfg.Apps = func() apps.State { return apps.State{Call: apps.Call{App: "meet", Joined: true}} }
				g.r.Frame()
				g.r.cfg.Apps = nil
			case "stale":
				// Keep Tools open by touching its heading during the two minutes.
				for range 3 {
					easelFrameAfter(g, 41*time.Second)
					easelTap(g, 1)
				}
			case "lost purpose":
				q.Board.Purpose = ""
				easelDefer(g, q)
			}
			g.r.Frame()
			easelWantView(g, "consolesystem")
			s := status()
			deleted := cause == "clear all" || cause == "delete"
			if !s.Ready || s.Mode != "auto" || (s.Revision == 0) != deleted {
				t.Fatal("unexpected board or deck state before returning Home", s)
			}
			easelTap(g, 0)
			easelWantView(g, "home")
			easelFrameAfter(g, 3*time.Second)
			easelWantView(g, "home")
		})
	}
}

func TestEaselAutoHomeRespectsBack(t *testing.T) {
	g := deckRig(t)
	active, other := reqBoard(), reqBoard()
	other.Source = "ChatGPT"
	if s := g.r.Easel(active); !s.Visible {
		t.Fatal(s)
	}
	g.r.Frame()
	easelDefer(g, other)
	easelFrameAfter(g, 3*time.Second)
	easelWantBoard(g, active)
	easelTap(g, 0)
	easelWantView(g, "home")
	active.Board.Title = "Revised plan"
	easelDefer(g, active)
	easelFrameAfter(g, 3*time.Second)
	easelWantView(g, "home")
}

func TestEaselAutoHomeNewTopicAndDenseBoard(t *testing.T) {
	g := deckRig(t)
	q := reqBoard()
	if st := g.r.Easel(q); !st.Visible {
		t.Fatal(st)
	}
	g.r.Frame()
	easelTap(g, 0)
	easelWantView(g, "home")
	q.Board.Title = "New heading"
	q.Board.Purpose = "Which of the same steps remain?"
	easelDefer(g, q)
	g.r.Frame()
	easelWantView(g, "home")
	next := easel.Board{ID: q.Board.ID, Title: "Request path", Purpose: "Where are requests delayed?", Kind: "system"}
	for _, name := range []string{"Browser", "Web", "API", "Gate", "Queue", "Worker", "Store"} {
		next.Nodes = append(next.Nodes, easel.Node{Label: name})
	}
	q.Board = &next
	if st := g.r.Easel(q); !st.Visible || st.Queued || st.Advice == "" {
		t.Fatalf("new drawing should show with advice: %+v", st)
	}
	g.r.Frame()
	easelWantBoard(g, q)
}

func TestEaselAutoHomeQueuedEdits(t *testing.T) {
	g := deckRig(t)
	easelTap(g, 9)
	q := reqBoard()
	easelDefer(g, q)
	state := "done"
	s := g.r.Easel(easel.Request{Op: "patch", Source: q.Source, ID: q.Board.ID, Patch: &easel.Patch{Revision: 1, Path: []string{"ci"}, State: &state}})
	if !s.Queued || s.Reason != "waiting for Home" || s.Revision != 2 {
		t.Fatal(s)
	}
	easelTap(g, 0)
	easelWantBoard(g, q)
	if st := g.r.Easel(easel.Request{Op: "status", Source: q.Source, ID: q.Board.ID}); st.Revision != 2 || !st.Visible {
		t.Fatal(st)
	}
}
