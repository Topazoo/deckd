package gates

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/engine/github"
)

var (
	sha  = strings.Repeat("a", 40)
	sha2 = strings.Repeat("b", 40)
	now  = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
)

func good(mut ...func(*github.PR)) github.PR {
	p := github.PR{Key: "Org/repo#7", Repo: "Org/repo", Number: 7, State: "OPEN", Author: Login(), Mergeable: "MERGEABLE",
		Checks: "pass", Review: "APPROVED", Bot: "approved", MergeState: "CLEAN", HeadOid: sha, ReadAt: now}
	for _, m := range mut {
		m(&p)
	}
	return p
}

func TestParsesHisMergeShapes(t *testing.T) {
	g := Parse("gh pr merge 750 --squash -R ledgerly/feed-ingest --delete-branch")
	if g.Kind != Merge || g.Number != 750 || g.Repo != "ledgerly/feed-ingest" || g.Method != "squash" || !g.DeleteBranch {
		t.Fatalf("%+v", g)
	}
	if m := Parse("gh pr merge 12 --repo Org/r --merge").Method; m != "merge" {
		t.Fatalf("method %q", m)
	}
}

// Six of the author's typed merges gave --delete-branch a value; the JavaScript parser read "=false" as true.
func TestDeleteBranchValue(t *testing.T) {
	for cmd, want := range map[string]bool{
		"gh pr merge 1 --repo O/r --squash --delete-branch":       true,
		"gh pr merge 1 --repo O/r --squash --delete-branch=false": false,
		"gh pr merge 1 --repo O/r --squash --delete-branch=true":  true,
		"gh pr merge 1 --repo O/r --squash -d":                    true,
		"gh pr merge 1 --repo O/r --squash":                       false,
	} {
		if g := Parse(cmd); g.Kind != Merge || g.DeleteBranch != want {
			t.Errorf("%s: %+v", cmd, g)
		}
	}
	if g := Parse("gh pr merge 1 --repo O/r --delete-branch=maybe"); g.Kind != Raw {
		t.Errorf("an unreadable value must go to raw: %+v", g)
	}
}

func TestShortFlagsURLsAndValues(t *testing.T) {
	g := Parse(`gh pr merge https://github.com/Org/repo/pull/42 -r --subject "fix(x): y z"`)
	if g.Kind != Merge || g.Repo != "Org/repo" || g.Number != 42 || g.Method != "rebase" || g.Subject != "fix(x): y z" {
		t.Fatalf("%+v", g)
	}
	if g := Parse("gh pr merge 3 --repo=Org/repo -s"); g.Kind != Merge || g.Repo != "Org/repo" {
		t.Fatalf("%+v", g)
	}
	if g := Parse("gh pr merge 3 --repo Org/repo --match-head-commit " + sha); g.MatchHead != sha {
		t.Fatalf("%+v", g)
	}
}

func TestLinesTheDeckLeavesToHim(t *testing.T) {
	for _, c := range []string{
		"gh pr merge 1 --repo O/r; rm -rf x",
		"gh pr merge 1 --repo O/r && echo",
		"gh pr merge $(echo 1) --repo O/r",
		"gh pr merge 1 --repo O/r | tee",
		"gh pr merge 1 --repo O/r --auto",
		"gh pr merge 1 --repo O/r --admin",
		"gh pr merge 1 --repo O/r --squash --merge",
		"gh pr merge 1 --repo O/r --bogus",
		"gh pr merge --repo O/r",
		"gh pr merge 1 --repo O/r --subject \"$(id)\"",
		"gh pr merge 1 --repo 'O/r",
		"gh pr comment 1 --repo O/r --body 'atlantis plan -d x'",
		"gh pr comment 1 --repo O/r --body 'atlantis apply -x y'",
		"gh pr comment 1 --repo O/r --body-file f",
		"for n in 1 2; do gh pr merge $n; done",
		"gh pr merge 1 --repo O/r\ngh pr merge 2 --repo O/r",
	} {
		if g := Parse(c); g.Kind != Raw || g.Why == "" {
			t.Errorf("%q: %+v", c, g)
		}
	}
}

func TestApply(t *testing.T) {
	a := Parse(`gh pr comment 1157 --repo ledgerly/platform --body "atlantis apply -d envs/dev"`)
	if a.Kind != Apply || a.Dir != "envs/dev" || a.Number != 1157 {
		t.Fatalf("%+v", a)
	}
	if a := Parse(`gh pr comment 9 --repo O/r --body "atlantis apply"`); a.Kind != Apply || a.Dir != "" {
		t.Fatalf("%+v", a)
	}
	if a := Parse(`gh pr comment 9 -R O/r -b 'atlantis apply -p dev-core'`); a.Kind != Apply || a.Project != "dev-core" {
		t.Fatalf("%+v", a)
	}
}

