package bridge

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// testKey is a pairing key for tests: the bytes 0 to 31.
var testKey = func() []byte {
	k := make([]byte, 32)
	for i := range k {
		k[i] = byte(i)
	}
	return k
}()

func mac(key []byte, s string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(s))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// pairAs connects as the extension and answers deckd's hello with key: it checks deckd's proof first, as the
// extension does, and fails if deckd's proof is wrong.
func pairAs(ctx context.Context, u string, key []byte) (*websocket.Conn, error) {
	c, err := dial(ctx, u, "chrome-extension://"+ExtensionID)
	if err != nil {
		return nil, err
	}
	const mine = "CCCCCCCCCCCCCCCCCCCCCC"
	if err := c.Write(ctx, websocket.MessageText, []byte(`{"type":"hello","nonce":"`+mine+`"}`)); err != nil {
		return nil, err
	}
	_, data, err := c.Read(ctx)
	if err != nil {
		return nil, err
	}
	var h struct{ Type, Nonce, Proof string }
	if err := json.Unmarshal(data, &h); err != nil || h.Type != "hello" || len(h.Nonce) != 22 {
		return nil, fmt.Errorf("deckd's hello %q", data)
	}
	if h.Proof != mac(testKey, "deckd server|"+mine+"|"+h.Nonce) {
		return nil, fmt.Errorf("deckd's proof %q is not the key's", h.Proof)
	}
	auth := `{"type":"auth","proof":"` + mac(key, "deckd extension|"+h.Nonce+"|"+mine) + `"}`
	return c, c.Write(ctx, websocket.MessageText, []byte(auth))
}

// Note 11: a process that is not the paired extension must not be heard, though it can send the extension's Origin
// (only browsers set that header honestly). An older extension that starts with a report, and one with another key,
// are refused and do not count as connected; the deck says one was refused, logged once. The paired one is heard.
func TestOnlyAnExtensionWithTheKeyIsHeard(t *testing.T) {
	b := New([]string{ExtensionID}, func() {})
	b.Key = testKey
	var mu sync.Mutex
	var lines []string
	b.Log = func(f string, a ...any) { mu.Lock(); lines = append(lines, fmt.Sprintf(f, a...)); mu.Unlock() }
	srv := httptest.NewServer(b)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	u := "ws" + strings.TrimPrefix(srv.URL, "http") + "/meet"

	old, err := dial(ctx, u, "chrome-extension://"+ExtensionID)
	if err != nil {
		t.Fatal(err)
	}
	_ = old.Write(ctx, websocket.MessageText, []byte(`{"type":"state","app":"meet","url":"https://meet.google.com/abc-defg-hij","joined":true,"mic":"on"}`))
	if _, _, err := old.Read(ctx); err == nil {
		t.Fatal("an extension that did not pair was answered")
	}
	waitFor(t, b.Refused)
	if b.Connected() {
		t.Fatal("an extension that did not pair counts as connected")
	}
	if _, ok := b.Call(); ok {
		t.Fatal("a report from an extension that did not pair counts")
	}

	other := make([]byte, 32)
	other[0] = 1
	wrong, err := pairAs(ctx, u, other)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := wrong.Read(ctx); err == nil {
		t.Fatal("an extension with another key stayed connected")
	}
	if b.Connected() {
		t.Fatal("an extension with another key counts as connected")
	}

	c, err := pairAs(ctx, u, testKey)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	waitFor(t, b.Connected)
	if b.Refused() {
		t.Fatal("still refused with the paired extension connected")
	}
	_ = c.Write(ctx, websocket.MessageText, []byte(`{"type":"state","app":"meet","url":"https://meet.google.com/abc-defg-hij","joined":true,"mic":"on"}`))
	waitFor(t, func() bool { _, ok := b.Call(); return ok })
	mu.Lock()
	defer mu.Unlock()
	refused := 0
	for _, l := range lines {
		if strings.HasPrefix(l, "calls extension: refused") {
			refused++
		}
	}
	if refused != 1 {
		t.Fatalf("refusals logged %d times, want once: %q", refused, lines)
	}
}

// A connection that says nothing is closed once the pairing time is up, so it does not hold one of the four places.
func TestASilentConnectionIsClosed(t *testing.T) {
	b := New([]string{ExtensionID}, nil)
	b.Key = testKey
	b.pairWait = 50 * time.Millisecond
	srv := httptest.NewServer(b)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/meet", "chrome-extension://"+ExtensionID)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.Read(ctx); err == nil || ctx.Err() != nil {
		t.Fatalf("a silent connection was kept: %v", err)
	}
}

// With no pairing key (deckd install writes it) the bridge does not listen at all: nothing could pair with it, and a
// preview or a fresh clone must not hold the port the deck needs.
func TestNoKeyNoListener(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	b := New([]string{ExtensionID}, nil)
	var lines []string
	b.Log = func(f string, a ...any) { lines = append(lines, fmt.Sprintf(f, a...)) }
	done := make(chan error, 1)
	go func() { done <- b.Serve(context.Background(), port) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Serve listened with no key")
	}
	if len(lines) != 1 || !strings.Contains(lines[0], "no pairing key") {
		t.Fatalf("log %q", lines)
	}
}
