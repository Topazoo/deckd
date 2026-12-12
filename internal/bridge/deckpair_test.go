package bridge

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/pairing"
)

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// deckBridge is a bridge with a pairing store and no key file, as deckd runs one for a store copy of the extension.
func deckBridge(t *testing.T) (*Bridge, *pairing.Store, string) {
	t.Helper()
	s, err := pairing.OpenStore(filepath.Join(t.TempDir(), "pairings.json"))
	if err != nil {
		t.Fatal(err)
	}
	b := New([]string{ExtensionID}, func() {})
	b.Pairings = s
	srv := httptest.NewServer(b)
	t.Cleanup(srv.Close)
	return b, s, "ws" + strings.TrimPrefix(srv.URL, "http") + "/meet"
}

// askToPair connects as a browser with no key and asks to pair, as the extension does.
func askToPair(ctx context.Context, t *testing.T, u, browser string) (*websocket.Conn, *ecdh.PrivateKey, string) {
	t.Helper()
	c, err := dial(ctx, u, "chrome-extension://"+ExtensionID)
	if err != nil {
		t.Fatal(err)
	}
	priv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	const ne = "EEEEEEEEEEEEEEEEEEEEEE"
	if err := send(ctx, c, map[string]string{"type": "pair", "nonce": ne, "pub": b64(priv.PublicKey().Bytes()), "browser": browser}); err != nil {
		t.Fatal(err)
	}
	return c, priv, ne
}

func readMsg(ctx context.Context, t *testing.T, c *websocket.Conn) map[string]string {
	t.Helper()
	_, data, err := c.Read(ctx)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	var m map[string]string
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("%q: %v", data, err)
	}
	return m
}

// helloWithID connects as a paired browser: hello with its id, deckd's proof checked against key, then its own.
func helloWithID(ctx context.Context, u, id string, key []byte) (*websocket.Conn, map[string]string, error) {
	c, err := dial(ctx, u, "chrome-extension://"+ExtensionID)
	if err != nil {
		return nil, nil, err
	}
	const mine = "HHHHHHHHHHHHHHHHHHHHHH"
	if err := send(ctx, c, map[string]string{"type": "hello", "nonce": mine, "id": id}); err != nil {
		return nil, nil, err
	}
	_, data, err := c.Read(ctx)
	if err != nil {
		return nil, nil, err
	}
	var h map[string]string
	if err := json.Unmarshal(data, &h); err != nil {
		return nil, nil, err
	}
	if h["type"] != "hello" {
		return c, h, nil
	}
	if h["proof"] != pairing.Prove(key, pairing.ServerSays, mine, h["nonce"]) {
		return nil, h, errors.New("deckd's proof is not the key's")
	}
	return c, h, send(ctx, c, map[string]string{"type": "auth", "proof": pairing.Prove(key, pairing.ExtensionSays, h["nonce"], mine)})
}

// A browser with no key asks to pair. The deck shows the code the browser works out; a second browser is told to
// wait; a hold on a key showing another code pairs nothing; the hold on the right one keeps the key, and deckd proves
// it to the browser. The browser is heard with its id after that; an id deckd does not keep is sent to pair again,
// and is not taken for an old copy of the extension.
func TestPairingOnTheDeck(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	b, store, u := deckBridge(t)
	if err := b.Accept("123 456"); !errors.Is(err, apps.ErrNoPairing) {
		t.Fatalf("a hold with nobody waiting: %v", err)
	}

	c, priv, ne := askToPair(ctx, t, u, "Google Chrome")
	defer c.CloseNow()
	m := readMsg(ctx, t, c)
	if m["type"] != "pair" || !nonceRx.MatchString(m["nonce"]) {
		t.Fatalf("deckd's answer: %q", m)
	}
	raw, err := base64.RawURLEncoding.DecodeString(m["pub"])
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := ecdh.P256().NewPublicKey(raw)
	if err != nil {
		t.Fatal(err)
	}
	z, err := priv.ECDH(theirs)
	if err != nil {
		t.Fatal(err)
	}
	tr := pairing.Transcript(b64(priv.PublicKey().Bytes()), m["pub"], ne, m["nonce"])
	code := pairing.Code(z, tr)
	if shown, browser, ok := b.Waiting(); !ok || shown != code || browser != "Google Chrome" {
		t.Fatalf("the deck shows %q for %q (%v); the browser shows %q", shown, browser, ok, code)
	}

	c2, _, _ := askToPair(ctx, t, u, "Dia")
	defer c2.CloseNow()
	if m := readMsg(ctx, t, c2); m["type"] != "busy" {
		t.Fatalf("a second browser while one waits: %q", m)
	}
	if err := b.Accept("000 000"); !errors.Is(err, apps.ErrOtherCode) {
		t.Fatalf("a hold on a key whose code changed: %v", err)
	}
	if err := b.Accept(code); err != nil {
		t.Fatal(err)
	}
	m = readMsg(ctx, t, c)
	key := pairing.Derive(z, tr)
	if m["type"] != "paired" || m["proof"] != pairing.Prove(key, pairing.PairedSays, m["id"], ne+"|"+tr[strings.LastIndex(tr, "|")+1:]) {
		t.Fatalf("paired: %q", m)
	}
	if k, ok := store.Key(m["id"]); !ok || !pairing.Same(string(k), string(key)) || store.List()[0].Browser != "Google Chrome" {
		t.Fatalf("the store: %v %+v", ok, store.List())
	}
	if _, _, ok := b.Waiting(); ok {
		t.Fatal("still waiting after the hold")
	}

	c3, h, err := helloWithID(ctx, u, m["id"], key)
	if err != nil {
		t.Fatalf("hello with its id: %v (%q)", err, h)
	}
	defer c3.CloseNow()
	waitUntil(t, b.Connected)

	c4, h, err := helloWithID(ctx, u, "NNNNNNNNNNNNNNNNNNNNNN", key)
	if err != nil || h["type"] != "unpaired" {
		t.Fatalf("an id deckd does not keep: %q %v", h, err)
	}
	defer c4.CloseNow()
	if b.Refused() {
		t.Fatal("an id deckd does not keep reads as an old copy of the extension")
	}
}

