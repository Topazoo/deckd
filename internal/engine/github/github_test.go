package github

import (
	"context"
	"errors"
	"testing"
	"time"
)

// A chat can mention a PR that does not exist or that you cannot see (a typo, a repository from a test's output).
// GitHub then answers the batch with the PRs it found plus an error for the rest, and gh exits 1. The PRs that came
// back still count; only a batch with nothing in it is an error.
func TestOneMissingPRDoesNotHideTheOthers(t *testing.T) {
	keys := []string{"acme/api#7", "nobody/nothing#1"}
	answer := func(out string) Runner {
		return func(ctx context.Context, name string, args ...string) ([]byte, error) {
			return []byte(out), errors.New("exit status 1: GraphQL: Could not resolve to a Repository")
		}
	}
	both := `{"data": {"p0": {"pullRequest": {"number": 7, "title": "Fix it", "url": "https://github.com/acme/api/pull/7",
		"state": "OPEN", "headRefOid": "abc123", "author": {"login": "me"}}}, "p1": null},
		"errors": [{"message": "Could not resolve to a Repository with the name 'nobody/nothing'."}]}`
	got, err := Fetch(context.Background(), answer(both), keys, time.Now())
	if err != nil {
		t.Fatalf("one missing PR failed the batch: %v", err)
	}
	if _, ok := got["acme/api#7"]; !ok || len(got) != 1 {
		t.Fatalf("got %v, want acme/api#7 alone", got)
	}

	none := `{"data": {"p0": null, "p1": null}, "errors": [{"message": "Could not resolve to a Repository"}]}`
	if got, err := Fetch(context.Background(), answer(none), keys, time.Now()); err == nil {
		t.Fatalf("a batch with nothing in it read as %v, want an error", got)
	}

	if _, err := Fetch(context.Background(), answer(""), keys, time.Now()); err == nil {
		t.Fatal("gh failing with no output read as no error")
	}
}
