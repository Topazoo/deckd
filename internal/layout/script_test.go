package layout

import (
	"github.com/topazoo/deckd/internal/face"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/scripts"
)

// A script key whose only action is a hold had no tap at all, so a tap did nothing and nothing said to hold.
func TestAHoldOnlyScriptKeySaysToHold(t *testing.T) {
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	cfg := &config.Config{Scripts: map[string]config.Script{
		"nightly": {Command: []string{"/bin/echo"}, Hold: &config.ScriptHold{Run: []string{"/bin/echo"}, Label: "nightly build"}},
		"slow":    {Command: []string{"/bin/echo"}, Hold: &config.ScriptHold{Run: []string{"/bin/echo"}, Ms: 2500}},
	}}
	ready := scripts.Result{Out: scripts.Output{Name: "READY", Armed: true}, OK: true, At: now, Good: now}
	in := Input{Now: now, Cfg: cfg, Ext: map[string]any{"script:nightly": ready, "script:slow": ready}}
	for name, want := range map[string]string{"nightly": "HOLD FOR 1 SECOND TO RUN NIGHTLY BUILD", "slow": "HOLD FOR 2.5 SECONDS TO RUN SLOW"} {
		k := scriptKey(in, name)
		if k.Hold == nil {
			t.Fatalf("%s: an armed script with a hold has no hold", name)
		}
		if k.Tap == nil || k.Tap.Kind != "say" || strings.Join(k.Tap.Lines, " ") != want {
			t.Fatalf("%s: a tap does %+v, want it to say %q", name, k.Tap, want)
		}
	}
}

// A script that prints an icon or a picture is drawn as a button with it: its name as the words, its state as the
// line. A picture address deckd does not read is left out, and the key stays as it was.
func TestAScriptKeyShowsItsIconOrPicture(t *testing.T) {
	now := time.Date(2026, 12, 12, 6, 0, 0, 0, time.UTC)
	cfg := &config.Config{Scripts: map[string]config.Script{"deploy": {Command: []string{"/bin/echo"}}}}
	key := func(o scripts.Output) Key {
		in := Input{Now: now, Cfg: cfg, Ext: map[string]any{"script:deploy": scripts.Result{Out: o, OK: true, At: now, Good: now}}}
		return scriptKey(in, "deploy")
	}
	k := key(scripts.Output{Name: "api prod", State: "GREEN", Lane: "ok", Icon: "cloud"})
	if f := k.Face; f.Kind != face.Tile || f.Icon != "cloud" || f.Name != "api prod" || f.State != "GREEN" || f.Lane != face.OK {
		t.Fatalf("with an icon: %+v", f)
	}
	k = key(scripts.Output{Name: "status", Image: "~/art/status.png"})
	if f := k.Face; f.Kind != face.Tile || f.Image != "~/art/status.png" || f.Icon != "" {
		t.Fatalf("with a picture: %+v", f)
	}
	k = key(scripts.Output{Name: "status", Image: "status.png"})
	if f := k.Face; f.Kind != face.Object || f.Image != "" {
		t.Fatalf("a relative picture is not read: %+v", f)
	}
	k = key(scripts.Output{Head: "DEPLOY", Name: "api prod"})
	if k.Face.Kind != face.Object || k.Face.Head != "DEPLOY" {
		t.Fatalf("no icon or picture: as before, %+v", k.Face)
	}
}

// A script may name its colour as the protocol does or as the libraries do: turn or your-turn, stall or stuck.
func TestAScriptNamesItsColourEitherWay(t *testing.T) {
	now := time.Date(2026, 12, 12, 6, 0, 0, 0, time.UTC)
	cfg := &config.Config{Scripts: map[string]config.Script{"deploy": {Command: []string{"/bin/echo"}}}}
	for lane, want := range map[string]face.Lane{"turn": face.Turn, "your-turn": face.Turn, "stuck": face.Stall, "done": face.OK,
		"warning": face.Warn, "notice": face.Notice, "idle": face.Quiet} {
		in := Input{Now: now, Cfg: cfg, Ext: map[string]any{"script:deploy": scripts.Result{Out: scripts.Output{Name: "x", Lane: lane}, OK: true, At: now, Good: now}}}
		if got := scriptKey(in, "deploy").Face.Lane; got != want {
			t.Errorf("%s: %q, want %q", lane, got, want)
		}
	}
}