func TestChainsBecomeBatches(t *testing.T) {
	b := Parse("gh pr merge 1 --repo O/a --squash && gh pr merge 2 --repo O/b --squash --delete-branch")
	if b.Kind != Batch || len(b.Steps) != 2 || b.Steps[1].Number != 2 || !b.Steps[1].DeleteBranch {
		t.Fatalf("%+v", b)
	}
	if ks := b.Keys(); !slices.Equal(ks, []string{"O/a#1", "O/b#2"}) {
		t.Fatalf("keys %v", ks)
	}
	if g := Parse("gh pr merge 1 --repo O/a && git push"); g.Kind != Raw {
		t.Fatalf("a chain with another command must go to raw: %+v", g)
	}
}

func TestPreflightOrder(t *testing.T) {
	g := Parse("gh pr merge 7 --repo Org/repo --squash")
	cases := []struct {
		mut  func(*github.PR)
		word string
	}{
		{func(p *github.PR) { p.State = "MERGED" }, "MERGED"},
		{func(p *github.PR) { p.State = "CLOSED" }, "CLOSED"},
		{func(p *github.PR) { p.Author = "someone" }, "NOT YOURS"},
		{func(p *github.PR) { p.Draft = true }, "DRAFT"},
		{func(p *github.PR) { p.Mergeable = "CONFLICTING" }, "CONFLICT"},
		{func(p *github.PR) { p.Checks = "fail" }, "CI FAILS"},
		{func(p *github.PR) { p.Checks = "pending" }, "CI RUNNING"},
		{func(p *github.PR) { p.Checks = "none" }, "NO CHECKS"},
		{func(p *github.PR) { p.Review = "REVIEW_REQUIRED" }, "UNAPPROVED"},
		{func(p *github.PR) { p.Review = "CHANGES_REQUESTED" }, "UNAPPROVED"},
		{func(p *github.PR) { p.Review = ""; p.MergeState = "BLOCKED" }, "BLOCKED"},
		{func(p *github.PR) { p.Bot = "changes" }, "BOT: FIX"},
		{func(p *github.PR) { p.Bot = "comment" }, "BOT: READ"},
		{func(p *github.PR) { p.Bot = "stale" }, "BOT: OLD"},
		{func(p *github.PR) { p.MergeState = "BEHIND" }, "BEHIND"},
		{func(p *github.PR) { p.MergeState = "BLOCKED" }, "BLOCKED"},
		{func(p *github.PR) { p.MergeState = "UNKNOWN" }, "CHECKING"},
		{func(p *github.PR) { p.ReadAt = now.Add(-time.Minute) }, "STALE"},
	}
	for _, c := range cases {
		pr := good(c.mut)
		if got := Preflight(g, &pr, now).Refusal; got != c.word {
			t.Errorf("want %s, got %q", c.word, got)
		}
	}
	pr := good()
	if got := Preflight(g, &pr, now).Refusal; got != "" {
		t.Errorf("clean PR refused: %s", got)
	}
	pr = good(func(p *github.PR) { p.Review = "" })
	if got := Preflight(g, &pr, now).Refusal; got != "" {
		t.Errorf("a repo with no review rule merges once GitHub says it is clean: %s", got)
	}
	pr = good(func(p *github.PR) { p.Bot = "none" })
	if got := Preflight(g, &pr, now).Refusal; got != "" {
		t.Errorf("repos without Review Bot can still merge on approval: %s", got)
	}
	pinned := Parse("gh pr merge 7 --repo Org/repo --match-head-commit " + sha2)
	pr = good()
	if got := Preflight(pinned, &pr, now).Refusal; got != "NEW PUSH" {
		t.Errorf("an offer pinned to another head: %q", got)
	}
}

func TestArgv(t *testing.T) {
	pr := good()
	a := Argv(Parse("gh pr merge 7 --repo Org/repo --squash --delete-branch"), &pr)
	if !slices.Equal(a, []string{"pr", "merge", "7", "--repo", "Org/repo", "--squash", "--match-head-commit", sha, "--delete-branch"}) {
		t.Fatalf("%q", a)
	}
	a = Argv(Parse("gh pr merge 7 --repo Org/repo --squash --delete-branch=false"), &pr)
	if slices.Contains(a, "--delete-branch") {
		t.Fatalf("kept branch was deleted: %q", a)
	}
	a = Argv(Parse(`gh pr comment 7 --repo Org/repo --body "atlantis apply -d envs/dev"`), &pr)
	if !slices.Equal(a, []string{"pr", "comment", "7", "--repo", "Org/repo", "--body", "atlantis apply -d envs/dev"}) {
		t.Fatalf("%q", a)
	}
	pr.HeadOid = ""
	if a := Argv(Parse("gh pr merge 7 --repo Org/repo"), &pr); a != nil {
		t.Fatalf("no head, no merge: %q", a)
	}
}

