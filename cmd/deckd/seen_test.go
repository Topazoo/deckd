package main

import (
	"slices"
	"sync/atomic"
	"testing"
)

// When the deck is seen again (the screen unlocked, or deckd's keys shown), every fast read runs at once; while it
// is not, the reads slow down (audit 2026-12-08, lifecycle 10).
func TestTheDeckSeenAgainReadsAtOnce(t *testing.T) {
	var hub, desk refreshes
	var quiet atomic.Bool
	var logged int
	seen := deckSeen(&quiet, func(string, ...any) { logged++ }, &hub, &desk)
	seen(true, "the screen is locked")
	if !quiet.Load() || len(hub.names)+len(desk.names) != 0 {
		t.Fatalf("not seen: quiet %v, refreshed %v %v", quiet.Load(), hub.names, desk.names)
	}
	seen(false, "")
	if quiet.Load() {
		t.Fatal("seen again, still quiet")
	}
	for _, n := range []string{"focus", "github"} {
		if !slices.Contains(hub.names, n) {
			t.Errorf("the hub was not asked for %s: %v", n, hub.names)
		}
	}
	for _, n := range []string{"browser", "call", "slack", "mic"} {
		if !slices.Contains(desk.names, n) {
			t.Errorf("the apps were not asked for %s: %v", n, desk.names)
		}
	}
	if slices.Contains(desk.names, "aws") {
		t.Error("AWS's roles are read every 10 minutes, quiet or not: no need to ask")
	}
	if logged != 2 {
		t.Errorf("logged %d lines, want one each way", logged)
	}
}
