package layout

import (
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
)

// A Meet call in Safari that the deck may not read (Accessibility off) says so as an unreadable Zoom call does, but
// names Safari, and a tap opens the Accessibility setting.
func TestASafariCallWithoutAccessibility(t *testing.T) {
	x := inp(t, snapOf(), NewMemory())
	x.Apps.Call = apps.Call{App: "meet", Browser: "Safari", Err: "ACCESSIBILITY", Since: x.Now.Add(-time.Minute)}
	k := Layout(x)
	if k[13].Face.Name != "LET THE DECK WORK SAFARI" || k[13].Tap == nil || k[13].Tap.Kind != "settings" || k[13].Tap.Text != "accessibility" {
		t.Fatalf("the camera's place: %+v %+v", k[13].Face, k[13].Tap)
	}
	x.Apps.Call.Browser, x.Apps.Call.App = "", "zoom"
	if k := Layout(x); k[13].Face.Name != "LET THE DECK WORK ZOOM" {
		t.Fatalf("zoom: %+v", k[13].Face)
	}
}
