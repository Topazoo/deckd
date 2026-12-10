package wake

import (
	"context"
	"testing"
	"time"
)

// Watch calls back once after a sleep, at the first look after it, with about how long the Mac slept. Go's clock
// stops while the Mac sleeps and the wall clock does not; a clock set back, or nudged a little by the network time
// service, is not a sleep.
func TestWatchNoticesASleep(t *testing.T) {
	t0 := time.Date(2026, 12, 8, 23, 0, 0, 0, time.UTC)
	type reading struct {
		wall  time.Time
		awake time.Duration
	}
	readings := []reading{
		{t0, 0},
		{t0.Add(5 * time.Second), 5 * time.Second},                                      // awake
		{t0.Add(10*time.Second + 300*time.Millisecond), 10 * time.Second},               // a small network time nudge
		{t0.Add(8*time.Hour + 15*time.Second + 300*time.Millisecond), 15 * time.Second}, // the Mac slept about 8 hours
		{t0.Add(8*time.Hour + 20*time.Second), 20 * time.Second},                        // awake again
		{t0.Add(7*time.Hour + 25*time.Second), 25 * time.Second},                        // the clock set back an hour
		{t0.Add(7*time.Hour + 30*time.Second + 40*time.Second), 30 * time.Second},       // asleep 40 seconds
	}
	i := 0
	clock := func() (time.Time, time.Duration) {
		r := readings[i]
		i++
		return r.wall, r.awake
	}
	tick := make(chan time.Time)
	var woke []time.Duration
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		watch(ctx, tick, clock, func(slept time.Duration) { woke = append(woke, slept) })
	}()
	for range readings[1:] {
		tick <- time.Time{}
	}
	cancel()
	<-done
	want := []time.Duration{8 * time.Hour, 40 * time.Second}
	if len(woke) != len(want) {
		t.Fatalf("woke %v, want %v", woke, want)
	}
	for k := range want {
		if woke[k] != want[k] {
			t.Fatalf("woke %v, want %v", woke, want)
		}
	}
}
