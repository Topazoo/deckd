// Package model contains only the numeric quota facts exposed to the renderer.
package model

import (
	"math"
	"time"
)

const FreshFor = 20 * time.Minute

type Window struct {
	Used     float64
	ResetsAt time.Time
}
type Snapshot struct {
	Enabled bool
	At      time.Time // timestamp of the account report, independent of when the local reader opened it
	Five    *Window
	Week    *Window
	Status  string // checking, ready, partial, unavailable, disabled
	Origin  string // fixed source description; never a filename, account identifier or chat title
}

// WindowState classifies a reported percentage. A reset is a boundary, never proof of a new percentage.
func (s Snapshot) WindowState(w *Window, now time.Time) string {
	if !s.Enabled || w == nil || s.At.IsZero() || s.At.After(now) || math.IsNaN(w.Used) || math.IsInf(w.Used, 0) || w.Used < 0 || w.Used > 100 {
		return "unknown"
	}
	if !w.ResetsAt.IsZero() && !w.ResetsAt.After(now) {
		return "expired"
	}
	if s.Status != "ready" || w.ResetsAt.IsZero() || now.Sub(s.At) > FreshFor {
		return "last-known"
	}
	return "current"
}
