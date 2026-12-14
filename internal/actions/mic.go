package actions

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"sync"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/layout"
)

// The Mac's microphone: a tap mutes it (input level 0) and writes down the level it had; the next tap puts that level
// back. It is the Mac's own input level, so it works with any call app: a Slack huddle, the Teams app, a call the
// deck does not know about.
//
// The action's Text says which way the key promised: "on" only unmutes and "off" only mutes, so a press does what
// its key said even when the level changed since the deck last read it (the level is read every 10 seconds). An
// empty Text flips whatever the level is now.

func init() {
	Register("macMic", Handler{Effect: Go, Run: macMic})
}

// micBack is the level an unmute restores when none was written down (a mute made outside the deck).
const micBack = 75

func macMic(ctx context.Context, e *Env, a layout.Action) Result {
	if e.Cfg != nil && e.Cfg.Console {
		return e.consoleMic(a, apps.SystemAudio)
	}
	run := apps.Runner(e.Run.Output)
	now, err := apps.ReadMic(ctx, run)
	if err != nil {
		return Result{Word: "NO MIC", Out: err.Error()}
	}
	if e.Apps != nil {
		// Every press re-reads the key's level, the ones with nothing to do too: a key drawn from a stale read (the
		// mic unmuted in System Settings since) would otherwise keep showing MUTED for up to 10 seconds.
		defer e.Apps.Refresh("mic")
	}
	switch {
	case a.Text == "on" && now.Volume > 0:
		return Result{OK: true, Word: "MIC ON"} // already on: nothing to do
	case a.Text == "off" && now.Volume == 0:
		return Result{OK: true, Word: "MUTED"}
	}
	want := 0
	if now.Volume == 0 {
		want, _ = savedGain(e.micPath(""))
	}
	cmd := []string{"/usr/bin/osascript", "-e", "set volume input volume " + strconv.Itoa(want)}
	if e.DryRun {
		return Result{OK: true, Word: "DRY RUN", Cmd: cmd}
	}
	if want == 0 {
		saveGain(e.micPath(""), now.Volume)
	}
	got, err := apps.SetMic(ctx, run, want)
	if err != nil {
		return Result{Word: "FAILED", Cmd: cmd, Out: err.Error()}
	}
	if got.Volume == 0 {
		return Result{OK: true, Word: "MUTED", Cmd: cmd}
	}
	return Result{OK: true, Word: "MIC ON", Cmd: cmd}
}

// The original AppleScript path had no device identity. Keep that record
// intact and never apply its gain to a potentially different Core Audio input.
func (e *Env) micPath(device string) string {
	if e.AwakePath == "" {
		return ""
	}
	name := "mic.json"
	if device != "" {
		name = "mic-" + apps.InputGainKey(device) + ".json"
	}
	return filepath.Join(filepath.Dir(e.AwakePath), name)
}

type micRecord struct {
	Volume int `json:"volume"`
}

// An outside mute has no saved gain. A broken or unreadable record is
// different: the console should not silently substitute a louder setting.
func savedGain(p string) (int, bool) {
	if p == "" {
		return micBack, true
	}
	b, err := os.ReadFile(p) // #nosec G304 -- the deck's own file beside awake.json
	if os.IsNotExist(err) {
		return micBack, true
	}
	var rec micRecord
	if err != nil || json.Unmarshal(b, &rec) != nil || rec.Volume <= 0 || rec.Volume > 100 {
		return micBack, false
	}
	return rec.Volume, true
}

func saveGain(p string, v int) bool {
	if p == "" || v <= 0 || v > 100 {
		return false
	}
	f, err := os.CreateTemp(filepath.Dir(p), ".mic-*")
	if err != nil {
		return false
	}
	err = json.NewEncoder(f).Encode(micRecord{Volume: v})
	if closeErr := f.Close(); err == nil && closeErr == nil && os.Rename(f.Name(), p) == nil {
		return true
	}
	_ = os.Remove(f.Name())
	return false
}

// Several decks and keys can control the same default input. Serialize the
// whole read, guarded write, readback and save across all of them.
var consoleMicMu sync.Mutex

