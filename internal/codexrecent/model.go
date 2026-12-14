// Package codexrecent reads editor-thread metadata from the local Codex index.
package codexrecent

import "time"

const ExtKey = "codexRecent"

type Thread struct {
	ID, Project, Name string
	At                time.Time
}

type Snapshot struct {
	At     time.Time
	Rows   []Thread
	Status string
}

func (s Snapshot) Current(now time.Time) bool {
	return (s.Status == "Ready" || s.Status == "") && !s.At.IsZero() && !s.At.After(now) && now.Sub(s.At) <= 90*time.Second
}
