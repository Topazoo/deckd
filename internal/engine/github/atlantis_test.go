package github

import (
	"testing"
	"time"
)

// The four project statuses on a real platform PR's head (2026-12-08), plus Atlantis's overall status.
var realStatuses = []atlantisStatus{
	{"atlantis/plan: production/aws/global/network/waf-body-size-exception/default", "SUCCESS", "Plan: 1 to add, 0 to change, 0 to destroy."},
	{"atlantis/plan: staging/aws/global/network/waf-body-size-exception/default", "SUCCESS", "No changes. Your infrastructure matches the configuration."},
	{"atlantis/plan: staging/aws/global/network/waf-cloudfront-api/default", "SUCCESS", "No changes. Your infrastructure matches the configuration."},
	{"atlantis/plan: production/aws/global/network/waf-cloudfront-api/default", "SUCCESS", "Plan: 0 to add, 1 to change, 0 to destroy."},
	{"atlantis/plan", "SUCCESS", "4/4 projects planned successfully."},
	{"ci/build", "SUCCESS", "ok"},
}

func TestReadsAtlantisProjectsFromStatuses(t *testing.T) {
	a := readAtlantis(realStatuses, nil)
	if a == nil || len(a.Projects) != 4 || a.Discarded {
		t.Fatalf("%+v", a)
	}
	want := map[string]struct {
		plan    string
		changes bool
	}{
		"production/aws/global/network/waf-body-size-exception": {"1 to add, 0 to change, 0 to destroy", true},
		"staging/aws/global/network/waf-body-size-exception":    {"no changes", false},
		"staging/aws/global/network/waf-cloudfront-api":         {"no changes", false},
		"production/aws/global/network/waf-cloudfront-api":      {"0 to add, 1 to change, 0 to destroy", true},
	}
	for _, p := range a.Projects {
		w, ok := want[p.Dir]
		if !ok || p.Workspace != "default" || p.Plan != w.plan || p.Changes != w.changes || p.Applied != "" {
			t.Errorf("%+v", p)
		}
	}
	if s := a.Summary(); s != "4 PROJECTS, 2 CHANGE" {
		t.Errorf("summary %q", s)
	}
}

func TestADiscardAfterThePlanMeansThePlansAreGone(t *testing.T) {
	t0 := time.Date(2026, 11, 28, 2, 51, 0, 0, time.UTC)
	plan := atlantisComment{At: t0, Body: "Ran Plan for 4 projects:\n..."}
	discard := atlantisComment{At: t0.Add(13 * time.Hour), Body: "All Atlantis locks for this PR have been unlocked and plans discarded"}
	if a := readAtlantis(realStatuses, []atlantisComment{discard, plan}); !a.Discarded {
		t.Fatal("a discard newer than the plan must mark the plans gone, whatever order the comments arrive in")
	}
	replan := atlantisComment{At: t0.Add(20 * time.Hour), Body: "Ran Plan for dir: `x` workspace: `default`"}
	if a := readAtlantis(realStatuses, []atlantisComment{plan, discard, replan}); a.Discarded {
		t.Fatal("a plan after the discard stands")
	}
}

func TestReadsFailedPendingAndAppliedProjects(t *testing.T) {
	a := readAtlantis([]atlantisStatus{
		{"atlantis/plan: envs/dev/default", "FAILURE", "Plan failed."},
		{"atlantis/plan: envs/prod/default", "PENDING", "Planning..."},
		{"atlantis/plan: envs/stage/default", "SUCCESS", "Plan: 0 to add, 0 to change, 0 to destroy."},
		{"atlantis/apply: envs/stage/default", "SUCCESS", "Apply succeeded."},
		{"atlantis/plan: dev-core", "SUCCESS", "Plan succeeded."},
	}, nil)
	got := map[string]AtlantisProject{}
	for _, p := range a.Projects {
		got[p.Dir] = p
	}
	if got["envs/dev"].Plan != "failed" || got["envs/prod"].Plan != "planning" {
		t.Errorf("%+v", a.Projects)
	}
	if s := got["envs/stage"]; s.Plan != "0 to add, 0 to change, 0 to destroy" || s.Changes || s.Applied != "applied" {
		t.Errorf("all-zero counts change nothing, and the apply status is read: %+v", s)
	}
	if n := got["dev-core"]; n.Workspace != "" || n.Plan != "planned" || !n.Changes {
		t.Errorf("a named project with no counts is taken as changing: %+v", n)
	}
	if readAtlantis([]atlantisStatus{{"ci/build", "SUCCESS", "ok"}}, nil) != nil {
		t.Error("no Atlantis statuses or comments: nil")
	}
}
