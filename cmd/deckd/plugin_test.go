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
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/layout"
)

// A fake Stream Deck app: the plugin registers, draws all 15 keys from the real renderer, follows a press into the
// System view and back with HOME, and stops when the app closes the socket.
func TestPluginAgainstAFakeStreamDeckApp(t *testing.T) {
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, ".claude", "sessions"), 0o700)
	os.MkdirAll(filepath.Join(home, ".claude", "projects"), 0o700)
	cfgPath := filepath.Join(home, "config.json")
	os.WriteFile(cfgPath, []byte(`{"githubLogin":"tester"}`), 0o600)
	t.Setenv("HOME", home)
	t.Setenv("DECKD_CONFIG", cfgPath)
	idleRead = func(context.Context) (time.Duration, bool) { return 0, false } // the Mac running the test may be locked
	t.Cleanup(func() { idleRead = live.Idle })

	type msg struct {
		Event   string          `json:"event"`
		UUID    string          `json:"uuid"`
		Context string          `json:"context"`
		Payload json.RawMessage `json:"payload"`
	}
	got := make(chan msg, 256)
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
			var m msg
			json.Unmarshal(b, &m)
			got <- m
		}
	}))
	defer srv.Close()
	_, portS, _ := net.SplitHostPort(srv.Listener.Addr().String())
	port, _ := strconv.Atoi(portS)

	done := make(chan int, 1)
	go func() {
		done <- plugin([]string{"-port", strconv.Itoa(port), "-pluginUUID", "U1", "-registerEvent", "registerPlugin", "-info", "{}"})
	}()

	<-ready
	first := <-got
	if first.Event != "registerPlugin" || first.UUID != "U1" {
		t.Fatalf("first message %+v", first)
	}
	send := func(v any) {
		b, _ := json.Marshal(v)
		conn.Write(context.Background(), websocket.MessageText, b)
	}
	for i := 0; i < 15; i++ {
		send(map[string]any{"event": "willAppear", "action": "com.topazoo.deckd.tile", "context": "k" + strconv.Itoa(i),
			"payload": map[string]any{"coordinates": map[string]int{"column": i % 5, "row": i / 5}, "controller": "Keypad"}})
	}
	images := map[string]string{}
	// collect takes the app's messages until ok says what the test waits for has come, or d has passed: a fixed wait
	// was too short for a busy CI Mac under the race detector (14 of 15 keys drawn in 3 s, 2026-12-08).
	collect := func(ok func() bool, d time.Duration) {
		deadline := time.After(d)
		for !ok() {
			select {
			case m := <-got:
				if m.Event == "setImage" {
					var p struct{ Image string }
					json.Unmarshal(m.Payload, &p)
					images[m.Context] = p.Image
				}
			case <-deadline:
				return
			}
		}
	}
	collect(func() bool { return len(images) == 15 }, 30*time.Second)
	if len(images) != 15 {
		t.Fatalf("drew %d keys, want 15", len(images))
	}
	for c, img := range images {
		if len(img) < 200 || img[:22] != "data:image/png;base64," {
			t.Fatalf("key %s image %q...", c, img[:min(40, len(img))])
		}
	}
	// MORE (bottom right) opens its page, whose top-left key is BACK; BACK brings home back.
	homeFirst := images["k0"]
	press := func(k string, ok func() bool) {
		// A key that changed within layout.TapGuard ignores a tap (the deck cannot have been read yet), so the test
		// lets that pass, as a person would.
		collect(func() bool { return false }, layout.TapGuard+200*time.Millisecond)
		send(map[string]any{"event": "keyDown", "context": k, "payload": map[string]any{}})
		send(map[string]any{"event": "keyUp", "context": k, "payload": map[string]any{}})
		collect(ok, 15*time.Second)
	}
	press("k14", func() bool { return images["k0"] != homeFirst })
	if images["k0"] == homeFirst {
		t.Fatal("MORE did not open its page (the first key did not become BACK)")
	}
	press("k0", func() bool { return images["k0"] == homeFirst })
	if images["k0"] != homeFirst {
		t.Fatal("BACK did not bring the home page back")
	}
	conn.Close(websocket.StatusNormalClosure, "app quit")
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("plugin exit %d", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("plugin did not stop when the app closed the socket")
	}
	if _, err := os.Stat(filepath.Join(home, ".deckd", "spots.json")); err != nil {
		t.Fatalf("spot memory not saved: %v", err)
	}
}