// A pairing nobody holds ends after pairFor with refused, and the next has to wait a moment (no prompt after
// prompt). A browser that leaves while waiting takes its code off the deck. A request that is not a P-256 key, or
// that comes when deckd keeps no pairings, pairs nothing.
func TestAPairingThatEndsUnheld(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	b, store, u := deckBridge(t)
	b.pairFor, b.pairQuiet = 200*time.Millisecond, 400*time.Millisecond

	c, _, _ := askToPair(ctx, t, u, "Dia")
	defer c.CloseNow()
	if m := readMsg(ctx, t, c); m["type"] != "pair" {
		t.Fatalf("%q", m)
	}
	if m := readMsg(ctx, t, c); m["type"] != "refused" || len(store.List()) != 0 {
		t.Fatalf("nobody held: %q", m)
	}
	c2, _, _ := askToPair(ctx, t, u, "Dia")
	defer c2.CloseNow()
	if m := readMsg(ctx, t, c2); m["type"] != "busy" {
		t.Fatalf("right after: %q", m)
	}
	time.Sleep(500 * time.Millisecond)
	b.pairFor = time.Minute
	c3, _, _ := askToPair(ctx, t, u, "Dia")
	if m := readMsg(ctx, t, c3); m["type"] != "pair" {
		t.Fatalf("after the wait: %q", m)
	}
	c3.CloseNow()
	waitUntil(t, func() bool { _, _, ok := b.Waiting(); return !ok })

	bad, err := dial(ctx, u, "chrome-extension://"+ExtensionID)
	if err != nil {
		t.Fatal(err)
	}
	defer bad.CloseNow()
	if err := send(ctx, bad, map[string]string{"type": "pair", "nonce": "EEEEEEEEEEEEEEEEEEEEEE", "pub": b64([]byte("not a key"))}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := bad.Read(ctx); err == nil {
		t.Fatal("a request that is not a P-256 key was answered")
	}
	waitUntil(t, b.Refused)

	b2 := New([]string{ExtensionID}, func() {})
	srv := httptest.NewServer(b2)
	defer srv.Close()
	c5, _, _ := askToPair(ctx, t, "ws"+strings.TrimPrefix(srv.URL, "http")+"/meet", "Dia")
	defer c5.CloseNow()
	if _, _, err := c5.Read(ctx); err == nil {
		t.Fatal("deckd with no pairings answered a request to pair")
	}
}

// waitUntil waits up to 3 seconds for ok.
func waitUntil(t *testing.T, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal("not within 3 seconds")
}

// browserName keeps what can show on a key.
func TestBrowserName(t *testing.T) {
	for in, want := range map[string]string{"Google Chrome": "Google Chrome", "": "a browser", "  <script>Dia</script> ": "scriptDiascript",
		strings.Repeat("x", 40): strings.Repeat("x", 32), "Brave 1.2-beta": "Brave 1.2-beta"} {
		if got := browserName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// With a pairing store and no key file, as for a copy of the extension from a store, Serve listens.
func TestAPairingStoreIsEnoughToListen(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	s, err := pairing.OpenStore(filepath.Join(t.TempDir(), "pairings.json"))
	if err != nil {
		t.Fatal(err)
	}
	b := New([]string{ExtensionID}, nil)
	b.Pairings = s
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = b.Serve(ctx, port) }()
	waitUntil(t, func() bool {
		c, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err == nil {
			_ = c.Close()
		}
		return err == nil
	})
}
