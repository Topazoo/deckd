package bridge

import (
	"context"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// A port still held when the deck starts (the last run still stopping, or a preview) is tried again until it is
// free: the bridge gave up for the whole run, 1 of 18 starts in a day, and the only sign was one log line (audit
// 2026-12-08). The first failure is logged once.
func TestServeWaitsForABusyPort(t *testing.T) {
	old := retryEvery
	retryEvery = 20 * time.Millisecond
	t.Cleanup(func() { retryEvery = old })
	held, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := held.Addr().(*net.TCPAddr).Port
	b := New([]string{ExtensionID}, func() {})
	b.Key = testKey
	var mu sync.Mutex
	var logs []string
	b.Log = func(format string, a ...any) { mu.Lock(); logs = append(logs, fmt.Sprintf(format, a...)); mu.Unlock() }
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- b.Serve(ctx, port) }()
	time.Sleep(150 * time.Millisecond) // several tries while the port is held
	select {
	case err := <-done:
		t.Fatalf("Serve gave up on a busy port: %v", err)
	default:
	}
	_ = held.Close()
	u := fmt.Sprintf("ws://127.0.0.1:%d/meet", port)
	var c *websocket.Conn
	waitFor(t, func() bool {
		c, err = pairAs(ctx, u, testKey)
		return err == nil
	})
	defer c.CloseNow()
	mu.Lock()
	busy := 0
	for _, l := range logs {
		if strings.Contains(l, "in use") {
			busy++
		}
	}
	mu.Unlock()
	if busy != 1 {
		t.Fatalf("the busy port was logged %d times, want once: %q", busy, logs)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Serve did not end with its context")
	}
}

// Teams on the web for work and school accounts is at teams.cloud.microsoft; its reports were dropped (audit
// 2026-12-08). Other addresses still are.
func TestATeamsCloudMicrosoftReportCounts(t *testing.T) {
	for _, c := range []struct {
		url  string
		want bool
	}{
		{"https://teams.cloud.microsoft/v2/", true},
		{"https://teams.microsoft.com/v2/", true},
		{"https://teams.live.com/v2/", true},
		{"https://teams.cloud.microsoft.example/v2/", false},
		{"https://evil.example/teams.cloud.microsoft/", false},
	} {
		if got := teamsLink.MatchString(c.url); got != c.want {
			t.Errorf("%s: counts %v, want %v", c.url, got, c.want)
		}
	}
}
