//go:build darwin && cgo

package apps

import (
	"context"
	"errors"
	"os"
	"testing"
)

// Safari's real windows through Accessibility, only when asked (DECKD_AX_LIVE=1): it reads, never presses. A title
// no window has is errNoAXWindow; with DECKD_AX_TITLE naming a Meet window on show, its buttons are listed.
func TestSafariThroughAccessibility(t *testing.T) {
	if os.Getenv("DECKD_AX_LIVE") != "1" {
		t.Skip("reads Safari's windows: run with DECKD_AX_LIVE=1")
	}
	p := New(nil, nil, nil, nil)
	pid, ok := p.safariPid(context.Background())
	if !ok {
		t.Skip("Safari is not running")
	}
	if _, err := axLabels(pid, "no window is called this \x01"); !errors.Is(err, errNoAXWindow) {
		t.Fatalf("a title no window has: %v (ErrAccessibility: this process may not use Accessibility)", err)
	}
	if title := os.Getenv("DECKD_AX_TITLE"); title != "" {
		labels, err := axLabels(pid, title)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%d buttons: %q", len(labels), labels)
		if c := callFromLabels("meet", labels); c.Mic == "" || !c.Joined {
			t.Errorf("no mic or leave button read: %+v", c)
		}
	}
}
