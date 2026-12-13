package device

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// Backlog counts the messages still queued for the app, which a moving key's frame waits on; a full queue refuses.
func TestBacklogCountsWhatWaitsForTheApp(t *testing.T) {
	k := &Conn{out: make(chan []byte, 2)}
	if k.Backlog() != 0 {
		t.Fatalf("empty queue: backlog %d", k.Backlog())
	}
	for i := range 2 {
		if err := k.Send(map[string]any{"event": "setImage", "n": i}); err != nil {
			t.Fatal(err)
		}
	}
	if k.Backlog() != 2 {
		t.Fatalf("two queued: backlog %d", k.Backlog())
	}
	if err := k.Send(map[string]any{"event": "setImage"}); !errors.Is(err, ErrFull) {
		t.Fatalf("a full queue took another message: %v", err)
	}
	<-k.out
	if k.Backlog() != 1 {
		t.Fatalf("one written: backlog %d", k.Backlog())
	}
}

// A write the app does not take in time closes the socket and is kept as a stall, so the run can end in a way that makes
// the app start deckd again (status 2) rather than a plain stop that leaves the deck dark.
func TestAFailedWriteIsKept(t *testing.T) {
	was := writeTimeout
	writeTimeout = 200 * time.Millisecond
	defer func() { writeTimeout = was }()
	stop := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		_, _, _ = c.Read(r.Context()) // the register message; then the app takes nothing more
		<-stop
		_ = c.CloseNow()
	}))
	defer srv.Close()
	defer close(stop)
	port, _ := strconv.Atoi(srv.URL[strings.LastIndex(srv.URL, ":")+1:])
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	k, err := Dial(ctx, port, "registerPlugin", "TEST-UUID")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = k.Read(ctx, func(Event) {}) }()
	big := strings.Repeat("x", 256<<10)
	for k.Stalled() == nil && ctx.Err() == nil {
		_ = k.Send(map[string]any{"event": "setImage", "payload": big})
		time.Sleep(2 * time.Millisecond)
	}
	if k.Stalled() == nil {
		t.Fatal("no write failed while the app took nothing")
	}
}

// A socket the app closes itself, as it does when it quits or stops the plugin, is not a stall: the run ends as before.
func TestAClosedSocketIsNotAStall(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		_, _, _ = c.Read(r.Context())
		_ = c.CloseNow()
	}))
	defer srv.Close()
	port, _ := strconv.Atoi(srv.URL[strings.LastIndex(srv.URL, ":")+1:])
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	k, err := Dial(ctx, port, "registerPlugin", "TEST-UUID")
	if err != nil {
		t.Fatal(err)
	}
	read := make(chan struct{})
	go func() { _ = k.Read(ctx, func(Event) {}); close(read) }()
	for end := time.Now().Add(300 * time.Millisecond); time.Now().Before(end); time.Sleep(time.Millisecond) {
		_ = k.Send(map[string]any{"event": "setImage", "payload": strings.Repeat("x", 64<<10)})
	}
	<-read
	if err := k.Stalled(); err != nil {
		t.Fatalf("the app closing the socket counted as a stall: %v", err)
	}
}
