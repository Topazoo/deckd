package github

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"
)

// numbersIn reads each "pN: repository(...) { pullRequest(number: M)" of a query, by N.
func numbersIn(q string) map[int]int {
	out := map[int]int{}
	for _, l := range strings.Split(q, "\n") {
		l = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "query {"))
		alias, rest, ok := strings.Cut(l, ": repository(")
		if !ok || !strings.HasPrefix(alias, "p") {
			continue
		}
		i, err := strconv.Atoi(alias[1:])
		_, num, ok2 := strings.Cut(rest, "pullRequest(number: ")
		num, _, _ = strings.Cut(num, ")")
		n, err2 := strconv.Atoi(num)
		if err == nil && ok2 && err2 == nil {
			out[i] = n
		}
	}
	return out
}

// Every PR the hub asks for is read, at most 15 to a query: GitHub ends a GraphQL request that runs past 10 s, and 53
// or 60 real PRs in one query got HTTP 502 in 5 of 11 tries while the same PRs 15 at a time answered 8 of 8 (audit
// 2026-12-08). A query that fails loses only its own PRs.
func TestFetchReadsEveryPRFifteenAtATime(t *testing.T) {
	var keys []string
	for i := 1; i <= 70; i++ {
		keys = append(keys, fmt.Sprintf("acme/app#%d", i))
	}
	calls, biggest := 0, 0
	asked := map[int]bool{}
	run := func(ctx context.Context, name string, args ...string) ([]byte, error) {
		calls++
		nums := numbersIn(strings.TrimPrefix(args[len(args)-1], "query="))
		biggest = max(biggest, len(nums))
		var parts []string
		for i, n := range nums {
			asked[n] = true
			parts = append(parts, fmt.Sprintf(`"p%d": {"pullRequest": {"number": %d, "state": "OPEN", "headRefOid": "h%d"}}`, i, n, n))
		}
		if calls == 2 {
			return nil, errors.New("exit status 1: HTTP 502: Bad Gateway")
		}
		return []byte(`{"data": {` + strings.Join(parts, ",") + `}}`), nil
	}
	got, err := Fetch(context.Background(), run, keys, time.Now())
	if len(asked) != 70 || biggest > PerCall || PerCall > 15 {
		t.Fatalf("asked for %d of 70 PRs, at most %d to a query (PerCall %d)", len(asked), biggest, PerCall)
	}
	if calls != 5 {
		t.Errorf("%d queries for 70 PRs, want 5", calls)
	}
	if len(got) != 55 || err == nil || !strings.Contains(err.Error(), "1 of 5") {
		t.Errorf("one failed query of five: kept %d PRs, err %v; want the other 55 and an error saying 1 of 5", len(got), err)
	}
}

// Comment bodies are most of an answer (1.4 to 1.8 MB of each 60-PR one, audit 2026-12-08), and the deck reads them
// for two things only: the Review Bot's verdict and Atlantis's plans. With neither on, the query asks for no comments
// (note 63: not every developer uses Atlantis, and none should pay for it).
func TestCommentsAreAskedForOnlyWhenSomethingReadsThem(t *testing.T) {
	t.Cleanup(func() { Bot, AtlantisOn = "", false })
	for _, c := range []struct {
		bot      string
		atlantis bool
		want     bool
	}{{"", false, false}, {"review-bot", false, true}, {"", true, true}} {
		Bot, AtlantisOn = c.bot, c.atlantis
		q, _ := Query([]string{"acme/app#1"})
		if got := strings.Contains(q, "comments("); got != c.want {
			t.Errorf("bot %q, atlantis %v: comments asked for %v, want %v", c.bot, c.atlantis, got, c.want)
		}
	}
}

// With Atlantis off its comments are not read: nothing names its lock or links its plan. Its statuses still are, so a
// PR whose plan would change something is still kept from merging before it is applied (that rule reads statuses).
func TestAtlantisCommentsAreReadOnlyWithAtlantisOn(t *testing.T) {
	t.Cleanup(func() { AtlantisOn = false })
	pr := rawWithComment(t, "acme-atlantis", "Bot", "Ran Plan for dir: `infra/app` workspace: `default`\n"+
		"This project is currently locked by an unapplied plan from pull #1157.")
	AtlantisOn = false
	off := Summarize("acme/infra#7", pr, time.Now())
	if off.Atlantis == nil || len(off.Atlantis.Projects) != 1 || !off.Atlantis.Projects[0].Changes {
		t.Fatalf("with Atlantis off the statuses were not read: %+v", off.Atlantis)
	}
	if off.Atlantis.PlanURL != "" || len(off.Atlantis.LockedBy) != 0 {
		t.Errorf("with Atlantis off its comment was read: %+v", off.Atlantis)
	}
	AtlantisOn = true
	on := Summarize("acme/infra#7", pr, time.Now())
	if on.Atlantis == nil || on.Atlantis.PlanURL == "" || len(on.Atlantis.LockedBy) != 1 {
		t.Errorf("with Atlantis on its comment was not read: %+v", on.Atlantis)
	}
}
