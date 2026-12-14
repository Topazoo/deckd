package bridge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/topazoo/deckd/internal/apps"
)

var t0 = time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)

func dial(ctx context.Context, u, origin string) (*websocket.Conn, error) {
	c, _, err := websocket.Dial(ctx, u, &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {origin}}})
	return c, err
}

func sameCall(a, b apps.Call) bool {
	return a.App == b.App && a.URL == b.URL && a.Joined == b.Joined && a.Mic == b.Mic && a.Cam == b.Cam && a.Hand == b.Hand && a.Leave == b.Leave
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for i := 0; i < 300; i++ {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out")
}

// Only the extension's origin may connect; a clean report becomes the call; a press goes back to the browser with
// the call; a report goes stale when the extension stops talking.
func TestTheExtensionReportsAndPresses(t *testing.T) {
	var kicks atomic.Int32
	b := New([]string{ExtensionID}, func() { kicks.Add(1) })
	b.Key = testKey
	b.now = func() time.Time { return t0 }
	srv := httptest.NewServer(b)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	u := "ws" + strings.TrimPrefix(srv.URL, "http") + "/meet"
	for _, origin := range []string{"https://evil.example", "chrome-extension://aaaabbbbccccddddeeeeffffgggghhhh", ""} {
		if _, err := dial(ctx, u, origin); err == nil {
			t.Fatalf("origin %q connected", origin)
		}
	}
	if _, err := dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/other", "chrome-extension://"+ExtensionID); err == nil {
		t.Fatal("connected on another path")
	}
	c, err := pairAs(ctx, u, testKey)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	report := `{"type":"state","session":"1","app":"teams","url":"https://teams.microsoft.com/v2/","joined":true,"mic":"off","cam":"on","hand":"down","leave":true}`
	if err := c.Write(ctx, websocket.MessageText, []byte(report)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { _, ok := b.Call(); return ok })
	want := apps.Call{App: "teams", URL: "https://teams.microsoft.com/v2/", Joined: true, Mic: "off", Cam: "on", Hand: "down", Leave: true}
	if got, _ := b.Call(); !sameCall(got, want) {
		t.Fatalf("call %+v", got)
	}
	if err := b.Press(apps.Cam); err != nil {
		t.Fatal(err)
	}
	if _, msg, err := c.Read(ctx); err != nil || string(msg) != `{"control":"cam","from":"on","session":"1","type":"press","url":"https://teams.microsoft.com/v2/"}` {
		t.Fatalf("press sent %q %v", msg, err)
	}
	b.now = func() time.Time { return t0.Add(time.Minute) }
	if _, ok := b.Call(); ok {
		t.Fatal("a minute-old report still counts")
	}
	if err := b.Press(apps.Mic); err == nil {
		t.Fatal("pressed with no fresh call")
	}
	c.Close(websocket.StatusNormalClosure, "")
	waitFor(t, func() bool { b.mu.Lock(); defer b.mu.Unlock(); return len(b.conns) == 0 })
	if kicks.Load() == 0 {
		t.Fatal("the call changed without a kick")
	}
}

// Anything that is not a clean report is dropped.
func TestBadReportsAreDropped(t *testing.T) {
	b := New([]string{ExtensionID}, nil)
	b.now = func() time.Time { return t0 }
	cn := &conn{send: make(chan []byte, 4)}
	b.conns[cn] = true
	b.receive(cn, []byte(`{"type":"state","session":"1","app":"meet","url":"https://meet.google.com/abc-defg-hij","joined":true,"mic":"off"}`))
	for _, bad := range []string{
		`{"type":"state","session":"1","app":"meet","url":"https://evil.example/","joined":true}`,
		`{"type":"state","session":"1","app":"meet","url":"https://meet.google.com/abc-defg-hij","mic":"loud"}`,
		`{"type":"state","session":"1","app":"zoom","url":"https://meet.google.com/abc-defg-hij"}`,
		`{"type":"state","session":"1","app":"teams","url":"https://teams.microsoft.com.evil.example/"}`,
		`{"type":"press","control":"leave"}`,
		`not json`,
	} {
		b.receive(cn, []byte(bad))
	}
	if got, _ := b.Call(); got.App != "meet" || got.Mic != "off" {
		t.Fatalf("a bad report got through: %+v", got)
	}
}

// Two browsers: the one in a call wins, and one that closes its last call tab does not blank the other's call.
// Presses go to the browser with the call. A fifth connection is refused, and a flood is cut off.
func TestTwoBrowsers(t *testing.T) {
	b := New([]string{ExtensionID}, nil)
	now := t0
	b.now = func() time.Time { return now }
	dia, chrome := &conn{send: make(chan []byte, 4)}, &conn{send: make(chan []byte, 4)}
	b.conns[dia], b.conns[chrome] = true, true
	b.receive(dia, []byte(`{"type":"state","session":"1","app":"meet","url":"https://meet.google.com/abc-defg-hij","joined":true,"mic":"on","hand":"down"}`))
	now = now.Add(time.Second)
	b.receive(chrome, []byte(`{"type":"state","session":"1","app":"teams","url":"https://teams.microsoft.com/v2/","joined":false}`))
	if got, _ := b.Call(); got.App != "meet" {
		t.Fatalf("the joined call lost to a lobby: %+v", got)
	}
	now = now.Add(time.Second)
	b.receive(chrome, []byte(`{"type":"state","url":""}`))
	if got, ok := b.Call(); !ok || got.App != "meet" {
		t.Fatalf("closing a tab in one browser blanked the other: %+v %v", got, ok)
	}
	if err := b.Press(apps.Hand); err != nil || len(dia.send) != 1 || len(chrome.send) != 0 {
		t.Fatalf("press went astray: %v dia %d chrome %d", err, len(dia.send), len(chrome.send))
	}

	for i := 0; i < 2; i++ {
		b.conns[&conn{send: make(chan []byte, 4)}] = true
	}
	srv := httptest.NewServer(b)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/meet", "chrome-extension://"+ExtensionID); err == nil {
		t.Fatal("a fifth connection was taken")
	}

	flood := &conn{send: make(chan []byte, 4)}
	b2 := New([]string{ExtensionID}, nil)
	b2.now = func() time.Time { return t0 }
	b2.conns[flood] = true
	for i := 0; i < maxPerSecond; i++ {
		b2.receive(flood, []byte(`{"type":"state","session":"1","app":"meet","url":"https://meet.google.com/abc-defg-hij","mic":"on"}`))
	}
	b2.receive(flood, []byte(`{"type":"state","session":"1","app":"meet","url":"https://meet.google.com/abc-defg-hij","mic":"off"}`))
	if got, _ := b2.Call(); got.Mic != "on" {
		t.Fatalf("the flood went on: %+v", got)
	}
	b2.now = func() time.Time { return t0.Add(time.Second) }
	b2.receive(flood, []byte(`{"type":"state","session":"1","app":"meet","url":"https://meet.google.com/abc-defg-hij","mic":"off"}`))
	if got, _ := b2.Call(); got.Mic != "off" {
		t.Fatalf("the next second was cut off too: %+v", got)
	}
}
