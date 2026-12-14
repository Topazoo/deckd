package actions

import (
	"context"
	"sync"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/layout"
)

// Granola's new-note link may start transcription, so it is a hold-only
// action. Opening the app and refreshing its observed state are separate.

func init() {
	Register("granola", Handler{Effect: Do, Run: granolaRecord})
	Register("granolaFront", Handler{Effect: Go, Run: granolaFront})
	Register("granolaRefresh", Handler{Effect: Look, Run: granolaRefresh})
}

func granolaRefresh(_ context.Context, e *Env, _ layout.Action) Result {
	if e.Apps == nil {
		return Result{Word: "NO GRANOLA"}
	}
	e.Apps.Refresh("granola")
	return Result{OK: true, Word: "CHECKING"}
}

// granolaWait is how long a start waits to see Granola take audio input before answering STARTING instead.
var granolaWait = 6 * time.Second

func granolaRecord(ctx context.Context, e *Env, a layout.Action) Result {
	if e.Apps == nil {
		return Result{Word: "NO GRANOLA"}
	}
	defer e.Apps.Refresh("granola")
	if e.Cfg != nil && e.Cfg.Console {
		return consoleGranolaRequest(ctx, e, a)
	}
	g := e.Apps.ReadGranola()
	switch {
	case !g.Installed:
		return Result{Word: "NO GRANOLA"}
	case g.Recording:
		return Result{OK: true, Word: "RECORDING"}
	}
	cmd := []string{open, "-g", apps.GranolaNew}
	if e.DryRun {
		return Result{OK: true, Word: "DRY RUN", Cmd: cmd}
	}
	if out, err := e.Run.Output(ctx, open, "-g", apps.GranolaNew); err != nil {
		return Result{Word: "FAILED", Cmd: cmd, Out: string(out)}
	}
	if !g.Known {
		return Result{OK: true, Word: "STARTED", Cmd: cmd} // this Mac cannot say who records (before macOS 14.2)
	}
	end := time.Now().Add(granolaWait)
	for time.Now().Before(end) {
		select {
		case <-ctx.Done():
			return Result{OK: true, Word: "STARTING", Cmd: cmd}
		case <-time.After(250 * time.Millisecond):
		}
		if e.Apps.ReadGranola().Recording {
			return Result{OK: true, Word: "RECORDING", Cmd: cmd}
		}
	}
	return Result{OK: true, Word: "STARTING", Cmd: cmd} // Granola still opening, or it asks for something first
}

// Each deck on this Mac shares a poller. Keep one request in flight and
// allow two input polls after dispatch before accepting another hold.
var granolaRequests sync.Map // *apps.Poller -> struct{}

func granolaRefusal(g apps.Granola, now time.Time) string {
	switch {
	case !g.Fresh(now):
		return "CHECK INPUT"
	case !g.Installed:
		return "NO GRANOLA"
	case !g.Known:
		return "CHECK INPUT"
	case g.Recording:
		return "INPUT ACTIVE"
	}
	return ""
}

func consoleGranolaRequest(ctx context.Context, e *Env, a layout.Action) Result {
	p := e.Apps
	st := p.State()
	target := apps.GranolaTarget(st.Call)
	if target == "" || a.ID != target {
		return Result{Word: "CALL CHANGED"}
	}
	if why := granolaRefusal(st.Granola, e.now()); why != "" {
		return Result{Word: why}
	}
	// Bind the URL to Granola's bundle. A dry run uses only cached state.
	cmd := []string{open, "-g", "-b", apps.GranolaID, apps.GranolaNew}
	if e.DryRun {
		return Result{OK: true, Word: "DRY RUN", Cmd: cmd}
	}
	if _, busy := granolaRequests.LoadOrStore(p, struct{}{}); busy {
		return Result{Word: "PLEASE WAIT"}
	}
	sent := false
	defer func() {
		if sent {
			time.AfterFunc(10*time.Second, func() { granolaRequests.Delete(p) })
		} else {
			granolaRequests.Delete(p)
		}
	}()
	if ctx.Err() != nil {
		return Result{Word: "CANCELLED"}
	}
	g := p.ReadGranola()
	if why := granolaRefusal(g, e.now()); why != "" {
		return Result{Word: why}
	}
	if !p.GranolaStillMatches(ctx, target) {
		p.Refresh("call")
		return Result{Word: "CALL CHANGED"}
	}
	// A provider check can wait on macOS. Honor any newer poll result
	// that arrived while it ran, including a switch to another call.
	latest := p.State()
	if apps.GranolaTarget(latest.Call) != target {
		return Result{Word: "CALL CHANGED"}
	}
	if why := granolaRefusal(latest.Granola, e.now()); why != "" {
		return Result{Word: why}
	}
	if ctx.Err() != nil {
		return Result{Word: "CANCELLED"}
	}
	if out, err := e.Run.Output(ctx, open, cmd[1:]...); err != nil {
		return Result{Word: "FAILED", Cmd: cmd, Out: string(out)}
	}
	sent = true
	return Result{OK: true, Word: "REQUEST SENT", Cmd: cmd}
}

func granolaFront(ctx context.Context, e *Env, _ layout.Action) Result {
	cmd := []string{open, "-b", apps.GranolaID}
	if e.DryRun {
		return Result{OK: true, Word: "DRY RUN", Cmd: cmd}
	}
	if out, err := e.Run.Output(ctx, open, "-b", apps.GranolaID); err != nil {
		return Result{Word: "NO GRANOLA", Cmd: cmd, Out: string(out)}
	}
	return Result{OK: true, Cmd: cmd}
}
