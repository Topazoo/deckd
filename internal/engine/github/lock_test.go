package github

import (
	"slices"
	"testing"
	"time"
)

// A plan Atlantis could not run because another PR's unapplied plan holds the lock names that PR: it read PLAN
// FAILED on the PR, its plan page and its merge key, as if the change were broken (4 of 86 PRs with Atlantis in a
// week, one through its merge; audit 2026-12-08). Only the newest Ran Plan comment counts.
func TestALockedPlanNamesThePRsHoldingTheLock(t *testing.T) {
	t0 := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	failed := []atlantisStatus{{Context: "atlantis/plan: infra/app/default", State: "FAILURE", Description: "Plan failed."}}
	locked := func(n string) string {
		return "**Plan Failed**: This project is currently locked by an unapplied plan from pull #" + n +
			". To continue, delete the lock from #" + n + " or apply that plan and merge the pull request.\n"
	}
	for _, c := range []struct {
		name     string
		comments []atlantisComment
		want     []int
		word     string
	}{
		{"one lock", []atlantisComment{{At: t0, Body: "Ran Plan for 2 projects:\n" + locked("1157") + locked("1157")}}, []int{1157}, "LOCKED BY #1157"},
		{"several locks", []atlantisComment{{At: t0, Body: "Ran Plan for 3 projects:\n" + locked("896") + locked("898") + locked("896")}}, []int{896, 898}, "LOCKED BY 2 PRS"},
		{"a newer plan without a lock", []atlantisComment{{At: t0, Body: "Ran Plan for 1 project:\n" + locked("1157")},
			{At: t0.Add(time.Hour), Body: "Ran Plan for dir: `infra/app` workspace: `default`\nPlan Error"}}, nil, ""},
		{"locks then a discard", []atlantisComment{{At: t0, Body: "Ran Plan for 1 project:\n" + locked("1157")},
			{At: t0.Add(time.Hour), Body: "Locks and plans discarded for PR #7"}}, nil, ""},
	} {
		a := readAtlantis(failed, c.comments)
		if a == nil || !slices.Equal(a.LockedBy, c.want) || a.LockWord() != c.word {
			t.Errorf("%s: locked by %v (%q), want %v (%q)", c.name, a.LockedBy, a.LockWord(), c.want, c.word)
		}
	}
}
