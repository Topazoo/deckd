package live

import (
	"slices"
	"testing"
	"time"
)

// The GitHub loop reads a PR a chat just named at once, the PRs of offered gates every 15 s, and the rest each minute,
// except merged PRs, which cannot change. Reading every PR every 15 s while any command was offered cost about 400 MB
// an hour at 60 PRs (audit 2026-12-08), and whole transcripts name many more.
func TestTheGitHubLoopReadsWhatCanChange(t *testing.T) {
	t0 := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	merged := func(k string) bool { return k == "a/b#3" }
	keys := []string{"a/b#1", "a/b#2", "a/b#3"}
	var p githubPlan
	step := func(at time.Duration, keys, gates []string, want ...string) {
		t.Helper()
		got := p.next(t0.Add(at), keys, gates, merged)
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("at %v: read %q, want %q", at, got, want)
		}
	}
	step(0, keys, nil, "a/b#1", "a/b#2", "a/b#3")             // the first read: all, merged or not (unread)
	step(5*time.Second, keys, []string{"a/b#2"})              // a gate, but not 15 s yet
	step(15*time.Second, keys, []string{"a/b#2"}, "a/b#2")    // the gate's PR alone
	step(20*time.Second, append(keys, "a/b#4"), nil, "a/b#4") // a PR a chat just named
	step(30*time.Second, append(keys, "a/b#4"), []string{"a/b#2"}, "a/b#2")
	step(40*time.Second, append(keys, "a/b#4"), nil)                            // nothing due
	step(60*time.Second, append(keys, "a/b#4"), nil, "a/b#1", "a/b#2", "a/b#4") // each minute: all but the merged one
	p.kick()
	step(61*time.Second, keys, nil, "a/b#1", "a/b#2") // a kick: all again
}
