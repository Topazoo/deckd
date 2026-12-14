package device

import (
	"fmt"
	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/easel"
	"github.com/topazoo/deckd/internal/layout"
	"strings"
	"testing"
	"time"
)

func deckRig(t *testing.T) *rig {
	t.Helper()
	g := newRig(t)
	g.r.cfg.Cfg = &config.Config{Console: true, Grid: [][]string{
		{"consoleagents", "consoleclaude", "consolecodex", "consolemacros", "consoleusage"},
		{"consoleslack", "consolemeeting", "consolegithub", "consolebrowsers", "consoletools"},
		{"consoleaws", "consoledocker", "consolefun", "consolecamera", "consolemic"},
	}}
	g.r.cfg.Layout = layout.Layout
	g.r.Handle(connect("physical", 0, 5, 3))
	for i := range layout.N {
		g.r.Handle(appearOn("physical", fmt.Sprintf("ctx%d", i), i))
	}
	g.r.Frame()
	return g
}
func reqBoard() easel.Request {
	b := easel.Examples()[0]
	return easel.Request{Op: "draw", Source: "Claude", Board: &b}
}
func TestEaselAttachLock(t *testing.T) {
	g := newRig(t)
	if st := g.r.Easel(easel.Request{Op: "status", Source: "Local"}); st.Connected || st.Ready {
		t.Fatal("preview impersonation")
	}
	g = deckRig(t)
	q := reqBoard()
	if st := g.r.Easel(q); !st.Ready || !st.Connected || !st.Visible || st.Revision != 1 {
		t.Fatal(st)
	}
	g.lock = true
	g.r.checkIdle()
	g.r.Frame()
	if st := g.r.Easel(q); st.OK || st.Ready || !st.Connected || st.Visible {
		t.Fatal(st)
	}
	g.lock = false
	g.r.checkIdle()
	g.r.Frame()
	g.r.Handle(Event{Event: "willDisappear", Device: "physical", Context: "ctx1"})
	if st := g.r.Easel(q); st.Ready || !st.Connected || st.OK {
		t.Fatal("partial profile", st)
	}
	g.r.Handle(Event{Event: "deviceDidDisconnect", Device: "physical"})
	if st := g.r.Easel(q); st.Connected || st.Ready || st.OK {
		t.Fatal("unplugged", st)
	}
}
func TestEaselWalkAndRevise(t *testing.T) {
	g := deckRig(t)
	q := reqBoard()
	g.r.cfg.Sent = func(i int, b []byte) {
		if len(b) > 0 {
			t.Fatalf("private frame sent to disk mirror %d", i)
		}
	}
	st := g.r.Easel(q)
	if !st.Visible {
		t.Fatal(st)
	}
	g.r.Frame()
	status := easel.Request{Op: "status", Source: q.Source, ID: q.Board.ID}
	open := func(id string) {
		t.Helper()
		for i, k := range g.r.keys {
			if k.Tap != nil && strings.HasSuffix(k.Tap.ID, "/"+id) {
				g.down(i)
				g.up(i)
				g.r.Frame()
				return
			}
		}
		t.Fatal("missing", id, g.r.View())
	}
	open("ci")
	open("test")
	open("race")
	st = g.r.Easel(status)
	if strings.Join(st.Selection, "/") != "ci/test/race" || st.Cursor < 4 {
		t.Fatal(st)
	}
	done := "done"
	patch := easel.Request{Op: "patch", Source: q.Source, ID: q.Board.ID, Patch: &easel.Patch{Revision: 1, Path: st.Selection, State: &done}}
	second := g.r.Easel(patch)
	if second.Revision != 2 || second.Cursor != st.Cursor || !second.Visible || strings.Join(second.Selection, "/") != "ci/test/race" {
		t.Fatal(second)
	}
	if g.r.Easel(patch).OK {
		t.Fatal("stale write accepted")
	}
	g.r.Frame()
	if g.r.keys[1].Face.State != "Done" {
		t.Error("selected leaf did not update", g.r.keys[1].Face)
	}
	another := reqBoard()
	another.Source = "ChatGPT"
	if other := g.r.Easel(another); other.Visible || !other.Queued || len(other.Selection) != 0 {
		t.Fatal(other)
	}
	for _, want := range []string{"ci/test", "ci", ""} {
		g.down(0)
		g.up(0)
		g.r.Frame()
		if got := strings.Join(g.r.Easel(status).Selection, "/"); got != want {
			t.Fatalf("back got %s want %s", got, want)
		}
	}
	g.r.cfg.Sent = nil
	g.down(0)
	g.up(0)
	g.r.Frame()
	g.wait(2 * time.Second)
	if g.r.View().Name != "home" {
		t.Fatal(g.r.View())
	}
	q.Board.Title = "Second look"
	if st := g.r.Easel(q); st.Visible || !st.Queued || st.Reason != "board dismissed" {
		t.Fatal(st)
	}
}
func TestEaselNoInterruption(t *testing.T) {
	g := deckRig(t)
	q := reqBoard()
	q.Board.Purpose = ""
	if st := g.r.Easel(q); !st.OK || !st.Queued || st.Visible {
		t.Fatal("missing purpose", st)
	}
	q = reqBoard()
	g.r.cfg.Apps = func() apps.State { return apps.State{Call: apps.Call{App: "meet", Joined: true}} }
	if st := g.r.Easel(q); st.Visible || !st.Queued {
		t.Fatal("meeting", st)
	}
	g.r.cfg.Apps = nil
	g.r.cfg.Memory.EaselMode = "manual"
	q.Board.Title = "Manual mode"
	if st := g.r.Easel(q); st.Visible || !st.Queued {
		t.Fatal(st)
	}
	g.r.cfg.Memory.EaselMode = "auto"
	g.down(0)
	q.Board.Title = "Finger down"
	if st := g.r.Easel(q); st.Visible || !st.Queued {
		t.Fatal(st)
	}
	g.up(0)
	g.r.cfg.Memory.EaselMode = "off"
	if st := g.r.Easel(q); st.Ready || st.OK {
		t.Fatal("off", st)
	}
}
