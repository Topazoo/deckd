package bridge

import (
	"bytes"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
)

// nodeWithWebSocket finds a Node that has WebSocket (Node 22 has it; Node 20 behind a flag), or skips the test.
func nodeWithWebSocket(t *testing.T) (string, []string) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node")
	}
	for _, flags := range [][]string{nil, {"--experimental-websocket"}} {
		out, err := exec.Command(node, append(flags, "-e", "process.stdout.write(typeof WebSocket)")...).Output()
		if err == nil && string(out) == "function" {
			return node, flags
		}
	}
	t.Skip("node has no WebSocket")
	return "", nil
}

// The extension's real worker.js against this bridge, run in Node as one Meet tab would (testdata/run-worker.mjs).
// With the key, the call reaches the deck and a press reaches the tab; with another key, nothing is heard either way.
// A change on either side that breaks the pairing or the messages fails here, beyond the shared proof vector.
func TestTheRealExtensionPairsAndPresses(t *testing.T) {
	node, flags := nodeWithWebSocket(t)
	worker := filepath.Join("..", "..", "integrations", "browser-extension", "worker.js")
	for _, c := range []struct {
		name string
		key  []byte
		ok   bool
	}{{"the key", testKey, true}, {"another key", make([]byte, 32), false}} {
		b := New(ExtensionID, nil)
		b.Key = testKey
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Header.Set("Origin", "chrome-extension://"+ExtensionID) // what the browser sets for the extension
			b.ServeHTTP(w, r)
		}))
		var out bytes.Buffer
		args := append(append([]string{}, flags...), filepath.Join("testdata", "run-worker.mjs"),
			"ws"+strings.TrimPrefix(srv.URL, "http")+"/meet", base64.RawURLEncoding.EncodeToString(c.key), worker)
		cmd := exec.Command(node, args...)
		cmd.Stdout, cmd.Stderr = &out, &out
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if _, heard := b.Call(); heard || b.Refused() {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		_, heard := b.Call()
		pressErr := b.Press(apps.Mic)
		_ = cmd.Wait()
		srv.Close()
		pressed := strings.Contains(out.String(), `PRESSED {"type":"press","control":"mic"}`)
		if heard != c.ok || pressed != c.ok || (pressErr == nil) != c.ok || b.Refused() == c.ok {
			t.Errorf("%s: call heard %v, press %v (%v), refused %v; node said %q", c.name, heard, pressed, pressErr, b.Refused(), out.String())
		}
	}
}