func fakeFetch(states ...github.PR) Fetcher {
	i := 0
	return func(_ context.Context, keys []string) (map[string]github.PR, error) {
		s := states[min(i, len(states)-1)]
		i++
		return map[string]github.PR{keys[0]: s}, nil
	}
}

func TestRunRefusesANewPush(t *testing.T) {
	ran := false
	r := Run(context.Background(), Parse("gh pr merge 7 --repo Org/repo"), Seen{"Org/repo#7": sha},
		fakeFetch(good(func(p *github.PR) { p.HeadOid = sha2 })),
		func(context.Context, string, ...string) ([]byte, error) { ran = true; return nil, nil }, false)
	if r.Word != "NEW PUSH" || ran {
		t.Fatalf("%+v ran=%v", r, ran)
	}
}

func TestRunRefusesOnTheFreshRead(t *testing.T) {
	ran := false
	r := Run(context.Background(), Parse("gh pr merge 7 --repo Org/repo"), Seen{"Org/repo#7": sha},
		fakeFetch(good(func(p *github.PR) { p.Checks = "fail" })),
		func(context.Context, string, ...string) ([]byte, error) { ran = true; return nil, nil }, false)
	if r.Word != "CI FAILS" || ran {
		t.Fatalf("%+v", r)
	}
}

func TestRunMergesAndReadsBack(t *testing.T) {
	var got []string
	r := Run(context.Background(), Parse("gh pr merge 7 --repo Org/repo --squash"), Seen{"Org/repo#7": sha},
		fakeFetch(good(), good(func(p *github.PR) { p.State = "MERGED" })),
		func(_ context.Context, name string, args ...string) ([]byte, error) {
			got = append([]string{name}, args...)
			return []byte("merged"), nil
		}, false)
	if !r.OK || r.Word != "MERGED" || !slices.Contains(got, "--match-head-commit") || !strings.HasSuffix(got[0], "gh") {
		t.Fatalf("%+v %q", r, got)
	}
	r = Run(context.Background(), Parse("gh pr merge 7 --repo Org/repo"), nil, fakeFetch(good(), good()),
		func(context.Context, string, ...string) ([]byte, error) { return nil, nil }, false)
	if r.OK || r.Word != "CHECK PR" {
		t.Fatalf("unconfirmed merge: %+v", r)
	}
	r = Run(context.Background(), Parse("gh pr merge 7 --repo Org/repo"), nil, fakeFetch(good()),
		func(context.Context, string, ...string) ([]byte, error) { return []byte("x"), errors.New("exit 1") }, false)
	if r.OK || r.Word != "FAILED" {
		t.Fatalf("failed merge: %+v", r)
	}
}

func TestRunWaitsWhileGitHubIsChecking(t *testing.T) {
	CheckWait = time.Millisecond
	defer func() { CheckWait = 2 * time.Second }()
	unknown := good(func(p *github.PR) { p.MergeState = "UNKNOWN" })
	ran := false
	exec := func(context.Context, string, ...string) ([]byte, error) { ran = true; return nil, nil }
	r := Run(context.Background(), Parse("gh pr merge 7 --repo Org/repo"), Seen{"Org/repo#7": sha},
		fakeFetch(unknown, good(), good(func(p *github.PR) { p.State = "MERGED" })), exec, false)
	if !r.OK || r.Word != "MERGED" || !ran {
		t.Fatalf("a merge GitHub was still checking should go through once it is clean: %+v ran=%v", r, ran)
	}
	ran = false
	r = Run(context.Background(), Parse("gh pr merge 7 --repo Org/repo"), Seen{"Org/repo#7": sha}, fakeFetch(unknown), exec, false)
	if r.OK || r.Word != "CHECKING" || ran {
		t.Fatalf("still checking after the last read must run nothing: %+v ran=%v", r, ran)
	}
	ran = false
	r = Run(context.Background(), Parse("gh pr merge 7 --repo Org/repo"), Seen{"Org/repo#7": sha},
		fakeFetch(unknown, good(func(p *github.PR) { p.HeadOid = sha2 })), exec, false)
	if r.Word != "NEW PUSH" || ran {
		t.Fatalf("a push while waiting must stop the merge: %+v ran=%v", r, ran)
	}
}

