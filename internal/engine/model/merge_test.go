package model

import (
	"fmt"
	"testing"
	"time"
)

// Merge takes what an earlier part of the same transcript mentioned, read after a start (a start reads only the end):
// what the session holds stays unless the earlier read saw it later, each map keeps its newest, and nothing of the
// turn's state moves.
func TestMergeTakesEarlierMentionsAndKeepsTheNewest(t *testing.T) {
	t0 := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	live := New("s")
	live.PRs["a/b#1"] = PRRef{Repo: "a/b", Number: 1, At: t0}
	live.Links["https://claude.ai/artifact/aaaaaaaaaaaaaaaaaaaaaa"] = Link{URL: "https://claude.ai/artifact/aaaaaaaaaaaaaaaaaaaaaa", Kind: "artifact", At: t0}
	live.Threads["C1:1.1"] = Thread{Channel: "C1", TS: "1.1", At: t0, Sent: true}
	live.LastOrigin, live.LastText = Person, "the newest words"

	early := New("s")
	early.PRs["a/b#1"] = PRRef{Repo: "a/b", Number: 1, At: t0.Add(-time.Hour)}
	early.PRs["a/b#2"] = PRRef{Repo: "a/b", Number: 2, At: t0.Add(-time.Hour)}
	early.Links["https://claude.ai/artifact/bbbbbbbbbbbbbbbbbbbbbb"] = Link{URL: "https://claude.ai/artifact/bbbbbbbbbbbbbbbbbbbbbb", Kind: "artifact", At: t0.Add(-time.Hour)}
	early.Titles["https://claude.ai/artifact/bbbbbbbbbbbbbbbbbbbbbb"] = "Quarterly plan"
	early.Threads["C1:1.1"] = Thread{Channel: "C1", TS: "1.1", At: t0.Add(-time.Hour)}
	early.Threads["C2:2.2"] = Thread{Channel: "C2", TS: "2.2", At: t0.Add(-time.Hour), Sent: true}
	early.Jira["SHIP-1"] = t0.Add(-time.Hour)
	early.Files["/tmp/report.html"] = t0.Add(-time.Hour)
	early.LastOrigin, early.LastText = Agent, "older words"

	live.Merge(early)
	if p := live.PRs["a/b#1"]; !p.At.Equal(t0) || len(live.PRs) != 2 {
		t.Errorf("PRs %v", live.PRs)
	}
	if len(live.Links) != 2 || live.Titles["https://claude.ai/artifact/bbbbbbbbbbbbbbbbbbbbbb"] != "Quarterly plan" {
		t.Errorf("links %v titles %v", live.Links, live.Titles)
	}
	if th := live.Threads["C1:1.1"]; !th.Sent || !th.At.Equal(t0) || !live.Threads["C2:2.2"].Sent {
		t.Errorf("threads %v", live.Threads)
	}
	if len(live.Jira) != 1 || len(live.Files) != 1 {
		t.Errorf("jira %v files %v", live.Jira, live.Files)
	}
	if live.LastOrigin != Person || live.LastText != "the newest words" {
		t.Errorf("the turn's state moved: %v %q", live.LastOrigin, live.LastText)
	}
}

// Each map keeps at most maxPerMap entries after a merge, the newest.
func TestMergeKeepsTheNewestWithinTheCap(t *testing.T) {
	t0 := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	live, early := New("s"), New("s")
	for i := range maxPerMap {
		k := fmt.Sprintf("a/b#%d", i+1)
		live.PRs[k] = PRRef{Repo: "a/b", Number: i + 1, At: t0.Add(time.Duration(i) * time.Second)}
	}
	for i := range 50 {
		k := fmt.Sprintf("c/d#%d", i+1)
		early.PRs[k] = PRRef{Repo: "c/d", Number: i + 1, At: t0.Add(-time.Hour)}
		early.Files[fmt.Sprintf("/f%d", i)] = t0
	}
	live.Merge(early)
	if len(live.PRs) != maxPerMap {
		t.Fatalf("%d PRs, want %d", len(live.PRs), maxPerMap)
	}
	for k := range live.PRs {
		if k[0] == 'c' {
			t.Fatalf("an older PR %s pushed out a newer one", k)
		}
	}
}
