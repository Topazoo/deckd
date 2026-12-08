package actions

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/layout"
)

// The Mac's microphone: a tap mutes it (input level 0) and writes down the level it had; the next tap puts that level
// back. It is the Mac's own input level, so it works with any call app: a Slack huddle, the Teams app, a call the
// deck does not know about.

func init() {
	Register("macMic", Handler{Effect: Go, Run: macMic})
}

// micBack is the level an unmute restores when none was written down (a mute made outside the deck).
const micBack = 75

func macMic(ctx context.Context, e *Env, _ layout.Action) Result {
	run := apps.Runner(e.Run.Output)
	now, err := apps.ReadMic(ctx, run)
	if err != nil {
		return Result{Word: "NO MIC", Out: err.Error()}
	}
	want := 0
	if now.Volume == 0 {
		want = e.micSaved()
	}
	cmd := []string{"/usr/bin/osascript", "-e", "set volume input volume " + strconv.Itoa(want)}
	if e.DryRun {
		return Result{OK: true, Word: "DRY RUN", Cmd: cmd}
	}
	if want == 0 {
		e.saveMic(now.Volume) // before muting: a failed write must not lose the level
	}
	got, err := apps.SetMic(ctx, run, want)
	if e.Apps != nil {
		e.Apps.Refresh("mic")
	}
	if err != nil {
		return Result{Word: "FAILED", Cmd: cmd, Out: err.Error()}
	}
	if got.Volume == 0 {
		return Result{OK: true, Word: "MUTED", Cmd: cmd}
	}
	return Result{OK: true, Word: "MIC ON", Cmd: cmd}
}

// micPath is where the level before a mute is written down, beside the keep-awake file.
func (e *Env) micPath() string {
	if e.AwakePath == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(e.AwakePath), "mic.json")
}

func (e *Env) micSaved() int {
	p := e.micPath()
	if p == "" {
		return micBack
	}
	b, err := os.ReadFile(p) // #nosec G304 -- the deck's own file beside awake.json
	var rec struct {
		Volume int `json:"volume"`
	}
	if err != nil || json.Unmarshal(b, &rec) != nil || rec.Volume <= 0 || rec.Volume > 100 {
		return micBack
	}
	return rec.Volume
}

func (e *Env) saveMic(v int) {
	p := e.micPath()
	if p == "" || v <= 0 {
		return
	}
	b, _ := json.Marshal(struct {
		Volume int `json:"volume"`
	}{v})
	tmp := p + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, p)
	}
}