func TestApplyFollowsWhatAtlantisSays(t *testing.T) {
	plan := func(dir, ws, plan, applied string) github.AtlantisProject {
		return github.AtlantisProject{Dir: dir, Workspace: ws, Plan: plan, Applied: applied, Changes: plan != "no changes"}
	}
	staging := plan("staging/waf", "default", "no changes", "")
	prod := plan("production/waf", "default", "0 to add, 1 to change, 0 to destroy", "")
	with := func(a *github.Atlantis) github.PR { return good(func(p *github.PR) { p.Atlantis = a }) }
	bare := Parse(`gh pr comment 7 --repo Org/repo --body "atlantis apply"`)
	one := Parse(`gh pr comment 7 --repo Org/repo --body "atlantis apply -d staging/waf"`)
	cases := []struct {
		g    Gate
		pr   github.PR
		word string
	}{
		{bare, good(), "NO PLAN"},
		{one, with(&github.Atlantis{Projects: []github.AtlantisProject{prod}}), "NO PLAN"},
		{bare, with(&github.Atlantis{Projects: []github.AtlantisProject{staging, prod}}), ""},
		{one, with(&github.Atlantis{Projects: []github.AtlantisProject{staging, plan("production/waf", "default", "failed", "")}}), ""},
		{bare, with(&github.Atlantis{Projects: []github.AtlantisProject{staging, plan("production/waf", "default", "failed", "")}}), "PLAN FAILED"},
		{bare, with(&github.Atlantis{Projects: []github.AtlantisProject{plan("production/waf", "default", "planning", "")}}), "PLANNING"},
		{bare, with(&github.Atlantis{Projects: []github.AtlantisProject{staging, prod}, Discarded: true}), "PLAN GONE"},
		{one, with(&github.Atlantis{Projects: []github.AtlantisProject{plan("staging/waf", "default", "no changes", "applied")}}), "APPLIED"},
		{one, with(&github.Atlantis{Projects: []github.AtlantisProject{plan("staging/waf", "default", "no changes", "applying")}}), "APPLYING"},
		{one, good(func(p *github.PR) {
			p.Checks = "fail"
			p.Atlantis = &github.Atlantis{Projects: []github.AtlantisProject{plan("staging/waf", "default", "failed", "")}}
		}), "PLAN FAILED"},
	}
	for i, c := range cases {
		if got := Preflight(c.g, &c.pr, now).Refusal; got != c.word {
			t.Errorf("case %d: want %q, got %q", i, c.word, got)
		}
	}
	m := good() // a merge never needs a plan
	if got := Preflight(Parse("gh pr merge 7 --repo Org/repo"), &m, now).Refusal; got != "" {
		t.Errorf("merge refused for want of a plan: %q", got)
	}
}

// A merge waits for Atlantis: GitHub lets an infra PR merge with its plan unapplied (observed on two open platform
// PRs, 2026-12-07: only atlantis/plan statuses, merge state BEHIND rather than BLOCKED), which would leave the change
// unapplied on main.
func TestAMergeWaitsForTheApply(t *testing.T) {
	plan := func(dir, plan, applied string) github.AtlantisProject {
		return github.AtlantisProject{Dir: dir, Workspace: "default", Plan: plan, Applied: applied, Changes: plan != "no changes"}
	}
	merge := Parse("gh pr merge 7 --repo Org/repo --squash")
	with := func(ps ...github.AtlantisProject) github.PR {
		return good(func(p *github.PR) { p.Atlantis = &github.Atlantis{Projects: ps} })
	}
	cases := []struct {
		pr   github.PR
		word string
	}{
		{good(), ""}, // no Atlantis at all
		{with(plan("staging/waf", "no changes", "")), ""},
		{with(plan("staging/waf", "1 to add, 0 to change, 0 to destroy", "")), "APPLY FIRST"},
		{with(plan("staging/waf", "1 to add, 0 to change, 0 to destroy", "applied"), plan("production/waf", "0 to add, 1 to change, 0 to destroy", "")), "APPLY FIRST"},
		{with(plan("staging/waf", "1 to add, 0 to change, 0 to destroy", "applied"), plan("production/waf", "no changes", "")), ""},
		{with(plan("staging/waf", "1 to add, 0 to change, 0 to destroy", "failed")), "APPLY FAILED"},
		{with(plan("staging/waf", "1 to add, 0 to change, 0 to destroy", "applying")), "APPLYING"},
		{with(plan("staging/waf", "planning", "")), "PLANNING"},
		// A failing check says more than the apply it would block; a failed plan says more than the check it fails.
		{good(func(p *github.PR) {
			p.Checks = "fail"
			p.Atlantis = &github.Atlantis{Projects: []github.AtlantisProject{plan("staging/waf", "1 to add, 0 to change, 0 to destroy", "")}}
		}), "CI FAILS"},
		{good(func(p *github.PR) {
			p.Checks = "fail"
			p.Atlantis = &github.Atlantis{Projects: []github.AtlantisProject{plan("staging/waf", "failed", "")}}
		}), "PLAN FAILED"},
		{good(func(p *github.PR) {
			p.Review = "REVIEW_REQUIRED"
			p.Atlantis = &github.Atlantis{Projects: []github.AtlantisProject{plan("staging/waf", "1 to add, 0 to change, 0 to destroy", "")}}
		}), "UNAPPROVED"},
	}
	for i, c := range cases {
		if got := Preflight(merge, &c.pr, now).Refusal; got != c.word {
			t.Errorf("case %d: want %q, got %q", i, c.word, got)
		}
		if Ready(&c.pr) != (c.word == "") {
			t.Errorf("case %d: Ready disagrees with the hold's check %q", i, c.word)
		}
	}
}

