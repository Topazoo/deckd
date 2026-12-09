package apps

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/config"
)

// While nobody can see the deck (the screen locked, or no deckd key showing) the apps are read once a minute and with
// no AppleScript (the browser's tabs, the Mac's mic, Zoom's menu): the reads started thousands of programs an hour,
// locked or not (audit 2026-12-08, lifecycle 10). Once the deck is seen again, every read runs at once.
func TestQuietReadsSlowDown(t *testing.T) {
	var mu sync.Mutex
	runs := map[string]int{}
	run := func(ctx context.Context, name string, args ...string) ([]byte, error) {
		mu.Lock()
		runs[filepath.Base(name)]++
		mu.Unlock()
		return nil, errors.New("exit status 1")
	}
	count := func(name string) int {
		mu.Lock()
		defer mu.Unlock()
		return runs[name]
	}
	p := New(&config.Config{Browser: "Dia", Tools: config.KnownTools}, run, nil, nil)
	p.awsCLI = func() string { return "" }
	var quiet atomic.Bool
	quiet.Store(true)
	p.SetQuiet(quiet.Load)
	var clock atomic.Int64
	clock.Store(t0.UnixNano())
	p.now = func() time.Time { return time.Unix(0, clock.Load()).UTC() }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	poll := func(seconds int) {
		for i := 0; i < seconds; i++ {
			p.Poll(ctx)
			idle(t, p, "slack", "browser", "call", "mic", "aws")
			clock.Add(int64(time.Second))
		}
	}
	poll(121)
	if n := count("osascript") + count("pgrep"); n != 0 {
		t.Fatalf("%d AppleScript and call reads in two quiet minutes, want 0", n)
	}
	if n := count("lsappinfo"); n != 3 { // Slack's badge at 0, 60 and 120 s
		t.Fatalf("%d Slack reads in two quiet minutes, want 3", n)
	}
	quiet.Store(false)
	for _, n := range []string{"browser", "call", "slack", "mic"} {
		p.ask(n) // what Refresh does on Run's goroutine
	}
	poll(1)
	if count("osascript") == 0 || count("pgrep") == 0 || count("lsappinfo") != 4 {
		t.Fatalf("seen again, the reads did not run at once: %v", runs)
	}
	poll(10)
	if n := count("lsappinfo"); n != 6 { // every 5 s again
		t.Fatalf("%d Slack reads, want 6", n)
	}
}
