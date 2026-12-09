package gates

import (
	"testing"

	"github.com/topazoo/deckd/internal/engine/github"
)

// A plan stopped by another PR's lock says so on the apply and the merge, not PLAN FAILED (audit 2026-12-08).
func TestALockedPlanSaysWhoHoldsTheLock(t *testing.T) {
	locked := good(func(p *github.PR) {
		p.Atlantis = &github.Atlantis{Projects: []github.AtlantisProject{{Dir: "infra/app", Workspace: "default", Plan: "failed"}}, LockedBy: []int{1157}}
	})
	if got := Preflight(Parse(`gh pr comment 7 --repo Org/repo --body "atlantis apply"`), &locked, now).Refusal; got != "LOCKED BY #1157" {
		t.Errorf("apply: %q, want LOCKED BY #1157", got)
	}
	if got := Preflight(Parse("gh pr merge 7 --repo Org/repo"), &locked, now).Refusal; got != "LOCKED BY #1157" {
		t.Errorf("merge: %q, want LOCKED BY #1157", got)
	}
}
