package device

import (
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/layout"
)

func TestConsoleMeetingStaysOnScreenAndMicHasOnePurpose(t *testing.T) {
	g, s := meetingMarkRig(t)
	s.Call.Mic = "on"
	g.r.Frame()
	g.mu.Lock()
	g.now = g.now.Add(layout.ViewTimeout + time.Second)
	g.mu.Unlock()
	g.r.Frame()
	if g.r.View().Name != "consolemeeting" {
		t.Fatal("call controls timed out")
	}
	g.down(14)
	g.wait(1500 * time.Millisecond)
	g.up(14)
	g.r.Settle()
	if g.r.View().Name != "consolemeeting" || len(g.ran) != 1 || g.ran[0] != "call hold=false" {
		t.Fatalf("held mic changed purpose %s %q", g.r.View().Name, g.ran)
	}
	s.Call = apps.Call{}
	g.mu.Lock()
	g.now = g.now.Add(layout.ViewTimeout + time.Second)
	g.mu.Unlock()
	g.r.Frame()
	if g.r.View().Name != "home" {
		t.Fatal("meeting never timed out after ending")
	}
}

func TestConsoleWakeFromMacActivity(t *testing.T) {
	g := newRig(t)
	g.r.cfg.Cfg = &config.Config{Console: true}
	g.set(0, chatKey())
	g.idle = AwayAfter + time.Minute
	g.wait(g.idle)
	g.r.checkIdle()
	g.r.Frame()
	if !g.awayNow() {
		t.Fatal("idle deck failed to hide the face")
	}
	g.idle = time.Second
	g.r.checkIdle()
	g.r.Frame()
	if g.awayNow() {
		t.Fatal("keyboard activity left the deck blank")
	}
	g.wait(time.Second)
	g.down(0)
	g.up(0)
	g.expect("raise hold=false")
	g.lock = true
	g.r.checkIdle()
	g.r.Frame()
	if !g.awayNow() {
		t.Fatal("locked screen must hide the face")
	}
	g.down(0)
	g.up(0)
	g.expect("")
}
