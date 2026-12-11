package actions

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/layout"
)

// granolaEnv is an action environment with a Granola that is installed or not, and records once open has run (or at
// once, or never). Every command run is in the returned list.
func granolaEnv(t *testing.T, installed bool, records string, known bool) (*Env, *[]string) {
	t.Helper()
	env, _ := testEnv(t)
	var ran []string
	var opened atomic.Bool
	env.Run.Output = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		ran = append(ran, name+" "+strings.Join(args, " "))
		opened.Store(true)
		return nil, nil
	}
	app := filepath.Join(t.TempDir(), "Granola.app")
	if installed {
		if err := os.Mkdir(app, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	desk := apps.New(env.Cfg, apps.Runner(env.Run.Output), nil, nil).Only("granola")
	desk.SetGranolaPlaces([]string{app})
	desk.SetAudio(func() ([]string, bool) {
		if records == "always" || records == "after open" && opened.Load() {
			return []string{"com.granola.app.helper"}, known
		}
		return []string{"com.google.Chrome.helper"}, known
	})
	env.Apps = desk
	return env, &ran
}

// A hold starts a recording with Granola's own link and answers RECORDING once Granola takes audio input. A tap
// never starts one, nor does a hold while Granola records (no second note), a dry run, or a Mac without Granola.
func TestGranolaRecordsOnAHoldOnly(t *testing.T) {
	ctx := context.Background()
	rec := layout.Action{Kind: "granola", Label: "record in Granola"}
	start := "/usr/bin/open -g granola://new-document"

	env, ran := granolaEnv(t, true, "after open", true)
	if o := env.Perform(ctx, rec, false); o.Word != "HOLD IT" || len(*ran) != 0 {
		t.Fatalf("a tap: %+v, ran %q", o, *ran)
	}
	if o := env.Perform(ctx, rec, true); !o.OK || o.Word != "RECORDING" || len(*ran) != 1 || (*ran)[0] != start {
		t.Fatalf("a hold: %+v, ran %q", o, *ran)
	}

	env, ran = granolaEnv(t, true, "always", true)
	if o := env.Perform(ctx, rec, true); !o.OK || o.Word != "RECORDING" || len(*ran) != 0 {
		t.Fatalf("a hold while Granola records: %+v, ran %q", o, *ran)
	}
	env, ran = granolaEnv(t, false, "never", true)
	if o := env.Perform(ctx, rec, true); o.OK || o.Word != "NO GRANOLA" || len(*ran) != 0 {
		t.Fatalf("no Granola: %+v, ran %q", o, *ran)
	}
	env, ran = granolaEnv(t, true, "after open", true)
	env.DryRun = true
	if o := env.Perform(ctx, rec, true); !o.OK || o.Word != "DRY RUN" || len(*ran) != 0 {
		t.Fatalf("a dry run: %+v, ran %q", o, *ran)
	}

	granolaWait = 300 * time.Millisecond
	t.Cleanup(func() { granolaWait = 6 * time.Second })
	env, ran = granolaEnv(t, true, "never", true)
	if o := env.Perform(ctx, rec, true); !o.OK || o.Word != "STARTING" || len(*ran) != 1 {
		t.Fatalf("Granola slow to record: %+v, ran %q", o, *ran)
	}
	env, ran = granolaEnv(t, true, "never", false)
	if o := env.Perform(ctx, rec, true); !o.OK || o.Word != "STARTED" || len(*ran) != 1 {
		t.Fatalf("a Mac that cannot say who records: %+v, ran %q", o, *ran)
	}

	env, ran = granolaEnv(t, true, "always", true)
	if o := env.Perform(ctx, layout.Action{Kind: "granolaFront", Label: "go to Granola"}, false); !o.OK || len(*ran) != 1 ||
		(*ran)[0] != "/usr/bin/open -b com.granola.app" {
		t.Fatalf("a tap on GRANOLA RECORDING: %+v, ran %q", o, *ran)
	}
}
