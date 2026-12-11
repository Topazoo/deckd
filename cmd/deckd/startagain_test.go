package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/topazoo/deckd/internal/device"
	"github.com/topazoo/deckd/internal/engine/live"
)

// The Stream Deck app (7.6.1) attached the deck again after the screen locked and unlocked, and handed the running deckd
// none of its keys, for an hour; a restart of deckd got them back within half a second (2026-12-09, 2 of 2). Against a
// fake app that does the same, the plugin stops with the status after which the app starts it again, keeps its spot
// memory, and its log says why.
func TestThePluginStopsToBeStartedAgainWhenTheAppKeepsItsKeys(t *testing.T) {
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, ".claude", "sessions"), 0o700)
	os.MkdirAll(filepath.Join(home, ".claude", "projects"), 0o700)
	cfgPath := filepath.Join(home, "config.json")
	os.WriteFile(cfgPath, []byte(`{"githubLogin":"tester"}`), 0o600)
	t.Setenv("HOME", home)
	t.Setenv("DECKD_CONFIG", cfgPath)
	idleRead = func(context.Context) (time.Duration, bool) { return 0, false } // the Mac running the test may be locked
	t.Cleanup(func() { idleRead = live.Idle })

	images := make(chan string, 1024)
	var conn *websocket.Conn
	ready := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		c.SetReadLimit(8 << 20)
		conn = c
		close(ready)
		for {
			_, b, err := c.Read(context.Background())
			if err != nil {
				return
			}
			var m struct{ Event, Context string }
			json.Unmarshal(b, &m)
			if m.Event == "setImage" {
				images <- m.Context
			}
		}
	}))
	defer srv.Close()
	_, portS, _ := net.SplitHostPort(srv.Listener.Addr().String())

	done := make(chan int, 1)
	go func() {
		done <- plugin([]string{"-port", portS, "-pluginUUID", "U1", "-registerEvent", "registerPlugin", "-info", "{}"})
	}()
	<-ready
	send := func(v any) {
		b, _ := json.Marshal(v)
		conn.Write(context.Background(), websocket.MessageText, b)
	}
	connect := map[string]any{"event": "deviceDidConnect", "device": "D1",
		"deviceInfo": map[string]any{"name": "Stream Deck", "type": 0, "size": map[string]int{"columns": 5, "rows": 3}}}
	send(connect)
	for i := range 15 {
		send(map[string]any{"event": "willAppear", "action": "com.topazoo.deckd.tile", "context": "k" + strconv.Itoa(i),
			"device": "D1", "payload": map[string]any{"coordinates": map[string]int{"column": i % 5, "row": i / 5}, "controller": "Keypad"}})
	}
	drawn := map[string]bool{}
	deadline := time.After(30 * time.Second)
	for len(drawn) < 15 {
		select {
		case c := <-images:
			drawn[c] = true
		case <-deadline:
			t.Fatalf("drew %d keys, want 15", len(drawn))
		}
	}
	send(map[string]any{"event": "deviceDidDisconnect", "device": "D1"}) // the screen locks
	send(connect)                                                        // and unlocks: no key is handed back
	select {
	case code := <-done:
		if code != startAgainStatus {
			t.Fatalf("plugin stopped with %d, want %d", code, startAgainStatus)
		}
	case <-time.After(device.HandBack + 20*time.Second):
		t.Fatal("plugin kept running with none of its keys handed back")
	}
	b, _ := os.ReadFile(filepath.Join(home, ".deckd", "deckd.log"))
	if !strings.Contains(string(b), "handed back none of deckd's keys") {
		t.Fatalf("the log does not say why deckd stopped:\n%s", b)
	}
	if _, err := os.Stat(filepath.Join(home, ".deckd", "spots.json")); err != nil {
		t.Fatalf("spot memory not saved: %v", err)
	}
}
