package layout

import (
	"testing"
	"time"
)

// A plan Atlantis has applied is not one to apply, though its PR is still open: PLANS TO APPLY kept counting it until
// the PR merged, while the chat's own key had already dropped it (audit 2026-12-08).
func TestAnAppliedPlanIsNotAPlanToApply(t *testing.T) {
	p := pr("ledgerly/infra#7")
	s := withGate(chat("bb02", "infra", "decide", "APPLY", time.Minute), `gh pr comment 7 -R ledgerly/infra --body "atlantis apply -d prod"`, &p)
	snap := snapOf(s)
	x := inp(t, snap, NewMemory())
	x.Cfg = merges(t)
	if n := len(plansOf(x)); n != 1 {
		t.Fatalf("an unapplied plan: %d plans, want 1", n)
	}
	x.Snap.Sessions[0].Gates[0].Check.Refusal = "APPLIED"
	if n := len(plansOf(x)); n != 0 {
		t.Fatalf("an applied plan: %d plans, want 0", n)
	}
}
