package github

import (
	"context"
	"testing"
	"time"
)

// GitHub keeps no push time (a commit's date is when it was made), so the deck keeps when it first read each head:
// the same head keeps its time across reads, a new head starts again. The hold reads GitHub through the same Fetch,
// so the key and the hold agree on it.
func TestFetchKeepsWhenItFirstSawAHead(t *testing.T) {
	head := "abc123"
	run := func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return []byte(`{"data": {"p0": {"pullRequest": {"number": 3, "state": "OPEN", "headRefOid": "` + head + `",
			"author": {"login": "me"}}}}}`), nil
	}
	t0 := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	read := func(at time.Time) time.Time {
		got, err := Fetch(context.Background(), run, []string{"acme/noci#3"}, at)
		if err != nil {
			t.Fatal(err)
		}
		return got["acme/noci#3"].HeadSince
	}
	if s := read(t0); !s.Equal(t0) {
		t.Fatalf("first read: %v", s)
	}
	if s := read(t0.Add(5 * time.Minute)); !s.Equal(t0) {
		t.Fatalf("same head later: %v, want %v", s, t0)
	}
	head = "def456"
	if s := read(t0.Add(6 * time.Minute)); !s.Equal(t0.Add(6 * time.Minute)) {
		t.Fatalf("new head: %v", s)
	}
}
