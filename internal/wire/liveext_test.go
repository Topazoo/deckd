package wire

import (
	"context"
	"testing"

	"github.com/topazoo/deckd/internal/actions"
	"github.com/topazoo/deckd/internal/layout"
)

// Your code's actions hear DryRun false under deckd preview -live-extensions, and true in a plain dry run.
func TestYourActionHearsLiveExtensions(t *testing.T) {
	var heard []bool
	RegisterAction("test-live-ext", Go, func(ctx context.Context, env Env, a Action) Outcome {
		heard = append(heard, env.DryRun)
		return Outcome{OK: true}
	})
	for _, live := range []bool{true, false} {
		e := &actions.Env{DryRun: true, LiveExtensions: live}
		if out := e.Perform(context.Background(), layout.Action{Kind: "test-live-ext"}, false); !out.OK {
			t.Fatalf("%+v", out)
		}
	}
	if len(heard) != 2 || heard[0] || !heard[1] {
		t.Fatalf("heard DryRun %v, want [false true]", heard)
	}
}
