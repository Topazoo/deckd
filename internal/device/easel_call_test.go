package device

import (
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/easel"
	"github.com/topazoo/deckd/internal/layout"
)

func TestEaselCallReturnsToPreferredHome(t *testing.T) {
	g := deckRig(t)
	g.r.cfg.Memory.ReducedHome = true
	q := reqBoard()
	if s := g.r.Easel(q); !s.Visible {
		t.Fatal(s)
	}
	g.r.Frame()
	// Join after a long period with no keyboard or deck activity. A prior
	// face cannot tell us the user is now in a call.
	call := easelJoin(g, "meet")
	g.idle = AwayAfter + time.Minute
	easelFrameAfter(g, g.idle)
	g.r.checkIdle()
	g.r.Frame()
	easelWantView(g, "consolemeeting")
	easelWantControls(g, call)
	if g.face(14).Away {
		t.Fatal("the active call went to sleep")
	}
	easelTap(g, 0)
	easelWantView(g, "home")
	easelWantControls(g, call)
	if k := g.r.keys[7]; k.Tap == nil || k.Tap.View != "consolemeeting" {
		t.Fatal("Reduced Home lost its meeting shortcut")
	}
	easelTap(g, 7)
	easelWantView(g, "consolemeeting")
	easelTap(g, 0)
	g.r.cfg.Apps = nil
	g.r.Frame()
	easelWantView(g, "home")
	if !g.r.cfg.Memory.ReducedHome || g.r.keys[7].Face.Icon != "skyline" {
		t.Fatal("call changed the saved Home layout")
	}
	// A retry after hangup cannot take focus. A new drawing still can.
	easelDefer(g, q)
	q.Source = "ChatGPT"
	if r := g.r.Easel(q); !r.Visible {
		t.Fatal("a new post-call drawing did not open", r)
	}
}

func TestEaselCallToolsAndAmbiguousTargets(t *testing.T) {
	g := deckRig(t)
	g.r.cfg.Apps = func() apps.State { return apps.State{Call: apps.MultipleCalls()} }
	g.r.Frame()
	q := reqBoard()
	easelDefer(g, q)
	easelTap(g, 9)
	easelWantView(g, "consolesystem")
	found := false
	for i, k := range g.r.keys {
		if k.Ident != "easel:after-call" {
			continue
		}
		found = true
		if k.Face.State != "After call" || !strings.Contains(k.Face.Name, "1") || k.Tap != nil || k.Hold != nil {
			t.Fatal("missing library count or stale action on the delayed library key")
		}
		easelTap(g, i)
		easelWantView(g, "consolesystem")
	}
	if !found {
		t.Fatal("Tools should explain when the queued board is available")
	}
	g.r.cfg.Apps = nil
	g.r.Frame()
	for i, k := range g.r.keys {
		if k.Tap != nil && k.Tap.View == "consoleeasels" {
			easelTap(g, i)
			easelWantView(g, "consoleeasels")
			easelTap(g, 5)
			easelWantBoard(g, q)
			return
		}
	}
	t.Fatal("library unavailable after hangup")
}

func TestEaselCallLobbyAndSnapshot(t *testing.T) {
	g := deckRig(t)
	g.r.cfg.Apps = func() apps.State { return apps.State{Call: apps.Call{App: "meet"}} }
	q := reqBoard()
	if s := g.r.Easel(q); !s.Visible {
		t.Fatal("lobby without an active call suppressed a drawing", s)
	}
	g.r.Frame()
	reads := 0
	joined := apps.Call{App: "teams", Joined: true, Mic: "on", Cam: "off", Since: g.now}
	g.r.cfg.Apps = func() apps.State {
		reads++
		if reads == 1 {
			return apps.State{Call: joined}
		}
		return apps.State{}
	}
	g.r.Frame()
	easelWantControls(g, joined)
	if reads != 1 {
		t.Fatalf("used %d app snapshots in a single frame", reads)
	}
}

func easelJoin(g *rig, provider string) apps.Call {
	call := apps.Call{App: provider, Joined: true, Since: g.now, Mic: "on", Cam: "off", Share: "on", Hand: "down", Leave: true}
	g.r.cfg.Apps = func() apps.State { return apps.State{Call: call} }
	return call
}

// Check the actual faces sent to the device as well as their actions. A stale
// face under a finger can hide a live call control even after the view changes.
func easelWantControls(g *rig, call apps.Call) {
	g.t.Helper()
	for i, control := range []string{"cam", "mic"} {
		k := g.r.keys[13+i]
		if a := k.Tap; a == nil || a.Kind != "call" || a.ID != call.ID() || a.Text != control || k.Hold != nil || k.DoubleTap != nil {
			g.t.Fatalf("missing %s on %s: %+v", control, g.r.View().Name, k.Tap)
		}
		if f := g.face(13 + i); f.Name != k.Face.Name || f.State != k.Face.State {
			g.t.Fatalf("stale %s face %q %q, want %q %q", control, f.Name, f.State, k.Face.Name, k.Face.State)
		}
	}
}

