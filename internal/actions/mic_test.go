package actions

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/topazoo/deckd/internal/layout"
)

// A fake Mac input level: osascript reads it, and "set volume input volume N" sets it.
func micEnv(t *testing.T, level int) (*Env, *int) {
	t.Helper()
	env, _ := testEnv(t)
	env.AwakePath = filepath.Join(t.TempDir(), "awake.json")
	env.Run.Output = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		for i, a := range args {
			if v, ok := strings.CutPrefix(a, "set volume input volume "); ok && i > 0 && args[i-1] == "-e" {
				level, _ = strconv.Atoi(v)
			}
		}
		return []byte(strconv.Itoa(level) + "\n"), nil
	}
	return env, &level
}

func TestMacMicMutesAndPutsTheLevelBack(t *testing.T) {
	env, level := micEnv(t, 27)
	tap := layout.Action{Kind: "macMic", Label: "mute the Mac's microphone"}
	if out := env.Perform(context.Background(), tap, false); !out.OK || out.Word != "MUTED" || *level != 0 {
		t.Fatalf("a tap mutes: %+v, level %d", out, *level)
	}
	if out := env.Perform(context.Background(), tap, false); !out.OK || out.Word != "MIC ON" || *level != 27 {
		t.Fatalf("the next tap puts 27 back: %+v, level %d", out, *level)
	}
	// Muted outside the deck, with nothing written down: a sensible level comes back.
	env2, level2 := micEnv(t, 0)
	if out := env2.Perform(context.Background(), tap, false); !out.OK || *level2 != micBack {
		t.Fatalf("an outside mute: %+v, level %d", out, *level2)
	}
}

func TestMacMicWithNoInputDevice(t *testing.T) {
	env, _ := testEnv(t)
	env.Run.Output = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return []byte("missing value\n"), nil
	}
	if out := env.Perform(context.Background(), layout.Action{Kind: "macMic"}, false); out.OK || out.Word != "NO MIC" {
		t.Fatalf("no input device: %+v", out)
	}
}
