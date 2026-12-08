package gates

import (
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/engine/github"
)

// A PR no CI runs on (a repo without CI, or a PR stacked on another's branch) read NO CHECKS for good, and its merge
// was typed by hand (4 of 242 merges in a week, audit 2026-12-08). No checks right after a push can be CI that has not
// started, so the merge waits CIStartWait from when the deck first saw the head; after that the PR merges like any
// other, as far as GitHub's own rules allow.
func TestAPRWithNoCIMergesOnceCIHadTimeToStart(t *testing.T) {
	merge := Parse("gh pr merge 7 --repo Org/repo --squash")
	for _, c := range []struct {
		name string
		mut  func(*github.PR)
		want string
	}{
		{"just pushed", func(p *github.PR) { p.Checks, p.HeadSince = "none", now.Add(-time.Minute) }, "NO CHECKS"},
		{"head time unknown", func(p *github.PR) { p.Checks = "none" }, "NO CHECKS"},
		{"no CI after the wait", func(p *github.PR) { p.Checks, p.HeadSince = "none", now.Add(-CIStartWait) }, ""},
		{"GitHub still blocks it", func(p *github.PR) {
			p.Checks, p.HeadSince, p.MergeState = "none", now.Add(-time.Hour), "BLOCKED"
		}, "BLOCKED"},
		{"behind its base", func(p *github.PR) {
			p.Checks, p.HeadSince, p.MergeState = "none", now.Add(-time.Hour), "BEHIND"
		}, "BEHIND"},
		{"CI started", func(p *github.PR) { p.Checks, p.HeadSince = "pending", now.Add(-time.Hour) }, "CI RUNNING"},
	} {
		p := good(c.mut)
		if got := Preflight(merge, &p, now).Refusal; got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	settled := good(func(p *github.PR) { p.Checks, p.HeadSince = "none", now.Add(-time.Hour) })
	if !NoCI(&settled, now) || NoCI(&settled, settled.HeadSince.Add(time.Minute)) {
		t.Error("NoCI should hold only once the wait is over")
	}
}
