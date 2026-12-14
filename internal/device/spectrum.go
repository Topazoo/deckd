package device

import (
	"maps"
	"time"

	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/layout"
	"github.com/topazoo/deckd/internal/spectrum"
)

// SpectrumInput starts and stops asynchronously. Snapshot reads only a small
// in-memory result. The app supplies no input to previews, including live ones.
type SpectrumInput interface {
	Start()
	Stop()
	Snapshot() spectrum.Snapshot
}

func (r *Runtime) layoutInterval() time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.spectrumOwner != "" {
		return 200 * time.Millisecond // device name and numeric readouts
	}
	return time.Second
}

// Called under r.mu. A lock, call or disappearing page also cancels a hold
// in progress, even if the interruption ends before the user lifts a finger.
func (r *Runtime) stopSpectrum() {
	if r.cfg.Spectrum == nil {
		return
	}
	if r.spectrumOwner != "" {
		r.cfg.Spectrum.Stop()
		r.spectrumOwner = ""
	}
	for _, p := range r.press {
		if p != nil && p.armed && !p.fired && p.key.Hold != nil && p.key.Hold.Kind == "spectrum" {
			p.armed, p.stop = false, "CANCELLED"
		}
	}
}

func (r *Runtime) spectrumAllowed() bool {
	return r.cfg.Spectrum != nil && r.cfg.Cfg != nil && r.cfg.Cfg.Console && r.view.Name == "consolespectrum" &&
		!r.away && !r.quiet && !r.locked && len(r.ctxAt) != 0
}

func (r *Runtime) spectrumAction(i int, key layout.Key, a *layout.Action) {
	call := r.cfg.Apps != nil && layout.InCall(layout.Input{Apps: r.cfg.Apps()})
	r.mu.Lock()
	defer r.mu.Unlock()
	if a.Text == "stop" || call || !r.spectrumAllowed() {
		r.stopSpectrum()
		r.Kick()
		return
	}
	p := r.press[i]
	if a.Text != "start" || a != key.Hold || key.HoldMs < int(layout.DoHold.Milliseconds()) ||
		p == nil || !p.armed || !p.fired || p.key.Hold != a || r.keys[i].Ident != key.Ident ||
		r.spectrumOwner != "" || r.awayNow(r.cfg.Now()) {
		return
	}
	r.spectrumOwner = p.ctx
	r.cfg.Spectrum.Start()
	r.Kick()
}

// Feed only the meter page, without modifying the extension sources' map.
func (r *Runtime) spectrumInput(in *layout.Input) {
	if in.View.Name != "consolespectrum" {
		if r.spectrumOwner != "" {
			r.stopSpectrum()
		}
		return
	}
	s := spectrum.Snapshot{Status: "Preview", DB: spectrum.FloorDB, Peak: spectrum.FloorDB}
	switch {
	case !r.spectrumAllowed():
		r.stopSpectrum()
	case layout.InCall(*in):
		r.stopSpectrum()
		s.Status = "In call"
	default:
		s = r.cfg.Spectrum.Snapshot()
		if !s.Starting && !s.Active {
			r.spectrumOwner = ""
		}
	}
	in.Ext = maps.Clone(in.Ext)
	if in.Ext == nil {
		in.Ext = map[string]any{}
	}
	in.Ext["spectrum"] = s
}

// One snapshot per animation frame across all tiles. No hardware, OS or layout
// reads run on the animation clock.
func (r *Runtime) spectrumLevels() {
	if !r.spectrumAllowed() {
		r.stopSpectrum()
		return
	}
	s := r.cfg.Spectrum.Snapshot()
	if !s.Active || len(s.Levels) != spectrum.Bands {
		return
	}
	for i := range r.keys {
		if f := &r.keys[i].Face; f.Kind == face.Levels && f.Anim == "spectrum" {
			f.Levels = s.Levels
		}
	}
}
