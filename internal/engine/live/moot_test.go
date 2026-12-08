package live

import (
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/engine/gates"
	"github.com/topazoo/deckd/internal/engine/model"
)

// A chat whose finished turn offered a merge lights as a decision until that PR is merged or closed elsewhere; then
// it shows what it would without the offer (seen live on 2026-12-08: MERGE lit for a PR merged an hour before).
func TestAnOfferThatIsAlreadyDoneStopsLighting(t *testing.T) {
	now := time.Date(2026, 12, 8, 5, 0, 0, 0, time.UTC)
	merge := model.Offer{Kind: "merge", Verb: "MERGE", Ref: "768", Repo: "O/r", Cmd: "gh pr merge 768 -R O/r --squash"}
	apply := model.Offer{Kind: "apply", Verb: "APPLY", Ref: "9", Repo: "O/infra", Cmd: `gh pr comment 9 -R O/infra -b "atlantis apply"`}
	m := &model.Session{EndReason: "done", LastOrigin: model.Person, EndedAt: now.Add(-10 * time.Minute), Offers: []model.Offer{merge}}

	if v := viewWithout(m, nil, "idle", now); v.Lane != model.LaneDecide || v.State != "MERGE" {
		t.Fatalf("an open offer is a decision: %+v", v)
	}
	gs := []GateSnap{{Gate: gates.Gate{Kind: gates.Merge, Cmd: merge.Cmd}, Check: gates.Check{Refusal: "MERGED"}}}
	if v := viewWithout(m, mootCmds(gs), "idle", now); v.Lane != model.LaneTurn || v.State != "YOUR TURN" {
		t.Errorf("a merged PR's offer is moot, the turn's end still counts: %+v", v)
	}
	if len(m.Offers) != 1 {
		t.Error("the session's own offers must be left as they are")
	}

	m.Offers = []model.Offer{merge, apply}
	gs = append(gs, GateSnap{Gate: gates.Gate{Kind: gates.Apply, Cmd: apply.Cmd}, Check: gates.Check{Refusal: "BEHIND"}})
	if v := viewWithout(m, mootCmds(gs), "idle", now); v.Lane != model.LaneDecide || v.State != "APPLY" {
		t.Errorf("the offer still open keeps the chat a decision: %+v", v)
	}
}

func TestWhichOffersAreMoot(t *testing.T) {
	for word, want := range map[string]bool{"MERGED": true, "CLOSED": true, "APPLIED": true, "BEHIND": false, "": false, "NO PR DATA": false} {
		if got := moot(GateSnap{Gate: gates.Gate{Kind: gates.Merge}, Check: gates.Check{Refusal: word}}); got != want {
			t.Errorf("refusal %q: moot = %v, want %v", word, got, want)
		}
	}
	batch := func(words ...string) GateSnap {
		g := GateSnap{Gate: gates.Gate{Kind: gates.Batch}, Check: gates.Check{Refusal: "BATCH"}}
		for _, w := range words {
			g.Steps = append(g.Steps, gates.Check{Refusal: w})
		}
		return g
	}
	if !moot(batch("MERGED", "MERGED")) || moot(batch("MERGED", "BEHIND")) || moot(batch()) {
		t.Error("a batch is moot only when every step is done")
	}
}
