package device

import (
	"context"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/layout"
	"github.com/topazoo/deckd/internal/spectrum"
)

type fakeSpectrum struct {
	starts, stops int
	s             spectrum.Snapshot
}

func (m *fakeSpectrum) Start() {
	m.starts++
	m.s = spectrum.Snapshot{Starting: true, Status: "Allow mic"}
}
func (m *fakeSpectrum) Stop() {
	m.stops++
	m.s = spectrum.Snapshot{Status: "Off"}
}
func (m *fakeSpectrum) Snapshot() spectrum.Snapshot { return m.s }

func meterRig(t *testing.T, meter SpectrumInput) *rig {
	t.Helper()
	g := newRig(t)
	g.r.cfg.Cfg = &config.Config{Console: true, FrameRate: 20}
	g.r.cfg.Layout = layout.Layout
	g.r.cfg.Spectrum = meter
	g.r.view = layout.View{Name: "consolespectrum", Entered: g.now}
	g.wait(2 * time.Second)
	return g
}

func TestSpectrumNeedsAnActualHoldAndNeverRunsInPreview(t *testing.T) {
	g := meterRig(t, nil)
	if g.r.keys[4].Hold != nil {
		t.Fatal("preview offered access")
	}
	m := &fakeSpectrum{}
	g = meterRig(t, m)
	k := g.r.keys[4]
	g.r.act(4, k, k.Hold)
	g.down(4)
	g.wait(900 * time.Millisecond)
	g.up(4)
	if m.starts != 0 {
		t.Fatal("fabricated or short hold opened the input")
	}
	g.wait(2 * time.Second)
	g.down(4)
	g.wait(1100 * time.Millisecond)
	g.up(4)
	if m.starts != 1 || !m.s.Starting {
		t.Fatal("valid hold failed to request permission")
	}
	m.s = spectrum.Snapshot{Active: true, Status: "Live", Levels: make([]float64, spectrum.Bands)}
	g.wait(time.Second)
	m.s.Levels = make([]float64, spectrum.Bands)
	m.s.Levels[0] = .7
	g.r.AnimFrame()
	if g.r.keys[5].Face.Levels[0] != .7 || g.r.keys[14].Face.Levels[0] != .7 {
		t.Fatal("animation did not pick up the latest spectrum")
	}
	g.tap(4)
	if m.stops != 1 || m.s.Active {
		t.Fatal("tap did not end active input")
	}
}

func TestSpectrumInterruptionsCancelPendingPermissionWithoutResuming(t *testing.T) {
	for name, interrupt := range map[string]func(*rig){
		"back":         func(g *rig) { g.tap(0) },
		"home":         func(g *rig) { g.r.act(0, layout.Key{}, &layout.Action{Kind: "home"}) },
		"another page": func(g *rig) { g.r.act(0, layout.Key{}, &layout.Action{Kind: "view", View: "chats"}) },
		"locked":       func(g *rig) { g.lock = true; g.r.checkIdle() },
		"away": func(g *rig) {
			g.now = g.now.Add(AwayAfter + time.Second)
			g.idle = AwayAfter + time.Second
			g.r.checkIdle()
			g.r.Frame()
		},
		"call": func(g *rig) {
			g.r.cfg.Apps = func() apps.State { return apps.State{Call: apps.Call{App: "zoom"}} }
			g.r.Frame()
		},
		"hidden":     func(g *rig) { g.r.Handle(Event{Event: "willDisappear", Context: "ctx4"}) },
		"disconnect": func(g *rig) { g.r.Handle(Event{Event: "deviceDidDisconnect"}) },
		"shutdown":   func(g *rig) { ctx, cancel := context.WithCancel(t.Context()); cancel(); g.r.Run(ctx) },
	} {
		t.Run(name, func(t *testing.T) {
			m := &fakeSpectrum{}
			g := meterRig(t, m)
			g.down(4)
			g.wait(1200 * time.Millisecond)
			g.up(4)
			interrupt(g)
			g.lock = false
			g.r.cfg.Apps = nil
			g.wait(time.Second)
			if m.starts != 1 || m.stops != 1 || m.s.Starting || g.r.spectrumOwner != "" {
				t.Fatalf("input survived or resumed after %s: %+v", name, m)
			}
		})
	}
}
