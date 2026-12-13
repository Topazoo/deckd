package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// The hand-over: when deckd starts itself again, the Stream Deck devices showing another profile go to the next run,
// which then leaves them alone (device.Config.LeaveAlone). A start by the Stream Deck app finds no hand-over and asks
// for deckd's profile as before.

const (
	handOverFile  = "handover.json"
	handOverFresh = 2 * time.Minute // the app starts deckd again within seconds; an older file is from another start
)

type handOver struct {
	At      time.Time `json:"at"`
	Devices []string  `json:"devices"`
}

// saveHandOver writes the devices on another profile for the next run, readable only by you.
func saveHandOver(dir string, devices []string, now time.Time) {
	b, err := json.Marshal(handOver{At: now, Devices: devices})
	if err != nil || os.MkdirAll(dir, 0o700) != nil {
		return
	}
	tmp := filepath.Join(dir, handOverFile+".tmp")
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, filepath.Join(dir, handOverFile))
	}
}

// takeHandOver reads the last run's hand-over and removes it: nothing when there is none, or it is not fresh.
func takeHandOver(dir string, now time.Time) []string {
	p := filepath.Join(dir, handOverFile)
	b, err := os.ReadFile(p) // #nosec G304 -- deckd's own state folder
	_ = os.Remove(p)
	if err != nil {
		return nil
	}
	var h handOver
	if json.Unmarshal(b, &h) != nil || now.Sub(h.At) > handOverFresh || h.At.Sub(now) > time.Minute {
		return nil
	}
	if len(h.Devices) > 16 {
		h.Devices = h.Devices[:16]
	}
	return h.Devices
}
