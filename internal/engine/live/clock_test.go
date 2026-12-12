package live

import (
	"strings"
	"testing"
	"time"
)

// The hub's own clock carries no monotonic reading, so an age it hands out (a source's, a read's) counts the time the
// Mac slept: Go measures two times that both carry the reading on a clock that stops in sleep.
func TestTheHubsClockCountsSleep(t *testing.T) {
	h, err := New(Config{Home: t.TempDir(), NoPoll: true})
	if err != nil {
		t.Fatal(err)
	}
	if now := h.cfg.Now(); strings.Contains(now.String(), " m=") {
		t.Fatalf("the hub's clock carries a monotonic reading: %s", now)
	}
	// A read stamped by the hub and a later now: the difference is wall time.
	h.mark("github", true, nil)
	at := h.sources["github"].At
	if strings.Contains(at.String(), " m=") {
		t.Fatalf("a read's time carries a monotonic reading: %s", at)
	}
	if d := time.Since(at); d < 0 || d > time.Minute {
		t.Fatalf("a read just now is %v old", d)
	}
}
