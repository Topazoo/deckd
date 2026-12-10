package live

import (
	"context"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// While nobody can see the deck, the front app is read once a minute instead of every second (audit 2026-12-08,
// lifecycle 10), and at once when something asks (a press, or the deck seen again).
func TestQuietReadsTheFrontAppLessOften(t *testing.T) {
	var reads atomic.Int32
	var quiet atomic.Bool
	quiet.Store(true)
	h, err := New(Config{NoPoll: true, Quiet: quiet.Load, Run: func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if strings.HasSuffix(name, "lsappinfo") {
			reads.Add(1)
		}
		return []byte(`"Dia"`), nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var mu sync.Mutex
	send := func(f func(*Hub)) { mu.Lock(); f(h); mu.Unlock() }
	kick := make(chan struct{}, 1)
	go h.focusLoop(ctx, send, kick)
	time.Sleep(2200 * time.Millisecond)
	if n := reads.Load(); n != 1 {
		t.Fatalf("%d front app reads in 2 quiet seconds, want 1", n)
	}
	kick <- struct{}{}
	time.Sleep(200 * time.Millisecond)
	if n := reads.Load(); n != 2 {
		t.Fatalf("a kick read %d times, want 2 in all", n-1)
	}
	quiet.Store(false)
	time.Sleep(1200 * time.Millisecond)
	if n := reads.Load(); n < 3 {
		t.Fatalf("seen again: %d reads, want every second", n)
	}
}

// While nobody can see the deck, an offered gate's PRs are read with the rest, each minute, not every 15 s.
func TestQuietReadsGatesEachMinute(t *testing.T) {
	t0 := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	keys, gates := []string{"a/b#1", "a/b#2"}, []string{"a/b#2"}
	p := githubPlan{quiet: true}
	none := func(string) bool { return false }
	if got := p.next(t0, keys, gates, none); len(got) != 2 {
		t.Fatalf("first read %q", got)
	}
	if got := p.next(t0.Add(15*time.Second), keys, gates, none); len(got) != 0 {
		t.Fatalf("quiet, 15 s on: read %q", got)
	}
	p.quiet = false
	if got := p.next(t0.Add(16*time.Second), keys, gates, none); !slices.Equal(got, gates) {
		t.Fatalf("seen again: read %q, want the gate's PR", got)
	}
}
