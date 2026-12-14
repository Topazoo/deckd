// Package model holds safe display metadata from already-loaded Codex threads.
package model

import (
	"regexp"
	"time"
)

var threadID = regexp.MustCompile(`(?i)^[a-f0-9]{8}(-[a-f0-9]{4}){3}-[a-f0-9]{12}$`)

func ValidID(id string) bool { return threadID.MatchString(id) }

type Thread struct{ ID, Project, Reason string }
type Snapshot struct {
	Threads []Thread
	Status  string
	At      time.Time
}

func (s Snapshot) Current(now time.Time) bool {
	return !s.At.IsZero() && !s.At.After(now) && now.Sub(s.At) <= 30*time.Second && (s.Status == "" || s.Status == "Partial")
}
