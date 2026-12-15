package prinbox

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/engine/github"
)

func pull(n int, contexts ...string) string {
	rollup := "null"
	if len(contexts) > 0 {
		rollup = fmt.Sprintf(`{"contexts":{"totalCount":%d,"nodes":[%s]}}`, len(contexts), strings.Join(contexts, ","))
	}
	return fmt.Sprintf(`{"repository":{"nameWithOwner":"org/web"},"state":"OPEN","number":%d,
		"url":"https://github.com/org/web/pull/%d","title":"fix: build","reviewDecision":"APPROVED",
		"commits":{"nodes":[{"commit":{"committedDate":"2026-12-02T10:00:00Z","statusCheckRollup":%s}}]}}`, n, n, rollup)
}

func batch(total int, cursor string, rows ...string) []byte {
	return fmt.Appendf(nil, `{"data":{"search":{"issueCount":%d,"pageInfo":{"hasNextPage":%t,"endCursor":%q},"nodes":[%s]}}}`,
		total, cursor != "", cursor, strings.Join(rows, ","))
}

func TestAccountPagesAndLatestChecks(t *testing.T) {
	const passed = `{"name":"test","status":"COMPLETED","conclusion":"SUCCESS","startedAt":"2026-12-02T11:00:00Z"}`
	const failed = `{"name":"test","status":"COMPLETED","conclusion":"FAILURE","startedAt":"2026-12-02T10:00:00Z"}`
	const running = `{"context":"build","state":"PENDING"}`
	const plan = `{"context":"atlantis/plan","state":"FAILURE"}`
	truncated := strings.Replace(pull(5, passed), `"totalCount":1`, `"totalCount":2`, 1)
	requests, kicks := 0, 0
	s := &Source{}
	s.kick = func() {
		kicks++
		v := s.Values()[Key].(Snapshot)
		if kicks == 2 && (!v.Authored.Partial || len(v.Authored.Rows) != 3) {
			t.Errorf("first page was not marked partial")
		}
	}
	s.run = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		requests++
		if name != github.GH || !slices.Equal(args[:5], []string{"api", "--hostname", "github.com", "graphql", "-f"}) ||
			!strings.HasPrefix(args[5], "query=query(") || strings.Contains(args[5], "mutation") {
			t.Fatalf("unexpected request %q", args)
		}
		switch {
		case slices.Contains(args, "q="+reviews):
			return batch(1, "", pull(9, running)), nil
		case !slices.Contains(args, "q="+authored):
			t.Fatalf("wrong scope %q", args)
		case slices.Contains(args, "cursor=next"):
			return batch(6, "", pull(4, plan), truncated, pull(6)), nil
		}
		return batch(6, "next", pull(1, failed, passed, plan), pull(2, running, failed), pull(3, running)), nil
	}
	now := time.Now()
	s.poll(t.Context(), now)
	s.poll(t.Context(), now.Add(interval-time.Second))
	snap := s.Values()[Key].(Snapshot)
	if requests != 3 || kicks != 3 || snap.Authored.Partial || len(snap.Authored.Rows) != 6 || len(snap.Reviews.Rows) != 1 {
		t.Fatalf("bad search, %d calls, %d kicks, %+v", requests, kicks, snap)
	}
	for i, want := range []string{"pass", "fail", "pending", "none", "", "none"} {
		row := snap.Authored.Rows[i]
		if row.Number != i+1 || row.Checks != want || row.Title != "fix: build" || row.Review != "APPROVED" {
			t.Errorf("row %d = %+v, want %q", i, row, want)
		}
	}
	snap.Authored.Rows[0].Title = "changed"
	if s.snap.Authored.Rows[0].Title == "changed" {
		t.Fatal("layout input aliases live data")
	}
}

func TestMalformedOrDriftingSearchCannotLookComplete(t *testing.T) {
	invalid := []string{
		strings.Replace(pull(1), "github.com", "github.com.example", 1),
		strings.Replace(pull(1), "/pull/1", "/pull/2", 1),
		strings.ReplaceAll(pull(1), "org/web", "../web"),
		strings.Replace(pull(1), "OPEN", "MERGED", 1),
	}
	s := &Source{run: func(_ context.Context, _ string, args ...string) ([]byte, error) {
		if slices.Contains(args, "cursor=next") {
			return batch(3, "", pull(4), pull(5)), nil
		}
		return batch(2, "next", append(invalid, pull(4))...), nil
	}}
	list, err := s.read(t.Context(), authored, time.Now())
	if err != nil || !list.Partial || len(list.Rows) != 2 || list.Rows[0].Number != 4 || list.Rows[1].Number != 5 {
		t.Fatalf("unsafe or duplicate rows: %+v %v", list, err)
	}
	for _, reply := range []string{"{}", `{"errors":[{"message":"failed"}]}`, `{"data":{"search":{"issueCount":0}}}`} {
		s.run = func(context.Context, string, ...string) ([]byte, error) { return []byte(reply), nil }
		if _, err := s.read(t.Context(), authored, time.Now()); err == nil {
			t.Errorf("%s accepted as a valid empty list", reply)
		}
	}
}

func TestQuietFailuresSnapshotsAndRateBudget(t *testing.T) {
	quiet, calls := true, 0
	s := &Source{quiet: func() bool { return quiet }}
	s.run = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		calls++
		if slices.Contains(args, "q="+reviews) {
			return batch(0, ""), nil
		}
		if calls > 2 {
			return nil, errors.New("offline")
		}
		return batch(1, "", pull(4)), nil
	}
	now := time.Now()
	s.poll(t.Context(), now)
	if calls != 0 {
		t.Fatal("requested GitHub data while hidden")
	}
	quiet = false
	s.poll(t.Context(), now)
	if !s.snap.Authored.Fresh(now) || s.snap.Authored.Fresh(now.Add(-time.Second)) || s.snap.Authored.Fresh(now.Add(3*interval)) {
		t.Fatal("wrong source age")
	}
	s.poll(t.Context(), now.Add(interval))
	if s.snap.Authored.Fresh(now.Add(interval)) || len(s.snap.Authored.Rows) != 1 || !s.snap.Reviews.Fresh(now.Add(interval)) {
		t.Fatal("failed read lost prior rows or invalidated successful empty search")
	}
	calls = 0
	s.run = func(context.Context, string, ...string) ([]byte, error) {
		calls++
		limit := fmt.Sprintf(`"rateLimit":{"remaining":10,"resetAt":%q},`, now.Add(time.Hour).Format(time.RFC3339))
		return []byte(strings.Replace(string(batch(0, "")), `"search"`, limit+`"search"`, 1)), nil
	}
	s.poll(t.Context(), now.Add(2*interval))
	s.poll(t.Context(), now.Add(4*interval))
	if calls != 1 {
		t.Fatalf("issued %d requests while budget was low", calls)
	}
}
