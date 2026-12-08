package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

type refreshes struct{ names []string }

func (r *refreshes) Refresh(names ...string) { r.names = append(r.names, names...) }

// After the Mac sleeps, the deck reads again what the sleep made old (audit 2026-12-08, lifecycle 11): Go's clock
// stops while the Mac sleeps, so the pollers would wait out the rest of their intervals, up to 10 minutes for AWS's
// roles. A time zone that moved while it slept (lifecycle 12) asks the Stream Deck app to restart deckd, once: Go reads
// the zone at the start only, so times stayed in the old zone.
func TestAfterSleepTheDeckReadsAgain(t *testing.T) {
	var hub, desk refreshes
	zone := "/var/db/timezone/zoneinfo/America/Los_Angeles"
	restarts, redraws := 0, 0
	var logged []string
	s := &sleeper{
		logf:        func(f string, a ...any) { logged = append(logged, fmt.Sprintf(f, a...)) },
		hub:         &hub,
		desk:        &desk,
		zoneAtStart: zone,
		zoneNow:     func() string { return zone },
		restart:     func() error { restarts++; return nil },
		redraw:      func() { redraws++ },
	}
	s.woke(8 * time.Hour)
	for _, n := range []string{"github", "agents"} {
		if !slices.Contains(hub.names, n) {
			t.Errorf("the hub was not asked for %s: %v", n, hub.names)
		}
	}
	for _, n := range []string{"aws", "call", "mic"} {
		if !slices.Contains(desk.names, n) {
			t.Errorf("the apps were not asked for %s: %v", n, desk.names)
		}
	}
	if restarts != 0 || redraws != 1 {
		t.Fatalf("same zone: restarts %d, redraws %d", restarts, redraws)
	}
	zone = "/var/db/timezone/zoneinfo/America/New_York"
	s.woke(5 * time.Hour)
	s.woke(time.Hour)
	if restarts != 1 {
		t.Fatalf("a moved zone asked for %d restarts, want 1", restarts)
	}
	if !strings.Contains(strings.Join(logged, "\n"), "America/New_York") {
		t.Fatalf("the log does not name the new zone:\n%s", strings.Join(logged, "\n"))
	}

	// A preview cannot restart itself, and a zone from TZ ("" here) never moves.
	logged = nil
	p := &sleeper{logf: s.logf, hub: &hub, desk: &desk, zoneAtStart: "/var/db/timezone/zoneinfo/Europe/Lisbon",
		zoneNow: func() string { return zone }, redraw: func() {}}
	p.woke(time.Hour)
	if !strings.Contains(strings.Join(logged, "\n"), "restart") {
		t.Fatalf("a preview with a moved zone says nothing about restarting:\n%s", strings.Join(logged, "\n"))
	}
	tz := &sleeper{logf: s.logf, hub: &hub, desk: &desk, zoneNow: func() string { return zone },
		restart: func() error { restarts++; return nil }, redraw: func() {}}
	tz.woke(time.Hour)
	if restarts != 1 {
		t.Fatalf("a zone from TZ asked for a restart")
	}
}
