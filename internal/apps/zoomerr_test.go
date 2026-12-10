package apps

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// Accessibility is asked for only when macOS says assistive access was refused. System Events gives -1719 both for
// that and for "Invalid index" (a menu or item that is not there), and Invalid index read as ACCESSIBILITY told him
// to add Stream Deck to Accessibility and held the next read back a minute (audit 2026-12-08).
func TestOnlyARefusedAssistiveAccessAsksForAccessibility(t *testing.T) {
	for in, want := range map[string]string{
		"execution error: System Events got an error: osascript is not allowed assistive access. (-1719)":                   "ACCESSIBILITY",
		"execution error: System Events got an error: osascript is not allowed assistive access. (-25211)":                  "ACCESSIBILITY",
		"execution error: System Events got an error: Can't get menu bar 1 of process \"zoom.us\". Invalid index. (-1719)":  "FAILED",
		"execution error: Not authorized to send Apple events to System Events. (-1743)":                                    "ALLOW",
		"execution error: System Events got an error: Can't get menu item \"Mute audio\" of menu 1. Invalid index. (-1719)": "FAILED",
	} {
		if got := refusal([]byte(in), errors.New("exit status 1")); got != want {
			t.Errorf("refusal(%q) = %s, want %s", in, got, want)
		}
	}
}

// A Zoom read cut off by its time limit is most likely waiting on macOS's question about controlling System Events
// (the first read on a Mac): it says ASKING, so the key can point at the question, not CAN'T READ IT (audit
// 2026-12-08). It is not a refusal: the next read comes as soon as usual.
func TestAZoomReadCutOffByTheLimitSaysAsking(t *testing.T) {
	p := newPoller(&fake{}, "")
	p.run = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if strings.HasSuffix(name, "pgrep") {
			return []byte("123\n"), nil // a Zoom meeting is on
		}
		<-ctx.Done() // osascript waits on the question until the limit stops it
		return nil, ctx.Err()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond) // stands in for the 6 s limit
	defer cancel()
	_, refused := p.readCall(ctx, t0)
	if c := p.State().Call; c.Err != "ASKING" || refused {
		t.Fatalf("a read cut off by the limit: err %q, refused %v; want ASKING, not refused", c.Err, refused)
	}
}
