package actions

import (
	"context"
	"testing"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/layout"
)

// waitingCalls is a call source with a browser waiting to pair.
type waitingCalls struct{ code string }

func (w *waitingCalls) Call() (apps.Call, bool)         { return apps.Call{}, false }
func (w *waitingCalls) Press(apps.Control) error        { return nil }
func (w *waitingCalls) Connected() bool                 { return false }
func (w *waitingCalls) Waiting() (string, string, bool) { return w.code, "Dia", w.code != "" }
func (w *waitingCalls) Accept(code string) error {
	switch {
	case w.code == "":
		return apps.ErrNoPairing
	case code != w.code:
		return apps.ErrOtherCode
	}
	w.code = ""
	return nil
}

// Only a hold pairs, and only the browser that still shows the key's code; a dry run pairs nothing.
func TestPairingAHoldOnly(t *testing.T) {
	ctx := context.Background()
	env, _ := testEnv(t)
	src := &waitingCalls{code: "123 456"}
	desk := apps.New(env.Cfg, apps.Runner(env.Run.Output), nil, nil).Only("call")
	desk.SetCalls(src)
	env.Apps = desk
	hold := layout.Action{Kind: "pairBrowser", Text: "123 456", Label: "pair Dia"}
	if o := env.Perform(ctx, hold, false); o.Word != "HOLD IT" || src.code == "" {
		t.Fatalf("a tap: %+v", o)
	}
	env.DryRun = true
	if o := env.Perform(ctx, hold, true); o.Word != "DRY RUN" || src.code == "" {
		t.Fatalf("a dry run: %+v", o)
	}
	env.DryRun = false
	if o := env.Perform(ctx, layout.Action{Kind: "pairBrowser", Text: "000 000", Label: "pair Dia"}, true); o.Word != "CODE CHANGED" || src.code == "" {
		t.Fatalf("a hold on a key whose code changed: %+v", o)
	}
	if o := env.Perform(ctx, hold, true); !o.OK || o.Word != "PAIRED" || src.code != "" {
		t.Fatalf("the hold: %+v", o)
	}
	if o := env.Perform(ctx, hold, true); o.Word != "NO PAIRING" {
		t.Fatalf("a second hold: %+v", o)
	}
}
