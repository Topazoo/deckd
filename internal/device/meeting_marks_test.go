package device

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/layout"
)

func meetingMarkRig(t *testing.T) (*rig, *apps.State) {
	t.Helper()
	g := newRig(t)
	state := &apps.State{Call: apps.Call{App: "zoom", Joined: true, Since: g.now.Add(-time.Minute)}}
	g.r.cfg.Cfg = &config.Config{Console: true}
	g.r.cfg.Layout = layout.Layout
	g.r.cfg.Apps = func() apps.State { return *state }
	g.r.view = layout.View{Name: "consolemeeting", Entered: g.now}
	g.wait(2 * time.Second)
	return g, state
}

func TestMeetingMarkUsesDownTimestampAndCopyIsExplicit(t *testing.T) {
	g, _ := meetingMarkRig(t)
	var performed []layout.Action
	g.r.cfg.Perform = func(_ context.Context, a layout.Action, _ bool) Outcome {
		performed = append(performed, a)
		return Outcome{OK: true, Word: "COPIED"}
	}
	g.down(7)
	g.wait(1600 * time.Millisecond)
	g.up(7)
	g.r.Frame()
	g.r.Settle()
	if len(performed) != 0 || g.r.View().Name != "consolemeeting" || g.face(7).Flash != "MARKED" {
		t.Fatal("local mark lost feedback, left the meeting or dispatched an action")
	}
	g.wait(time.Second)
	if g.face(7).State != "1 marked" {
		t.Fatal("missing marker count")
	}
	g.tap(9)
	g.r.Settle()
	if len(performed) != 1 || performed[0].Kind != "copy" || !strings.Contains(performed[0].Text, "00:01:02") {
		t.Fatalf("expected one explicit copy with key down time, got %+v", performed)
	}
}

func TestMeetingMarkAndCopyCannotCrossTargetsAtRelease(t *testing.T) {
	for _, i := range []int{7, 8, 9} {
		g, state := meetingMarkRig(t)
		g.tap(7)
		g.wait(2 * time.Second)
		g.down(i)
		state.Call.Since = g.now // no frame between target change and release
		g.up(i)
		g.r.Settle()
		g.r.Frame()
		if len(g.ran) != 0 || g.r.keys[9].Tap != nil || g.r.keys[7].Face.State != "Tap to mark" || g.r.keys[8].Face.State != "Tap to mark" {
			t.Fatalf("key %d copied or marked a different meeting", i)
		}
	}
}
