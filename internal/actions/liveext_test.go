package actions

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"sync"
	"testing"

	"github.com/topazoo/deckd/internal/layout"
)

var registerLiveTest sync.Once

// deckd preview -live-extensions runs the actions your own code registered for real and keeps deckd's own dry runs,
// and the receipts say which ran for real (customization review, E13).
func TestLiveExtensionsRunYourActionsOnly(t *testing.T) {
	ran := map[string]bool{}
	registerLiveTest.Do(func() {
		for kind, yours := range map[string]bool{"test-yours": true, "test-deckds": false} {
			Register(kind, Handler{Effect: Go, Yours: yours, Run: func(ctx context.Context, e *Env, a layout.Action) Result {
				return Result{OK: true, Word: "RAN"}
			}})
		}
	})
	env, _ := testEnv(t)
	env.DryRun, env.LiveExtensions = true, true
	for _, kind := range []string{"test-yours", "test-deckds"} {
		if out := env.Perform(context.Background(), layout.Action{Kind: kind, Label: kind}, false); !out.OK {
			t.Fatalf("%s: %+v", kind, out)
		}
	}
	f, err := os.Open(env.Receipts.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var r Receipt
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		ran[r.Kind+" "+r.Phase] = !r.DryRun
	}
	want := map[string]bool{"test-yours start": true, "test-yours end": true, "test-deckds start": false, "test-deckds end": false}
	for k, v := range want {
		if got, ok := ran[k]; !ok || got != v {
			t.Errorf("%s: ran for real %v (receipt there: %v), want %v", k, got, ok, v)
		}
	}
	if (&Env{DryRun: true}).DryRunFor(Handler{Yours: true}) != true || (&Env{DryRun: false, LiveExtensions: true}).DryRunFor(Handler{}) {
		t.Fatal("DryRunFor: without -live-extensions everything is dry in a dry run; outside one nothing is")
	}
}