func TestEaselCallKeepsControlsAcrossUpdates(t *testing.T) {
	for _, page := range []string{"full", "reduced", "meeting"} {
		t.Run(page, func(t *testing.T) {
			g := deckRig(t)
			g.r.cfg.Memory.ReducedHome = page == "reduced"
			call := easelJoin(g, map[string]string{"full": "meet", "reduced": "teams", "meeting": "zoom"}[page])
			g.r.Frame()
			if page == "meeting" {
				easelTap(g, 6)
				easelWantView(g, "consolemeeting")
			}
			before := g.r.View().Name
			q := reqBoard()
			easelDefer(g, q)
			easelFrameAfter(g, layout.TapGuard+Frame)
			easelWantControls(g, call)
			g.down(14)
			state := "done"
			easelDefer(g, easel.Request{Op: "patch", Source: q.Source, ID: q.Board.ID, Patch: &easel.Patch{
				Revision: 1, Path: []string{"ci"}, State: &state,
			}})
			g.r.Frame()
			g.up(14)
			g.r.Settle()
			if len(g.ran) != 1 || g.ran[0] != "call hold=false" {
				t.Fatalf("update swallowed or duplicated mute: %q", g.ran)
			}
			easelWantView(g, before)
			g.r.cfg.Apps = nil
			easelFrameAfter(g, layout.ViewTimeout+Frame)
			easelWantView(g, "home")
			if st := g.r.Easel(easel.Request{Op: "status", Source: q.Source, ID: q.Board.ID}); st.Revision != 2 || !st.Queued || st.Visible {
				t.Fatal("expected the latest revision in the library after hangup", st)
			}
		})
	}
}

func TestEaselCallStartsOnEasel(t *testing.T) {
	for _, page := range []string{"pinned", "context", "library", "examples"} {
		t.Run(page, func(t *testing.T) {
			g := deckRig(t)
			q := reqBoard()
			if st := g.r.Easel(q); !st.Visible {
				t.Fatal(st)
			}
			g.r.Frame()
			easelFrameAfter(g, layout.TapGuard+Frame)
			switch page {
			case "pinned":
				easelTap(g, 4)
				if g.r.boards.Pinned == "" {
					t.Fatal("pin did not take")
				}
			case "context":
				easelTap(g, 2)
				easelWantView(g, "consoleeaselinfo")
			case "library", "examples":
				easelTap(g, 3)
				easelWantView(g, "consoleeasels")
				if page == "examples" {
					easelTap(g, 13)
					easelWantView(g, "consoleexamples")
				}
			}
			call := easelJoin(g, "meet")
			g.r.Frame()
			easelWantView(g, "consolemeeting")
			easelWantControls(g, call)
			easelFrameAfter(g, layout.TapGuard+Frame)
			g.tap(14)
			g.r.Settle()
			if len(g.ran) != 1 || g.ran[0] != "call hold=false" {
				t.Errorf("first mute on the visible controls was lost: %q", g.ran)
			}
			g.r.cfg.Apps = nil
			easelFrameAfter(g, layout.ViewTimeout+Frame)
			easelWantView(g, "home")
		})
	}
}

func TestEaselCallBetweenFrames(t *testing.T) {
	g := deckRig(t)
	q := reqBoard()
	if st := g.r.Easel(q); !st.Visible {
		t.Fatal(st)
	}
	g.r.Frame()
	for i, k := range g.r.keys {
		if k.Tap != nil && strings.HasSuffix(k.Tap.ID, "/ci") {
			easelTap(g, i)
			break
		}
	}
	status := easel.Request{Op: "status", Source: q.Source, ID: q.Board.ID}
	if s := g.r.Easel(status); !s.Visible || strings.Join(s.Selection, "/") != "ci" {
		t.Fatal("expected a selected branch before the call", s)
	}

	// The provider knows we're in a call before the next device frame.
	// A hook, a retry and a revision must all agree the board is hidden.
	call := easelJoin(g, "zoom")
	check := func(r easel.Request, revision int) {
		t.Helper()
		s := g.r.Easel(r)
		if !s.OK || !s.Ready || s.Visible || len(s.Selection) > 0 || s.Reason != "meeting has priority" {
			t.Fatalf("%s during call returned %+v", r.Op, s)
		}
		if s.Revision != revision || revision > 0 && !s.Queued {
			t.Fatalf("%s during call expected revision %d, got %+v", r.Op, revision, s)
		}
	}
	check(easel.Request{Op: "status", Source: q.Source}, 0)
	check(status, 1)
	check(q, 1)
	state := "done"
	check(easel.Request{Op: "patch", Source: q.Source, ID: q.Board.ID, Patch: &easel.Patch{
		Revision: 1, Path: []string{"ci"}, State: &state,
	}}, 2)
	g.r.Frame()
	easelWantView(g, "consolemeeting")
	easelWantControls(g, call)
	check(status, 2)
}

func TestEaselCallCancelsOldPress(t *testing.T) {
	for _, key := range []int{3, 14} {
		t.Run(map[int]string{3: "boards", 14: "mic position"}[key], func(t *testing.T) {
			g := deckRig(t)
			if st := g.r.Easel(reqBoard()); !st.Visible {
				t.Fatal(st)
			}
			g.r.Frame()
			easelFrameAfter(g, layout.TapGuard+Frame)
			g.down(key)
			call := easelJoin(g, "teams")
			g.r.Frame()
			easelWantControls(g, call)
			g.up(key)
			g.r.Frame()
			g.r.Settle()
			easelWantControls(g, call)
			if len(g.ran) != 0 {
				t.Fatalf("release from an old drawing fired %q", g.ran)
			}
		})
	}
}
