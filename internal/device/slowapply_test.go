package device

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/engine/gates"
	"github.com/topazoo/deckd/internal/engine/github"
	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/layout"
)

// An apply Atlantis is still running keeps the key on APPLYING past the two minutes an apply waits for a first word:
// 3 of 73 applies took 129 to 141 s, read "Apply in progress..." the whole time, and flashed CHECK PR although they
// worked (audit 2026-12-08). Past ApplyMax it says CHECK PR.
func TestASlowApplyKeepsWaitingWhileAtlantisApplies(t *testing.T) {
	for _, finish := range []string{"applied", "never"} {
		g := newRig(t)
		gate := gates.Gate{Kind: gates.Apply, Number: 7, Repo: "o/infra", Project: "prod"}
		var mu sync.Mutex
		snap := live.Snapshot{PRs: map[string]github.PR{}}
		setApplied := func(state string) {
			mu.Lock()
			snap.PRs["o/infra#7"] = github.PR{Key: "o/infra#7", Atlantis: &github.Atlantis{Projects: []github.AtlantisProject{{Dir: "prod", Plan: "planned", Applied: state}}}}
			mu.Unlock()
		}
		g.r.cfg.Snap = func() live.Snapshot { mu.Lock(); defer mu.Unlock(); return snap }
		g.r.cfg.Perform = func(ctx context.Context, a layout.Action, hold bool) Outcome {
			g.done <- a.Kind
			return Outcome{OK: true, Pending: true}
		}
		g.set(12, layout.Key{Face: face.Key{Kind: face.Tile, Name: "HOLD TO APPLY"}, Hold: &layout.Action{Kind: "gate", Gate: &gate}, HoldMs: 1200, Ident: "apply"})
		g.wait(2 * time.Second)
		g.down(12)
		g.wait(1300 * time.Millisecond)
		g.up(12)
		g.expect("gate")
		setApplied("applying") // Atlantis: "Apply in progress..."
		g.wait(SentMax + 20*time.Second)
		if f := g.face(12); f.Flash != "APPLYING" || !f.FlashBusy {
			t.Fatalf("%s: past SentMax while Atlantis applies: flash %q busy %v, want APPLYING", finish, f.Flash, f.FlashBusy)
		}
		if finish == "applied" {
			setApplied("applied")
			g.wait(time.Second)
			if f := g.face(12); f.Flash != "APPLIED" {
				t.Fatalf("after Atlantis applied: flash %q", f.Flash)
			}
			continue
		}
		g.wait(ApplyMax - SentMax - 20*time.Second + 2*time.Second) // just past ApplyMax since the apply
		if f := g.face(12); f.Flash != "CHECK PR" {
			t.Fatalf("past ApplyMax: flash %q, want CHECK PR", f.Flash)
		}
	}
}
