// Package wake notices that the Mac slept, so deckd can read again at once.
//
// Go's clock on macOS is mach_absolute_time, which stops while the Mac sleeps, so every ticker and due time in deckd
// waits out the rest of its interval after a wake: AWS's role keys showed the state from before an overnight sleep
// for up to 10 more minutes, and pull requests for up to a minute (audit 2026-12-08, lifecycle 11). The wall clock
// keeps going while the Mac sleeps; Watch compares the two.
package wake

import (
	"context"
	"time"
)

// Every is how often Watch looks. Each look reads the clock twice and starts nothing.
const Every = 5 * time.Second

// Least is the shortest gap between the wall clock and Go's clock that counts as a sleep. A clock set forward by hand
// by more than this counts too, and deckd reads again, which does no harm.
const Least = 30 * time.Second

// Watch calls woke, with about how long the Mac slept, at the first look after each sleep, until ctx ends.
func Watch(ctx context.Context, woke func(slept time.Duration)) {
	t := time.NewTicker(Every)
	defer t.Stop()
	start := time.Now()
	watch(ctx, t.C, func() (time.Time, time.Duration) {
		now := time.Now()
		return now.Round(0), now.Sub(start) // Round(0) drops Go's clock: the wall clock alone
	}, woke)
}

// watch is Watch with its ticks and clock given: clock returns the wall clock and the time Go's clock counted since
// some start.
func watch(ctx context.Context, tick <-chan time.Time, clock func() (time.Time, time.Duration), woke func(time.Duration)) {
	wall, awake := clock()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick:
		}
		w, a := clock()
		if slept := w.Sub(wall) - (a - awake); slept >= Least {
			woke(slept)
		}
		wall, awake = w, a
	}
}
