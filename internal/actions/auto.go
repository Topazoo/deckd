package actions

import (
	"context"

	"github.com/topazoo/deckd/internal/layout"
)

// Auto-approve's two holds: turn it on for its hours, and turn it off. Both change what the deck does on GitHub
// in your name, so both are Do and need a hold.
func init() {
	Register("autoApprove", Handler{Effect: Do, Run: autoOn})
	Register("autoApproveStop", Handler{Effect: Do, Run: autoOff})
}

func autoOn(_ context.Context, e *Env, _ layout.Action) Result {
	if e.Auto == nil {
		return Result{Word: "NOT SET UP"}
	}
	if e.DryRun {
		return Result{OK: true, Word: "DRY RUN"}
	}
	if _, err := e.Auto.TurnOn(); err != nil {
		return Result{Word: err.Error()}
	}
	return Result{OK: true, Word: "ON"}
}

func autoOff(_ context.Context, e *Env, _ layout.Action) Result {
	if e.Auto == nil {
		return Result{Word: "NOT SET UP"}
	}
	if e.DryRun {
		return Result{OK: true, Word: "DRY RUN"}
	}
	if err := e.Auto.TurnOff(); err != nil {
		return Result{Word: "FAILED", Out: err.Error()}
	}
	return Result{OK: true, Word: "OFF"}
}
