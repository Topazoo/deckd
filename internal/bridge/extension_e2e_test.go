package bridge

import (
	"bufio"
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
	"github.com/topazoo/deckd/internal/pairing"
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

// runWorker runs the extension's real worker.js in Node against b (testdata/run-worker.mjs), and sends what it prints
// to lines, one line at a time. It returns once Node has started; Node ends after the first press or 8 seconds.
func runWorker(t *testing.T, b *Bridge, args ...string) (lines chan string, done chan struct{}) {
	t.Helper()
	node, flags := nodeWithWebSocket(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("Origin", "chrome-extension://"+ExtensionID) // what the browser sets for the extension
		b.ServeHTTP(w, r)
	}))
	worker := filepath.Join("..", "..", "integrations", "browser-extension", "worker.js")
	all := append(append([]string{}, flags...), filepath.Join("testdata", "run-worker.mjs"), "ws"+strings.TrimPrefix(srv.URL, "http")+"/meet", worker)
	cmd := exec.Command(node, append(all, args...)...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var errs bytes.Buffer
	cmd.Stderr = &errs
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	lines, done = make(chan string, 16), make(chan struct{})
	go func() {
		sc := bufio.NewScanner(out)
		for sc.Scan() {
			lines <- sc.Text()
		}
		_ = cmd.Wait()
		srv.Close()
		if errs.Len() > 0 {
			t.Logf("node's warnings: %s", errs.String())
		}
		close(done)
	}()
	return lines, done
}

// heardAndPressed waits up to 5 seconds for the worker's call to reach the deck, presses MIC, and reports whether the
// call was heard and the press reached the tab.
func heardAndPressed(b *Bridge, lines chan string, done chan struct{}) (heard, pressed bool) {
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if _, heard = b.Call(); heard || b.Refused() {
			break
		}
	}
	if !heard {
		return false, false
	}
	_ = b.Press(apps.Mic)
	for {
		select {
		case l := <-lines:
			if strings.Contains(l, `PRESSED {"type":"press","control":"mic","url":"https://meet.google.com/abc-defg-hij","from":"on"}`) {
				return true, true
			}
		case <-done:
			return true, false
		case <-time.After(5 * time.Second):
			return true, false
		}
	}
}

// The extension's real worker.js against this bridge, run in Node as one Meet tab would. With the key its pairing
// keeps, the call reaches the deck and a press reaches the tab; with another key under the same id, nothing is heard
// either way. A change on either side that breaks the proofs or the messages fails here, beyond the shared vectors.
func TestTheRealExtensionPairsAndPresses(t *testing.T) {
	for _, c := range []struct {
		name string
		key  []byte
		ok   bool
	}{{"the key", testKey, true}, {"another key", make([]byte, 32), false}} {
		store, err := pairing.OpenStore(filepath.Join(t.TempDir(), "pairings.json"))
		if err != nil {
			t.Fatal(err)
		}
		p, err := store.Add(testKey, "Test Browser", time.Now())
		if err != nil {
			t.Fatal(err)
		}
		b := New([]string{ExtensionID}, nil)
		b.Pairings = store
		lines, done := runWorker(t, b, "stored", p.ID, base64.RawURLEncoding.EncodeToString(c.key))
		heard, pressed := heardAndPressed(b, lines, done)
		<-done
		if heard != c.ok || pressed != c.ok {
			t.Errorf("%s: call heard %v, press reached the tab %v", c.name, heard, pressed)
		}
	}
}

// The whole of pairing on the deck with the real worker.js: its pairing page shows the code the deck shows; the
// deck's hold pairs it; it connects again with its new key, its call reaches the deck and a press reaches its tab.
func TestTheRealExtensionPairsOnTheDeck(t *testing.T) {
	store, err := pairing.OpenStore(filepath.Join(t.TempDir(), "pairings.json"))
	if err != nil {
		t.Fatal(err)
	}
	b := New([]string{ExtensionID}, func() {})
	b.Pairings = store
	lines, done := runWorker(t, b, "pair")
	var shown string
	select {
	case l := <-lines:
		shown = strings.TrimPrefix(l, "CODE ")
	case <-time.After(5 * time.Second):
		t.Fatal("the pairing page showed no code")
	}
	code, browser, ok := b.Waiting()
	if !ok || code != shown || browser != "Test Browser" {
		t.Fatalf("the deck shows %q for %q (%v); the page shows %q", code, browser, ok, shown)
	}
	if err := b.Accept(code); err != nil {
		t.Fatal(err)
	}
	if l := <-lines; l != "PAIRED" {
		t.Fatalf("after the hold the page said %q", l)
	}
	heard, pressed := heardAndPressed(b, lines, done)
	if !heard || !pressed || len(store.List()) != 1 {
		t.Fatalf("after pairing: call heard %v, press reached the tab %v, pairings %d", heard, pressed, len(store.List()))
	}
	<-done
}
