package actions

import (
	"context"
	"errors"
	"syscall"
	"testing"

	"github.com/topazoo/deckd/internal/layout"
)

// A second tap on any sign-in key while the first sign-in still waits in the browser starts no second one: it would
// open another page with another code, and one of the two then waits until it times out (audit 2026-12-08, 1 of 2
// sign-ins in the receipts started twice 1.1 s apart). Once that sign-in's program has ended, a tap starts a new one.
func TestASecondSignInTapStartsNoSecondSignIn(t *testing.T) {
	env, calls := testEnv(t)
	awsCLI = func() string { return "/opt/homebrew/bin/aws" }
	t.Cleanup(func() { awsCLI = findAWSCLI })
	alive := true
	start := env.Run.Start
	starts := 0
	env.Run.Start = func(name string, args ...string) (int, error) { starts++; return start(name, args...) }
	env.Run.Signal = func(pid int, sig syscall.Signal) error {
		if alive && pid == 4242 && sig == 0 {
			return nil
		}
		return errors.New("no such process")
	}
	for i := 0; i < 2; i++ {
		out := env.Perform(context.Background(), layout.Action{Kind: "sso"}, false)
		if !out.OK || out.Word != "IN BROWSER" || !out.Pending {
			t.Fatalf("tap %d: %+v, want IN BROWSER and pending", i+1, out)
		}
	}
	if starts != 1 {
		t.Fatalf("two taps started %d sign-ins (%+v)", starts, *calls)
	}
	alive = false
	if out := env.Perform(context.Background(), layout.Action{Kind: "sso"}, false); !out.OK || starts != 2 {
		t.Fatalf("after the first sign-in ended: %+v, %d started", out, starts)
	}
}
