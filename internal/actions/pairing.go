package actions

import (
	"context"
	"errors"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/layout"
)

// Pairing a browser with the deck: a hold on the key that shows the browser's code gives that browser a key of its
// own, so the deckd calls extension in it can carry calls (package bridge). The key names the code it showed, so a hold
// that lands after another browser began to pair pairs nothing.

func init() {
	Register("pairBrowser", Handler{Effect: Do, Run: pairBrowser})
}

func pairBrowser(_ context.Context, e *Env, a layout.Action) Result {
	if e.Apps == nil {
		return Result{Word: "NO PAIRING"}
	}
	if e.DryRun {
		return Result{OK: true, Word: "DRY RUN"}
	}
	switch err := e.Apps.AcceptPairing(a.Text); {
	case err == nil:
		return Result{OK: true, Word: "PAIRED"}
	case errors.Is(err, apps.ErrOtherCode):
		return Result{Word: "CODE CHANGED", Out: err.Error()}
	default:
		return Result{Word: "NO PAIRING", Out: err.Error()}
	}
}
