package device

import (
	"math"
	"time"

	"github.com/topazoo/deckd/internal/face"
)

// A gauge on the deck eases from one value to the next, however seldom its values come, and a Levels key that asks
// for peaks has them held and falling here (note 172: an extension that sends ten updates a second still moves
// smoothly). The runtime keeps what each key's gauge shows, by ident, and draws it as moving (AnimGlide) until it
// has caught up.

const (
	glideGauge  = 110 * time.Millisecond // a Meter's, a Dial's or a ring's time constant: most of the way in three of these
	glideLevels = 40 * time.Millisecond  // a Levels bar's: quicker, so an equalizer keeps the beat
	peakHold    = 450 * time.Millisecond // how long a peak stays put after a bar pushes it up
	peakFall    = 0.9                    // then how fast it falls: a share of the full height a second
	caughtUp    = 0.002                  // close enough to the value to stop moving, as a share of the full height
)

// gaugeShown is what a key's gauge shows now.
type gaugeShown struct {
	at     time.Time
	share  float64     // a Meter's or a Dial's Pct, or a Tile's Progress, from 0 to 1
	rows   []float64   // a Meter's rows, from 0 to 1
	levels []float64   // a Levels key's bars
	peaks  []float64   // and their peaks, when it holds them
	held   []time.Time // when each peak was last pushed up
}

// glide sets what key ident's gauge in f shows at now, easing from what it showed toward what f says, and marks f as
// moving while it has not caught up. A key on an away deck, or one with no gauge, shows its values as they are.
// Called with mu held.
func (r *Runtime) glide(ident string, f face.Key, now time.Time) face.Key {
	share, has := gaugeTarget(f)
	rows := f.Kind == face.Meter && len(f.Bars) > 0 && !f.Loading
	if ident == "" || f.Away || (!has && f.Kind != face.Levels && !rows) {
		delete(r.gauges, ident)
		return f
	}
	g, seen := r.gauges[ident]
	if !seen { // a gauge first seen shows its value at once: a page that opens does not fill up from nothing
		g = &gaugeShown{at: now, share: share, levels: append([]float64(nil), f.Levels...)}
		for _, b := range f.Bars {
			g.rows = append(g.rows, float64(b.Pct)/100)
		}
		r.gauges[ident] = g
	}
	dt := max(now.Sub(g.at).Seconds(), 0)
	g.at = now
	moving := false
	ease := func(shown, target float64, tau time.Duration) float64 {
		v := shown + (target-shown)*(1-math.Exp(-dt/tau.Seconds()))
		if math.Abs(target-v) < caughtUp {
			return target
		}
		moving = true
		return v
	}
	switch {
	case f.Kind == face.Levels:
		f.Levels, f.Peaks = r.glideLevels(g, f, now, dt, ease, &moving), nil
		if f.HoldPeaks {
			f.Peaks = append([]float64(nil), g.peaks...)
		}
	case rows: // each row eases as the meter's own bar does (review of PR 62: rows jumped)
		for len(g.rows) < len(f.Bars) {
			g.rows = append(g.rows, float64(f.Bars[len(g.rows)].Pct)/100)
		}
		g.rows = g.rows[:len(f.Bars)]
		bars := append([]face.Bar(nil), f.Bars...)
		for i := range bars {
			g.rows[i] = ease(g.rows[i], float64(bars[i].Pct)/100, glideGauge)
			bars[i].Pct = int(math.Round(g.rows[i] * 100))
		}
		f.Bars = bars
	case f.Kind == face.Tile:
		g.share = ease(g.share, share, glideGauge)
		v := g.share
		f.Progress = &v
	default:
		g.share = ease(g.share, share, glideGauge)
		v := int(math.Round(g.share * 100))
		f.Pct = &v
	}
	if moving && f.Anim == "" {
		f.Anim = face.AnimGlide
	}
	return f
}

// glideLevels eases each bar of g toward f's, and keeps its peak: pushed up by the bar, held peakHold, then falling at
// peakFall until it meets the bar again.
func (r *Runtime) glideLevels(g *gaugeShown, f face.Key, now time.Time, dt float64, ease func(shown, target float64, tau time.Duration) float64, moving *bool) []float64 {
	for len(g.levels) < len(f.Levels) { // a bar that is new starts where it is
		g.levels = append(g.levels, f.Levels[len(g.levels)])
	}
	g.levels = g.levels[:len(f.Levels)]
	for len(g.peaks) < len(g.levels) {
		g.peaks, g.held = append(g.peaks, g.levels[len(g.peaks)]), append(g.held, now)
	}
	g.peaks, g.held = g.peaks[:len(g.levels)], g.held[:len(g.levels)]
	for i, target := range f.Levels {
		g.levels[i] = ease(g.levels[i], finite(target), glideLevels)
		if !f.HoldPeaks {
			continue
		}
		switch v := g.levels[i]; {
		case v >= g.peaks[i]:
			g.peaks[i], g.held[i] = v, now
		case now.Sub(g.held[i]) >= peakHold:
			g.peaks[i] = max(v, g.peaks[i]-peakFall*dt)
		}
		if g.peaks[i]-g.levels[i] >= caughtUp {
			*moving = true // a peak still above its bar is still to fall
		}
	}
	return append([]float64(nil), g.levels...)
}

// gaugeTarget is the value a key's gauge says, from 0 to 1: a Meter's or a Dial's Pct, a Tile's Progress; false for
// a key with none, or one Loading (its stretch slides instead).
func gaugeTarget(f face.Key) (float64, bool) {
	switch {
	case f.Loading:
		return 0, false
	case (f.Kind == face.Meter || f.Kind == face.Dial) && f.Pct != nil && len(f.Bars) == 0:
		return float64(*f.Pct) / 100, true
	case f.Kind == face.Tile && f.Progress != nil:
		return finite(*f.Progress), true
	}
	return 0, false
}

// finite is v, or 0 when it is not a number: a NaN eased stays NaN, and a face holding one cannot be told from the
// next, so its key would never be sent again (review of PR 62).
func finite(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

// dropGauges forgets the gauges of keys no longer on the deck. Called with mu held.
func (r *Runtime) dropGauges() {
	if len(r.gauges) == 0 {
		return
	}
	on := make(map[string]bool, len(r.keys))
	for _, k := range r.keys {
		on[k.Ident] = true
	}
	for id := range r.gauges {
		if !on[id] {
			delete(r.gauges, id)
		}
	}
}