func TestReadyIsTheHoldsOwnRule(t *testing.T) {
	cases := []struct {
		name string
		pr   github.PR
		want bool
	}{
		{"approved and clean", good(), true},
		{"no review rule, clean (a real PR on 2026-12-08)", good(func(p *github.PR) { p.Review = ""; p.Bot = "none" }), true},
		{"review required", good(func(p *github.PR) { p.Review = "REVIEW_REQUIRED"; p.MergeState = "BLOCKED" }), false},
		{"the Review Bot asked for changes", good(func(p *github.PR) { p.Bot = "changes" }), false},
		{"behind main", good(func(p *github.PR) { p.MergeState = "BEHIND" }), false},
		{"merged", good(func(p *github.PR) { p.State = "MERGED" }), false},
		{"someone else's", good(func(p *github.PR) { p.Author = "someone-else" }), false},
		{"draft", good(func(p *github.PR) { p.Draft = true }), false},
		{"read long ago still counts: the light ages with the read, the hold reads again", good(func(p *github.PR) { p.ReadAt = now.Add(-time.Hour) }), true},
	}
	for _, c := range cases {
		if got := Ready(&c.pr); got != c.want {
			t.Errorf("%s: Ready = %v, want %v", c.name, got, c.want)
		}
	}
	if Ready(nil) {
		t.Error("no PR data is not ready")
	}
}

func TestDryRunNeverExecutes(t *testing.T) {
	ran := false
	r := Run(context.Background(), Parse("gh pr merge 7 --repo Org/repo"), nil, fakeFetch(good()),
		func(context.Context, string, ...string) ([]byte, error) { ran = true; return nil, nil }, true)
	if r.Word != "DRY RUN" || ran {
		t.Fatalf("%+v", r)
	}
}

func TestBatchStopsAtTheFirstRefusal(t *testing.T) {
	b := Parse("gh pr merge 1 --repo Org/a && gh pr merge 2 --repo Org/b && gh pr merge 3 --repo Org/c")
	states := map[string]github.PR{
		"Org/a#1": good(func(p *github.PR) { p.Key, p.Repo, p.Number = "Org/a#1", "Org/a", 1 }),
		"Org/b#2": good(func(p *github.PR) { p.Key, p.Repo, p.Number, p.Checks = "Org/b#2", "Org/b", 2, "pending" }),
		"Org/c#3": good(func(p *github.PR) { p.Key, p.Repo, p.Number = "Org/c#3", "Org/c", 3 }),
	}
	merged := map[string]bool{}
	fetch := func(_ context.Context, keys []string) (map[string]github.PR, error) {
		p := states[keys[0]]
		if merged[keys[0]] {
			p.State = "MERGED"
		}
		return map[string]github.PR{keys[0]: p}, nil
	}
	var calls []string
	exec := func(_ context.Context, _ string, args ...string) ([]byte, error) {
		calls = append(calls, args[2])
		merged["Org/"+map[string]string{"1": "a", "2": "b", "3": "c"}[args[2]]+"#"+args[2]] = true
		return nil, nil
	}
	r := Run(context.Background(), b, nil, fetch, exec, false)
	if r.OK || r.Word != "2: CI RUNNING" || !slices.Equal(calls, []string{"1"}) {
		t.Fatalf("%+v calls %v", r, calls)
	}
}
