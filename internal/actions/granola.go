package actions

import (
	"context"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/layout"
)

// Granola, the meeting notes app. A hold starts a recording: Granola's own link for a new note that starts
// transcribing at once, which opens Granola first if it is not open. A tap on the key of a recording brings Granola
// forward. Starting one records the people in a call, so only a hold does it, and never when Granola already
// records (a key drawn before the read that saw it would otherwise start a second note).

func init() {
	Register("granola", Handler{Effect: Do, Run: granolaRecord})
	Register("granolaFront", Handler{Effect: Go, Run: granolaFront})
}

// granolaWait is how long a start waits to see Granola take audio input before answering STARTING instead.
var granolaWait = 6 * time.Second

func granolaRecord(ctx context.Context, e *Env, _ layout.Action) Result {
	if e.Apps == nil {
		return Result{Word: "NO GRANOLA"}
	}
	defer e.Apps.Refresh("granola")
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
