package wire

import (
	"context"
	"errors"

	"github.com/topazoo/deckd/internal/actions"
)

// Press runs a key's action the way deckd runs a press, for your tests: the key's Tap as a short tap, or its Hold as
// a completed hold when held is true. deckd's rules apply: an action of effect Do is refused on a tap (Word HOLD IT),
// a kind nobody registered answers UNKNOWN, and a receipt is written first, to the file receipts names (give it one in
// t.TempDir()). env stands in for the Mac: its Run takes every program the action runs, and DryRun makes it a dry run.
// deckd's own actions are not run: Open, Copy and GoTo answer OK, and what they would do is in the key (Link, Text,
// Page). A key with no action for that press answers NOTHING.
func Press(ctx context.Context, k Key, held bool, env Env, receipts string) Outcome {
	a := k.Tap
	if held {
		a = k.Hold
	}
	if a == nil {
		return Outcome{Word: "NOTHING"}
	}
	switch a.Kind {
	case kindOpen, kindCopy, kindPage, kindChat:
		return Outcome{OK: true}
	}
	run := env.Run
	if run == nil {
		run = func(context.Context, string, ...string) ([]byte, error) { return nil, errors.New("no Run in this Env") }
	}
	e := &actions.Env{Receipts: actions.NewReceipts(receipts), DryRun: env.DryRun, Run: actions.Runner{Output: run}}
	o := e.Perform(ctx, *toAction(a), held)
	return Outcome{OK: o.OK, Word: o.Word, Lines: o.Lines}
}
