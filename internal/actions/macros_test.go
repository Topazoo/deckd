package actions

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/dockerview"
	"github.com/topazoo/deckd/internal/layout"
	"github.com/topazoo/deckd/internal/prinbox"
)

func macroFixture(t *testing.T) (*Env, *[]call, *prinbox.Snapshot) {
	t.Helper()
	e, calls := testEnv(t)
	e.Cfg.Console = true
	now := time.Now()
	e.Now = func() time.Time { return now }
	g := &prinbox.Snapshot{Authored: prinbox.List{At: now, Rows: []prinbox.PR{{Repo: "org/api", Title: "Private title", Number: 11, Checks: "fail"}}}, Reviews: prinbox.List{At: now, Rows: []prinbox.PR{{Repo: "other/web", Title: "Other", Number: 2}}}}
	v := dockerview.Snapshot{At: now, Rows: []dockerview.Container{{ID: strings.Repeat("a", 64), Name: "pg", State: "running"}}}
	e.MacroInputs = func() map[string]any {
		return map[string]any{prinbox.Key: *g, dockerview.Key: v, layout.MacroStateKey: e.MacroState()}
	}
	return e, calls, g
}

func macroPageKeys(e *Env, id string) [layout.N]layout.Key {
	in := layout.Input{View: layout.View{Name: "consolemacros", ID: id}, Cfg: e.Cfg, Now: e.now(), Ext: e.MacroInputs()}
	if e.Apps != nil {
		in.Apps = e.Apps.State()
	}
	return layout.Layout(in)
}

func TestMacroGuardedCopyAndOpen(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct{ recipe, openURL, brief string }{
		{"ci", "https://github.com/org/api/pull/11/checks", "Diagnose"},
		{"review", "https://github.com/other/web/pull/2/files", "Review"},
		{"docker", "com.docker.docker", "logs --tail 100"},
		{"focus", "https://github.com/org/api/pull/11", "25-minute"},
	} {
		e, calls, _ := macroFixture(t)
		k := macroPageKeys(e, tc.recipe)[5]
		if k.Hold == nil || k.Tap == nil || k.Tap.Kind != "say" {
			t.Fatal(tc.recipe, "not a hold")
		}
		a := *k.Hold
		if o := e.Perform(ctx, a, false); o.OK || o.Word != "HOLD IT" {
			t.Fatal(o)
		}
		e.DryRun = true
		if o := e.Perform(ctx, a, true); !o.OK || o.Word != "DRY RUN" || len(*calls) > 0 || !e.MacroState().Until.IsZero() {
			t.Fatal(o, *calls)
		}
		e.DryRun = false
		if o := e.Perform(ctx, a, true); !o.OK || len(*calls) != 2 {
			t.Fatal(tc.recipe, o, *calls)
		}
		c := *calls
		if c[0].name != "/usr/bin/pbcopy" || !strings.Contains(c[0].in, tc.brief) || strings.Contains(c[0].in, "Private title") || c[1].name != open || c[1].args[len(c[1].args)-1] != tc.openURL {
			t.Fatal(c)
		}
		receipt, err := os.ReadFile(e.Receipts.Path())
		if err != nil || strings.Contains(string(receipt), c[0].in) || strings.Contains(string(receipt), "github.com") {
			t.Fatal("receipt contained clipboard/URL")
		}
		if tc.recipe == "focus" {
			if k := macroPageKeys(e, "focus"); !strings.Contains(k[2].Face.State, "#11") || k[4].Hold == nil || k[4].Hold.Want != "stop" {
				t.Fatal("active target missing")
			}
			if e.MacroState().Until.Sub(e.now()) != 25*time.Minute {
				t.Fatal("timer not started")
			}
			if o := e.Perform(ctx, a, true); o.OK || len(*calls) != 2 {
				t.Fatal("timer restarted", o)
			}
			stop := macroPageKeys(e, "")[13].Hold
			if stop == nil || !e.Perform(ctx, *stop, true).OK || !e.MacroState().Until.IsZero() {
				t.Fatal("stop failed")
			}
			if o := e.Perform(ctx, *stop, true); o.OK {
				t.Fatal("accepted old timer")
			}
		}
	}
}
func TestMacroRefusesUnverifiedTargetsAndPartialResults(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		scenario, word string
		calls          int
	}{{"copy", "COPY FAILED", 0}, {"open", "COPIED ONLY", 1}, {"moved", "COPIED ONLY", 1}, {"stale", "CHANGED", 0}, {"missing", "CHANGED", 0}, {"no receipt", "NO RECEIPT", 0}} {
		e, calls, g := macroFixture(t)
		a := *macroPageKeys(e, "ci")[5].Hold
		switch tc.scenario {
		case "copy":
			e.Run.Stdin = func(context.Context, string, string, ...string) error { return errors.New("copy failed") }
		case "open":
			e.Run.Output = func(context.Context, string, ...string) ([]byte, error) { return nil, errors.New("opening failed") }
		case "moved":
			original := e.Run.Stdin
			e.Run.Stdin = func(ctx context.Context, input, name string, args ...string) error {
				g.Authored.Rows[0].Checks = "pass"
				return original(ctx, input, name, args...)
			}
		case "stale":
			g.Authored.At = g.Authored.At.Add(-10 * time.Minute)
		case "missing":
			g.Authored.Rows = nil
		case "no receipt":
			e.Receipts = nil
		}
		if o := e.Perform(ctx, a, true); o.OK || o.Word != tc.word || len(*calls) != tc.calls {
			t.Fatal(tc.scenario, o, *calls)
		}
	}
}
func TestMacroPrepNeverRecordsAndClockExpires(t *testing.T) {
	e, calls, _ := macroFixture(t)
	ctx := context.Background()
	e.Apps = apps.New(e.Cfg, nil, nil, nil).Only("granola")
	e.Apps.SetGranolaPlaces([]string{t.TempDir()})
	e.Apps.SetAudio(func() ([]string, bool) { return nil, true })
	e.Apps.Poll(ctx)
	for until := time.Now().Add(2 * time.Second); !e.Apps.State().Granola.Installed; {
		if time.Now().After(until) {
			t.Fatal("Granola fixture timed out")
		}
		time.Sleep(time.Millisecond)
	}
	prep := macroPageKeys(e, "")[11].Hold
	if prep == nil || !e.Perform(ctx, *prep, true).OK || len(*calls) != 2 {
		t.Fatal("prep failed", *calls)
	}
	for i, bundle := range []string{"com.apple.iCal", apps.GranolaID} {
		c := (*calls)[i]
		if c.name != open || strings.Join(c.args, " ") != "-b "+bundle {
			t.Fatal("unexpected command", c)
		}
	}
	first := *macroPageKeys(e, "focus")[5].Hold
	cycle := *macroPageKeys(e, "")[13].Tap
	if !e.Perform(ctx, cycle, false).OK || e.MacroState().Minutes != 45 {
		t.Fatal("cycle")
	}
	if e.Perform(ctx, first, true).OK {
		t.Fatal("accepted stale duration")
	}
	next := *macroPageKeys(e, "focus")[5].Hold
	if !e.Perform(ctx, next, true).OK || e.MacroState().Until.Sub(e.now()) != 45*time.Minute {
		t.Fatal("focus timer")
	}
	expiry := e.MacroState().Until
	e.Now = func() time.Time { return expiry }
	if s := e.MacroState(); !s.Until.IsZero() || s.Result != "Time up" {
		t.Fatal("timer did not end", s)
	}
}

