package device

import (
	"context"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/layout"
)

func TestSystemMicDuringCall(t *testing.T) {
	for _, reload := range []bool{false, true} {
		g := deckRig(t)
		g.r.cfg.Cfg.CallRow = -1
		state := apps.State{
			Call:   apps.Call{App: "meet", Joined: true, Mic: "on", Cam: "off", Since: g.now.Add(-time.Minute)},
			MacMic: apps.MacMic{InputMute: "on", MuteWritable: true, DeviceID: "test", Known: true, Volume: 8},
		}
		if reload {
			state.Call.Err = apps.ReloadExtension
		}
		g.r.cfg.Apps = func() apps.State { state.MacMic.Observed = g.now; return state }
		sent := make(chan layout.Action, 4)
		g.r.cfg.Perform = func(_ context.Context, a layout.Action, hold bool) Outcome {
			if hold {
				t.Error("unexpected hold")
			}
			sent <- a
			return Outcome{OK: true}
		}
		tap := func(i int) {
			g.wait(time.Second)
			g.down(i)
			g.up(i)
			g.r.Settle()
			g.r.Frame()
		}
		tap(6)
		if g.r.View().Name != "consolemeeting" || len(sent) != 0 {
			t.Fatal("meeting shortcut must only navigate", g.r.View())
		}
		if reload {
			tap(14)
			if len(sent) != 0 {
				t.Fatal("unverified provider caused an action")
			}
		}
		tap(2)
		if len(sent) != 1 {
			t.Fatal("expected one system unmute", len(sent))
		}
		if a := <-sent; a.Kind != "macMic" || a.Text != "on" || a.InputTarget != "test" || a.ID == "no-call" {
			t.Fatalf("wrong mic: %+v", a)
		}
		state.MacMic.InputMute = "off"
		g.wait(time.Second)
		if g.r.keys[2].Face.Name != "Mac mic on" || g.r.View().Name != "consolemeeting" {
			t.Fatal("lost feedback or meeting page")
		}
		if !reload {
			tap(14)
			if len(sent) != 1 {
				t.Fatal("expected only call mute")
			}
			if a := <-sent; a.Kind != "call" || a.Text != "mic" || a.Want != "off" || a.ID != state.Call.ID() {
				t.Fatalf("wrong call target: %+v", a)
			}
		}
	}
}
