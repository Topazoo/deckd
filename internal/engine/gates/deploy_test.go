package gates

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/topazoo/deckd/internal/engine/github"
)

func waitingRun() github.WorkflowRun {
	return github.WorkflowRun{Key: "acme/widgets/runs/123", Repo: "acme/widgets", ID: 123, Status: "waiting", HeadSha: "abc1234",
		Waiting: []github.Waiting{{EnvID: 77, Env: "production", CanApprove: true}, {EnvID: 78, Env: "staging"}}}
}

func TestARunLinkIsADeployGateWithNoPR(t *testing.T) {
	g, ok := RunGate("acme/widgets", "123", "https://github.com/acme/widgets/actions/runs/123")
	if !ok || g.Kind != Deploy || g.RunID != 123 || g.RunKey() != "acme/widgets/runs/123" {
		t.Fatalf("%+v %v", g, ok)
	}
	if g.Key() != "" || len(g.Keys()) != 0 { // the deck reads no PR for it
		t.Fatalf("a deploy gate names a PR: %q %v", g.Key(), g.Keys())
	}
	for _, bad := range [][2]string{{"acme/widgets", "0"}, {"acme/widgets", "x"}, {"acme", "5"}, {"acme/wid gets", "5"}} {
		if _, ok := RunGate(bad[0], bad[1], ""); ok {
			t.Errorf("RunGate(%q, %q) took it", bad[0], bad[1])
		}
	}
	if (Gate{Kind: Merge, Repo: "acme/widgets", RunID: 5}).RunKey() != "" {
		t.Fatal("a merge named a run")
	}
}

func TestOnlyARunThatWaitsForYouIsOffered(t *testing.T) {
	r := waitingRun()
	cases := []struct {
		run  *github.WorkflowRun
		want string
	}{
		{nil, "NOT READ YET"},
		{&r, ""},
		{&github.WorkflowRun{Waiting: []github.Waiting{{EnvID: 78, Env: "staging"}}}, "NOT YOUR REVIEW"},
		{&github.WorkflowRun{Waiting: []github.Waiting{{EnvID: 91, Env: "public registry", Bypass: true}}}, ""}, // yours on GitHub's page
		{&github.WorkflowRun{Status: "in_progress"}, "NOT WAITING"},
	}
	for i, c := range cases {
		if got := PreflightDeploy(c.run).Refusal; got != c.want {
			t.Errorf("case %d: %q, want %q", i, got, c.want)
		}
	}
}

func TestAnApprovalIsCheckedAgainstGitHubBeforeItGoes(t *testing.T) {
	g, _ := RunGate("acme/widgets", "123", "https://github.com/acme/widgets/actions/runs/123")
	g.EnvID, g.Env, g.MatchHead = 77, "production", "abc1234"
	answer := func(r github.WorkflowRun, err error) RunFetcher {
		return func(_ context.Context, repo string, id int64) (github.WorkflowRun, error) {
			if repo != "acme/widgets" || id != 123 {
				t.Fatalf("read %s %d", repo, id)
			}
			return r, err
		}
	}
	args, word := CheckedDeploy(context.Background(), g, answer(waitingRun(), nil))
	if word != "" || !slices.Equal(args, ApproveArgs(g)) {
		t.Fatalf("%q %v", word, args)
	}
	moved := waitingRun()
	moved.HeadSha = "fff9999"
	gone := waitingRun()
	gone.Waiting = gone.Waiting[1:]
	notYours := waitingRun()
	notYours.Waiting[0].CanApprove = false
	adminOnly := waitingRun() // yours to start on GitHub's page; its API takes no approval from you
	adminOnly.Waiting[0].CanApprove, adminOnly.Waiting[0].Bypass = false, true
	noHead := g
	noHead.MatchHead = ""
	noEnv := g
	noEnv.EnvID = 0
	for _, c := range []struct {
		name  string
		g     Gate
		fetch RunFetcher
		want  string
	}{
		{"read fails", g, answer(github.WorkflowRun{}, errors.New("offline")), "CAN'T REACH GITHUB"},
		{"new head", g, answer(moved, nil), "RUN CHANGED"},
		{"no head drawn", noHead, answer(waitingRun(), nil), "RUN CHANGED"},
		{"approved elsewhere", g, answer(gone, nil), "NOT WAITING"},
		{"not a reviewer now", g, answer(notYours, nil), "NOT YOUR REVIEW"},
		{"only GitHub's page takes it", g, answer(adminOnly, nil), "NOT YOUR REVIEW"},
		{"no environment", noEnv, answer(waitingRun(), nil), "NO RUN"},
		{"no reader", g, nil, "NO RUN"},
	} {
		if args, word := CheckedDeploy(context.Background(), c.g, c.fetch); word != c.want || args != nil {
			t.Errorf("%s: %q %v, want %q", c.name, word, args, c.want)
		}
	}
}

func TestTheApprovalIsTheCallGitHubDocuments(t *testing.T) {
	g := Gate{Kind: Deploy, Repo: "acme/widgets", RunID: 123, EnvID: 77}
	want := []string{"api", "--method", "POST", "repos/acme/widgets/actions/runs/123/pending_deployments",
		"-F", "environment_ids[]=77", "-f", "state=approved", "-f", "comment=Approved from the Stream Deck (deckd)"}
	if got := ApproveArgs(g); !slices.Equal(got, want) {
		t.Fatalf("%q", got)
	}
}
