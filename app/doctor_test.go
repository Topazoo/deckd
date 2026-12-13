package app

import (
	"strings"
	"testing"

	"github.com/topazoo/deckd/internal/device"
)

// Doctor passes while any device shows deckd's keys: a second device on another profile is noted, not a failure (it
// once failed doctor for a device deckd never draws on). With no device on deckd, each says what to pick.
func TestProfileVerdicts(t *testing.T) {
	ours := device.DeviceProfile{Device: "Stream Deck", Profile: "deckd", Found: true, Keys: 15}
	other := device.DeviceProfile{Device: "Stream Deck XL", Profile: "Default", Found: true}
	broken := device.DeviceProfile{Device: "Stream Deck Mini", Profile: "Half", Found: true, Err: `profile "Half" names no current page`}

	v := profileVerdicts([]device.DeviceProfile{other, ours, broken})
	for i, want := range []string{"deckd draws on Stream Deck", "with 15 deckd keys", "deckd draws on Stream Deck"} {
		if !v[i].ok || !strings.Contains(v[i].detail, want) {
			t.Errorf("with deckd on one device, line %d: %+v, want ok and %q", i, v[i], want)
		}
	}

	v = profileVerdicts([]device.DeviceProfile{other, broken})
	if v[0].ok || !strings.Contains(v[0].detail, "has no deckd keys") || v[1].ok || !strings.Contains(v[1].detail, "could not be read") {
		t.Errorf("with deckd on no device: %+v", v)
	}

	// Another plugin's action on two of deckd's places: doctor names them, and that BACK is lost at place 1.
	shared := device.DeviceProfile{Device: "Stream Deck", Profile: "deckd", Found: true, Keys: 13, Missing: []int{1, 15}}
	v = profileVerdicts([]device.DeviceProfile{shared})
	if !v[0].ok || !strings.Contains(v[0].detail, "places 1 and 15 hold something else, where deckd draws nothing (BACK is at place 1 on every page)") {
		t.Errorf("a shared profile: %+v", v[0])
	}
}
