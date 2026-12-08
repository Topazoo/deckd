package sources

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/intake/safe"
)

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

type level struct{ Percent int }

var registerOnce sync.Once

func TestASourcePublishesAndAPanicStopsOnlyItself(t *testing.T) {
	safe.Lenient(t)
	safe.SetLog(&bytes.Buffer{})
	t.Cleanup(func() { safe.SetLog(nil) })
	registerOnce.Do(func() { // the registry lives for the whole test binary (go test -count=3 runs this three times)
		Register("test-battery", func(ctx context.Context, publish func(any)) {
			publish(level{80})
			<-ctx.Done()
			publish(level{1}) // after the deck stops: dropped
		})
		Register("test-broken", func(ctx context.Context, publish func(any)) { panic("a bug in a source") })
	})
	panics := safe.Counts()["source test-broken"]
	var kicks atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	s := Start(ctx, func() { kicks.Add(1) })
	waitFor(t, "the battery value", func() bool { return s.Values()["test-battery"] == level{80} })
	waitFor(t, "the broken source's panic", func() bool { return safe.Counts()["source test-broken"] > panics })
	if kicks.Load() == 0 {
		t.Fatal("a new value did not ask for a redraw")
	}
	v := s.Values()
	v["test-battery"] = level{5}
	if s.Values()["test-battery"] != (level{80}) {
		t.Fatal("Values handed out the set's own map")
	}
	cancel()
	time.Sleep(20 * time.Millisecond)
	if got := s.Values()["test-battery"]; got != (level{80}) {
		t.Fatalf("a value published after the deck stopped was kept: %v", got)
	}
}

func TestNames(t *testing.T) {
	for _, name := range []string{"", "script:x"} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("name %q was taken", name)
				}
			}()
			Register(name, func(context.Context, func(any)) {})
		}()
	}
	name := fmt.Sprintf("test-once-%d", time.Now().UnixNano())
	Register(name, func(context.Context, func(any)) {})
	defer func() {
		if recover() == nil {
			t.Error("a second source of the same name was taken")
		}
	}()
	Register(name, func(context.Context, func(any)) {})
}

func TestRun(t *testing.T) {
	out, err := Run(context.Background(), "/bin/echo", "hi")
	if err != nil || string(out) != "hi\n" {
		t.Fatalf("echo: %q %v", out, err)
	}
	_, err = Run(context.Background(), "/bin/sh", "-c", "echo out; echo broken >&2; exit 3")
	if err == nil || !strings.Contains(err.Error(), "broken") || !strings.Contains(err.Error(), "exit status 3") {
		t.Fatalf("a failing program: %v", err)
	}
}
