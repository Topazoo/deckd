package actions

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/layout"
)

// No live Core Audio, meeting app or URL handlers. Poll once and leave
// the snapshot fixed so tests can change the live provider independently.
func consoleGranolaEnv(t *testing.T, c apps.Call) (*Env, *meetPage, *[]call) {
	t.Helper()
	env, ran := testEnv(t)
	env.Cfg.Console = true
	p := apps.New(env.Cfg, func(context.Context, string, ...string) ([]byte, error) { return nil, errors.New("no Zoom") }, nil, nil).Only("call", "granola")
	page := &meetPage{c: c}
	p.SetCalls(page)
	p.SetAudio(func() ([]string, bool) { return nil, true })
	p.SetGranolaPlaces([]string{t.TempDir()})
	env.Apps = p
	p.Poll(context.Background())
	for end := time.Now().Add(3 * time.Second); ; time.Sleep(time.Millisecond) {
		st := p.State()
		if st.Granola.Fresh(time.Now()) && st.Call.App == c.App && st.Call.Ambiguous == c.Ambiguous && st.Call.Err == c.Err {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("poll never completed: %+v %+v", st.Granola, st.Call)
		}
	}
	return env, page, ran
}

func TestConsoleGranolaRequiresDeliberateHoldAndReportsOnlyRequest(t *testing.T) {
	ctx := context.Background()
	e, _, ran := consoleGranolaEnv(t, meetCall("on", "off", "down"))
	a := layout.Action{Kind: "granola", ID: e.Apps.State().Call.ID()}
	if got := e.Perform(ctx, a, false); got.OK || got.Word != "HOLD IT" || len(*ran) != 0 {
		t.Fatal(got)
	}
	e.DryRun = true
	if got := e.Perform(ctx, a, true); !got.OK || got.Word != "DRY RUN" || len(*ran) != 0 {
		t.Fatal(got)
	}
	e.DryRun = false
	if got := e.Perform(ctx, a, true); !got.OK || got.Word != "REQUEST SENT" || len(*ran) != 1 {
		t.Fatalf("%+v %v", got, *ran)
	}
	if cmd := (*ran)[0]; cmd.name != open || strings.Join(cmd.args, " ") != "-g -b com.granola.app granola://new-document" {
		t.Fatalf("unexpected command %+v", cmd)
	}
	if got := e.Perform(ctx, a, true); got.OK || got.Word != "PLEASE WAIT" || len(*ran) != 1 {
		t.Fatalf("duplicate %+v %v", got, *ran)
	}
	if got := e.Perform(ctx, layout.Action{Kind: "granolaRefresh"}, false); !got.OK || got.Word != "CHECKING" || len(*ran) != 1 {
		t.Fatalf("refresh %+v", got)
	}
	if got := e.Perform(ctx, layout.Action{Kind: "granolaFront"}, false); !got.OK || len(*ran) != 2 || strings.Join((*ran)[1].args, " ") != "-b com.granola.app" {
		t.Fatalf("focus %+v %+v", got, *ran)
	}
}

func TestConsoleGranolaRejectsUnknownStaleBusyAndChangedTarget(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name, word string
		setup      func(*Env, *meetPage, *layout.Action)
	}{
		{"unknown", "CHECK INPUT", func(e *Env, _ *meetPage, _ *layout.Action) {
			e.Apps.SetAudio(func() ([]string, bool) { return nil, false })
		}},
		{"stale", "CHECK INPUT", func(e *Env, _ *meetPage, _ *layout.Action) {
			e.Now = func() time.Time { return time.Now().Add(time.Minute) }
		}},
		{"absent", "NO GRANOLA", func(e *Env, _ *meetPage, _ *layout.Action) { e.Apps.SetGranolaPlaces(nil) }},
		{"active", "INPUT ACTIVE", func(e *Env, _ *meetPage, _ *layout.Action) {
			e.Apps.SetAudio(func() ([]string, bool) { return []string{apps.GranolaID}, true })
		}},
		{"missing target", "CALL CHANGED", func(_ *Env, _ *meetPage, a *layout.Action) { a.ID = "" }},
		{"previous call", "CALL CHANGED", func(_ *Env, _ *meetPage, a *layout.Action) { a.ID = "previous" }},
		{"was standalone", "CALL CHANGED", func(_ *Env, _ *meetPage, a *layout.Action) { a.ID = "standalone" }},
		{"room changed", "CALL CHANGED", func(_ *Env, p *meetPage, _ *layout.Action) {
			p.mu.Lock()
			p.c.URL = "https://meet.google.com/xyz-aaaa-xyz"
			p.mu.Unlock()
		}},
		{"call ended", "CALL CHANGED", func(_ *Env, p *meetPage, _ *layout.Action) { p.mu.Lock(); p.c = apps.Call{}; p.mu.Unlock() }},
		{"ambiguous", "CALL CHANGED", func(_ *Env, p *meetPage, _ *layout.Action) { p.mu.Lock(); p.c = apps.MultipleCalls(); p.mu.Unlock() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, p, ran := consoleGranolaEnv(t, meetCall("on", "off", "down"))
			a := layout.Action{Kind: "granola", ID: e.Apps.State().Call.ID()}
			tc.setup(e, p, &a)
			if got := e.Perform(ctx, a, true); got.OK || got.Word != tc.word || len(*ran) != 0 {
				t.Fatalf("%+v %v", got, *ran)
			}
		})
	}
}

func TestConsoleGranolaStandaloneCannotCrossIntoCalls(t *testing.T) {
	for _, c := range []apps.Call{apps.MultipleCalls(), {Err: "MULTIPLE CALLS"}, {Ambiguous: true}} {
		if apps.GranolaTarget(c) != "" {
			t.Fatal("ambiguous treated as standalone")
		}
	}
	ctx := context.Background()
	lobby := meetCall("off", "off", "down")
	lobby.Joined, lobby.Leave = false, false
	e, p, ran := consoleGranolaEnv(t, lobby)
	a := layout.Action{Kind: "granola", ID: "standalone"}
	p.mu.Lock()
	p.c.Joined = true
	p.mu.Unlock()
	if got := e.Perform(ctx, a, true); got.OK || got.Word != "CALL CHANGED" || len(*ran) != 0 {
		t.Fatalf("new call: %+v %v", got, *ran)
	}
	p.mu.Lock()
	p.c = lobby
	p.mu.Unlock()
	if got := e.Perform(ctx, a, true); !got.OK || got.Word != "REQUEST SENT" || len(*ran) != 1 {
		t.Fatalf("lobby: %+v %v", got, *ran)
	}
}

func TestConsoleGranolaSimultaneousHolds(t *testing.T) {
	e, _, _ := consoleGranolaEnv(t, apps.Call{})
	var n atomic.Int32
	e.Run.Output = func(context.Context, string, ...string) ([]byte, error) { n.Add(1); return nil, nil }
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			e.Perform(context.Background(), layout.Action{Kind: "granola", ID: "standalone"}, true)
		}()
	}
	wg.Wait()
	if n.Load() != 1 {
		t.Fatalf("sent %d links", n.Load())
	}
}