// The Mac mute target is frozen on key-down. A second release while the old
// face is still visible cannot undo the first change.
func (e *Env) consoleMic(a layout.Action, read func(string, string, int) (apps.MacMic, error)) Result {
	consoleMicMu.Lock()
	defer consoleMicMu.Unlock()
	if e.Apps != nil {
		defer e.Apps.Refresh("mic")
		if a.ID == "no-call" {
			c := e.Apps.State().Call
			if c.Multiple() || c.Joined {
				return Result{Word: "CALL CHANGED"}
			}
		}
	}
	if a.Text != "on" && a.Text != "off" {
		return Result{Word: "CHECK INPUT"}
	}
	m, err := read("", "", 0)
	if err != nil {
		return Result{Word: err.Error()}
	}
	useSwitch := m.MuteWritable && (m.InputMute == "on" || m.InputMute == "off")
	if !m.Known && !useSwitch || m.Known && (m.Volume < 0 || m.Volume > 100) {
		return Result{Word: "NO GAIN"}
	}
	if m.InputMute == "on" && !useSwitch {
		return Result{Word: "DEVICE MUTED"}
	}
	if m.DeviceID == "" || !useSwitch && !m.GainWritable {
		return Result{Word: "READ ONLY"}
	}
	if a.InputTarget != m.DeviceID {
		return Result{Word: "INPUT CHANGED"}
	}
	zero := m.Known && m.Volume == 0
	if (a.Text == "off") == (m.InputMute == "on" || zero) {
		return Result{OK: true, Word: "ALREADY"}
	}
	if zero && !m.GainWritable {
		return Result{Word: "READ ONLY"}
	}
	if e.DryRun {
		return Result{OK: true, Word: "DRY RUN"}
	}
	path := e.micPath(m.DeviceID)
	// Restore a zero level only on an explicit unmute, and while the device
	// is still muted. A failed restore must never release its mute switch.
	if zero || !useSwitch {
		op, want := a.Text, 0
		if zero {
			var ok bool
			if want, ok = savedGain(path); !ok {
				return Result{Word: "CHECK LEVEL", Out: "unreadable saved input gain"}
			}
			if m.InputMute == "on" {
				op = "restore"
			}
		}
		got, err := read(m.DeviceID, op, want)
		if err != nil {
			return Result{Word: err.Error()}
		}
		if got.DeviceID != m.DeviceID {
			return Result{Word: "INPUT CHANGED"}
		}
		if !got.Known || got.Volume != want {
			return Result{Word: "CHECK LEVEL"}
		}
		if op == "restore" {
			if got.InputMute != "on" || !got.MuteWritable {
				return Result{Word: "CHECK MUTE"}
			}
			m = got
		} else {
			if got.InputMute == "on" {
				return Result{Word: "DEVICE MUTED"}
			}
			if want == 0 && !saveGain(path, m.Volume) {
				return Result{OK: true, Word: "GAIN 0%", Lines: []string{"GAIN 0%", "NOT SAVED"}}
			}
			if got.InputMute != "off" {
				return Result{OK: true, Word: "GAIN " + strconv.Itoa(got.Volume) + "%"}
			}
			if got.Volume == 0 {
				return Result{OK: true, Word: "MUTED"}
			}
			return Result{OK: true, Word: "MIC ON"}
		}
	}
	// A writable device switch is preferable to changing gain. Allow devices
	// that expose a switch alone, without pretending to know their gain.
	op, bit, level := "mute", "on", -1
	if a.Text == "on" {
		op, bit = "unmute", "off"
	}
	if m.Known {
		level = m.Volume
	}
	got, err := read(m.DeviceID, op, level)
	if err != nil {
		return Result{Word: err.Error()}
	}
	if got.DeviceID != m.DeviceID {
		return Result{Word: "INPUT CHANGED"}
	}
	if got.InputMute != bit {
		return Result{Word: "CHECK MUTE"}
	}
	if bit == "on" {
		if m.Known && !saveGain(path, m.Volume) && got.Known && got.Volume == 0 {
			return Result{OK: true, Word: "MUTED", Lines: []string{"MUTED", "GAIN NOT SAVED"}}
		}
		return Result{OK: true, Word: "MUTED"}
	}
	if m.Known && (!got.Known || got.Volume != m.Volume) || got.Known && got.Volume == 0 {
		return Result{Word: "CHECK LEVEL"}
	}
	return Result{OK: true, Word: "UNMUTED"}
}
