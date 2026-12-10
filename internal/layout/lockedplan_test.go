package layout

import (
	"testing"

	"time"

	"github.com/topazoo/deckd/internal/engine/gates"
	"github.com/topazoo/deckd/internal/engine/github"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/render"
)

// The plan key of a plan another PR's lock stopped names that PR and opens it, where the lock can be released.
func TestALockedPlanKeyOpensThePRHoldingTheLock(t *testing.T) {
	p := pr("ledgerly/infra#7", func(p *github.PR) {
		p.URL = "https://github.com/ledgerly/infra/pull/7"
		p.Atlantis = &github.Atlantis{Projects: []github.AtlantisProject{{Dir: "prod", Workspace: "default", Plan: "failed"}},
			LockedBy: []int{1157}, PlanURL: "https://github.com/ledgerly/infra/pull/7#issuecomment-1"}
	})
	k := planKey(p, gates.Parse(`gh pr comment 7 -R ledgerly/infra --body "atlantis apply -d prod"`))
	if k.Face.State != "LOCKED BY #1157" || k.Tap == nil || k.Tap.URL != "https://github.com/ledgerly/infra/pull/1157" {
		t.Fatalf("locked plan key: %q, tap %+v", k.Face.State, k.Tap)
	}
	if _, over := render.Draw(k.Face); len(over) > 0 {
		t.Fatalf("locked plan key draws with words left out: %+v", over)
	}
	p.Atlantis.LockedBy = []int{896, 898, 899, 901}
	k = planKey(p, gates.Parse(`gh pr comment 7 -R ledgerly/infra --body "atlantis apply -d prod"`))
	if _, over := render.Draw(k.Face); len(over) > 0 || k.Face.State != "LOCKED BY 4 PRS" {
		t.Fatalf("plan locked by several PRs: %q %+v", k.Face.State, over)
	}
}

// The merge key, the apply key and the plans page say whose lock it is too: the word is Atlantis's, not GitHub's, so it
// must not come out as GITHUB BLOCKS IT.
func TestALockedPlanSaysSoOnEveryKey(t *testing.T) {
	p := pr("ledgerly/infra#7", func(p *github.PR) {
		p.Atlantis = &github.Atlantis{Projects: []github.AtlantisProject{{Dir: "prod", Workspace: "default", Plan: "failed"}}, LockedBy: []int{1157}}
	})
	cmd := `gh pr comment 7 -R ledgerly/infra --body "atlantis apply -d prod"`
	s := snapOf(withGate(chat("bb02", "infra", "decide", "APPLY", time.Minute), cmd, &p))
	s.PRs[p.Key] = p
	x := inp(t, s, NewMemory())
	x.Cfg = merges(t)
	g := x.Snap.Sessions[0].Gates[0]
	g.Check = gates.Preflight(g.Gate, &p, p.ReadAt)
	x.Snap.Sessions[0].Gates[0] = g
	for name, k := range map[string]Key{"merge": mergeKey(x, p), "apply": applyKey(x, g, x.Snap.Sessions[0])} {
		if k.Face.State != "LOCKED BY #1157" {
			t.Errorf("%s key: %q", name, k.Face.State)
		}
		if _, over := render.Draw(k.Face); len(over) > 0 {
			t.Errorf("%s key draws with words left out: %+v", name, over)
		}
	}
	x.View = View{Name: "plans"}
	found := false
	for _, k := range plansPage(x) {
		if k.Ident == "plans:"+cmd {
			found = true
			if k.Face.State != "LOCKED BY #1157" || k.Face.Lane != face.Stall {
				t.Errorf("plans page: %q lane %v", k.Face.State, k.Face.Lane)
			}
		}
	}
	if !found {
		t.Error("no key for the plan on the plans page")
	}
}
