package device

import (
	"errors"
	"testing"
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
