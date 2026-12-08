package actions

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/config"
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

// A key that said MAC MIC MUTED only unmutes, and one that said MAC MIC ON only mutes, even when the level changed
// after the deck last read it: the press does what the key said.
func TestMacMicDoesWhatItsKeySaid(t *testing.T) {
	env, level := micEnv(t, 40) // unmuted on the Mac since the deck read 0
	unmute := layout.Action{Kind: "macMic", Text: "on", Label: "unmute the Mac's microphone"}
	if out := env.Perform(context.Background(), unmute, false); !out.OK || out.Word != "MIC ON" || *level != 40 {
		t.Fatalf("an unmute press on a mic already on: %+v, level %d", out, *level)
	}
	env2, level2 := micEnv(t, 0) // muted on the Mac since the deck read 40
	mute := layout.Action{Kind: "macMic", Text: "off", Label: "mute the Mac's microphone"}
	if out := env2.Perform(context.Background(), mute, false); !out.OK || out.Word != "MUTED" || *level2 != 0 {
		t.Fatalf("a mute press on a mic already muted: %+v, level %d", out, *level2)
	}
	if out := env2.Perform(context.Background(), unmute, false); !out.OK || out.Word != "MIC ON" || *level2 != micBack {
		t.Fatalf("an unmute press on a muted mic: %+v, level %d", out, *level2)
	}
}

// A press with nothing to do still re-reads the key's level: the Mac was unmuted in System Settings since the deck read
// it as muted, so the key said MAC MIC MUTED; the press finds the mic on and, with no refresh, the key went on saying
// MUTED until the next read 10 seconds later.
func TestMacMicPressWithNothingToDoRereadsTheKey(t *testing.T) {
	env, level := micEnv(t, 0)
	cfg := &config.Config{Browser: "Dia"}
	desk := apps.New(cfg, apps.Runner(env.Run.Output), nil, nil).Only("mic")
	env.Apps = desk
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go desk.Run(ctx)
	waitMic := func(want int) bool {
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			if m := desk.State().MacMic; m.Known && m.Volume == want {
				return true
			}
		}
		return false
	}
	if !waitMic(0) {
		t.Fatalf("the first read: %+v", desk.State().MacMic)
	}
	*level = 40 // unmuted outside the deck
	unmute := layout.Action{Kind: "macMic", Text: "on", Label: "unmute the Mac's microphone"}
	if out := env.Perform(ctx, unmute, false); !out.OK || out.Word != "MIC ON" {
		t.Fatalf("press: %+v", out)
	}
	if !waitMic(40) {
		t.Fatalf("3 seconds after the press the key still reads %+v (the next read is 10 seconds out)", desk.State().MacMic)
	}
}