func TestMacroResumeChecksExactTab(t *testing.T) {
	e, calls, _ := macroFixture(t)
	e.Cfg.Browsers = []string{"Google Chrome"}
	e.Now = time.Now
	const src = "https://github.com/org/api/pull/11/files?private=yes"
	e.Apps = apps.New(e.Cfg, func(context.Context, string, ...string) ([]byte, error) {
		return []byte("11\x1f2\x1ftrue\x1ffalse\x1f" + src + "\x1ftitle\x1e"), nil
	}, nil, nil).Only("browser")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	e.Apps.Poll(ctx)
	for len(e.Apps.State().Browser.Browsers) == 0 {
		if ctx.Err() != nil {
			t.Fatal("browser timeout")
		}
		time.Sleep(time.Millisecond)
	}
	a := macroPageKeys(e, "resume")[5].Hold
	if a == nil || !e.Perform(ctx, *a, true).OK || len(*calls) != 2 {
		t.Fatal("resume failed", *calls)
	}
	copy, tab := (*calls)[0], (*calls)[1]
	if strings.Contains(copy.in, "private") || tab.name != osascript || len(tab.args) != 5 || tab.args[4] != src {
		t.Fatal("lost exact URL or leaked query")
	}
}

func TestMacroConcurrentHoldAndCancellation(t *testing.T) {
	e, calls, _ := macroFixture(t)
	k := *macroPageKeys(e, "ci")[5].Hold
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	release := make(chan struct{})
	e.Run.Stdin = func(context.Context, string, string, ...string) error {
		close(started)
		<-release
		return nil
	}
	result := make(chan layout.Outcome, 1)
	go func() { result <- e.Perform(ctx, k, true) }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("hold never dispatched")
	}
	other := e.Perform(ctx, k, true)
	state := e.MacroState()
	cancel()
	close(release)
	finished := <-result
	if other.OK || other.Word != "BUSY" || finished.OK || finished.Word != "COPIED ONLY" || len(*calls) != 0 || state.Last != "" {
		t.Fatal(other, finished, state, *calls)
	}
	if !e.MacroState().Failed {
		t.Fatal("missing partial failure status")
	}
}
