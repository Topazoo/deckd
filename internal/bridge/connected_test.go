package bridge

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// The bridge says whether the extension is connected before any report, so a Meet tab's key can tell "no extension"
// from "the extension cannot read this tab". It kicks the deck and writes one log line when the first browser
// connects and when the last one goes (deckd doctor reads those lines).
func TestTheBridgeSaysWhenTheExtensionIsThere(t *testing.T) {
	var kicks atomic.Int32
	b := New([]string{ExtensionID}, func() { kicks.Add(1) })
	b.Key = testKey
	var mu sync.Mutex
	var lines []string
	b.Log = func(f string, a ...any) { mu.Lock(); lines = append(lines, fmt.Sprintf(f, a...)); mu.Unlock() }
	srv := httptest.NewServer(b)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if b.Connected() {
		t.Fatal("connected before any browser")
	}
	if _, err := dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/meet", "https://evil.example"); err == nil {
		t.Fatal("another origin connected")
	}
	if b.Connected() || kicks.Load() != 0 {
		t.Fatalf("a refused origin counts: connected %v, kicks %d", b.Connected(), kicks.Load())
	}
	c, err := pairAs(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/meet", testKey)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, b.Connected)
	waitFor(t, func() bool { return kicks.Load() == 1 })
	_ = c.CloseNow()
	waitFor(t, func() bool { return !b.Connected() })
	waitFor(t, func() bool { return kicks.Load() == 2 })
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(lines, "|") != "calls extension: connected|calls extension: disconnected" {
		t.Fatalf("log %q", lines)
	}
}
