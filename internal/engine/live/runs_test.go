package live

import (
	"slices"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/engine/github"
	"github.com/topazoo/deckd/internal/engine/model"
)

const runReply = "Publish waits for your production approval.\n\nApprove it here: https://github.com/acme/widgets/actions/runs/77"

// Note 96: a chat that links a run lights as a decision only once GitHub says the run waits for your approval. Most
// run links are CI runs, and a run not read yet says nothing.
func TestALinkedRunLightsTheChatOnlyWhenItWaitsForYou(t *testing.T) {
	r := NewReplay(0)
	feedRecords(t, r, hisPrompt(0), lastReply(time.Minute, runReply))
	s := viewAt(t, r, "idle", 2*time.Minute)
	if s.Lane != model.LaneTurn || len(s.Gates) != 1 || s.Gates[0].Check.Refusal != "NOT READ YET" || s.Gates[0].Run != nil {
		t.Fatalf("not read yet: %s %s, gates %+v", s.Lane, s.State, s.Gates)
	}
	if keys, waiting := r.h.runKeys(); !slices.Equal(keys, []string{"acme/widgets/runs/77"}) || len(waiting) != 0 {
		t.Fatalf("run keys %v waiting %v", keys, waiting)
	}

	run := github.WorkflowRun{Key: "acme/widgets/runs/77", Repo: "acme/widgets", ID: 77, Status: "waiting", HeadSha: "abc1234",
		Waiting: []github.Waiting{{EnvID: 5, Env: "production", CanApprove: true}}}
	r.h.runs[run.Key] = run
	s = viewAt(t, r, "idle", 2*time.Minute)
	if s.Lane != model.LaneDecide || s.State != "APPROVE" || s.Gates[0].Check.Refusal != "" || s.Gates[0].Run == nil ||
		s.Gates[0].Run.HeadSha != "abc1234" {
		t.Fatalf("waiting for you: %s %s, gates %+v", s.Lane, s.State, s.Gates)
	}
	if _, waiting := r.h.runKeys(); !slices.Equal(waiting, []string{"acme/widgets/runs/77"}) {
		t.Fatalf("an approvable run is not read as often as a gate's PR: %v", waiting)
	}

	run.Waiting[0].CanApprove = false // it waits on someone else
	r.h.runs[run.Key] = run
	if s = viewAt(t, r, "idle", 2*time.Minute); s.Lane == model.LaneDecide || s.Gates[0].Check.Refusal != "NOT YOUR REVIEW" {
		t.Fatalf("someone else's review: %s %s, gates %+v", s.Lane, s.State, s.Gates)
	}
	run.Waiting[0].Bypass = true // you started it: as an admin you may start it on GitHub's page
	r.h.runs[run.Key] = run
	if s = viewAt(t, r, "idle", 2*time.Minute); s.Lane != model.LaneDecide || s.Gates[0].Check.Refusal != "" {
		t.Fatalf("yours to start on GitHub: %s %s, gates %+v", s.Lane, s.State, s.Gates)
	}
	if _, waiting := r.h.runKeys(); !slices.Equal(waiting, []string{"acme/widgets/runs/77"}) {
		t.Fatalf("a run yours to start on GitHub is not read as often as a gate's PR: %v", waiting)
	}
	run.Status, run.Waiting = "completed", nil
	r.h.runs[run.Key] = run
	if s = viewAt(t, r, "idle", 2*time.Minute); s.Lane == model.LaneDecide || s.Gates[0].Check.Refusal != "NOT WAITING" {
		t.Fatalf("a finished run: %s %s, gates %+v", s.Lane, s.State, s.Gates)
	}
}

// A run's read follows the PR reads' plan: a newly linked run at once (the deck knows a run is completed only once it
// has read it); one that waits for you as often as a gate's PR while the deck is seen; the others each minute, except
// a completed run, which can no longer wait for anyone.
func TestLinkedRunsAreReadAsPRsAre(t *testing.T) {
	var p githubPlan
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	keys := []string{"acme/widgets/runs/77", "acme/widgets/runs/78"}
	done := func(k string) bool { return k == "acme/widgets/runs/78" }
	if got := p.next(now, keys, nil, done); !slices.Equal(got, keys) {
		t.Fatalf("first pass read %v, want both new runs", got)
	}
	if got := p.next(now.Add(5*time.Second), keys, nil, done); len(got) != 0 {
		t.Fatalf("a run was read again after 5 s with nothing waiting: %v", got)
	}
	if got := p.next(now.Add(16*time.Second), keys, keys[:1], done); !slices.Equal(got, keys[:1]) {
		t.Fatalf("a run waiting for you was not read after 16 s: %v", got)
	}
	if got := p.next(now.Add(61*time.Second), keys, nil, done); !slices.Equal(got, keys[:1]) {
		t.Fatalf("the minute's read took %v, want the open run and not the completed one", got)
	}
	more := append(keys, "acme/widgets/runs/79")
	if got := p.next(now.Add(62*time.Second), more, nil, done); !slices.Equal(got, []string{"acme/widgets/runs/79"}) {
		t.Fatalf("a newly linked run was not read at once: %v", got)
	}
}
