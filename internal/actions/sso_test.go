package actions

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

// The sign-in check asks the session's profiles in turn until one has to use the sign-in itself.
func TestAskProfiles(t *testing.T) {
	soon, later := time.Now().Add(time.Minute), time.Now().Add(time.Hour)
	ended := "Error when retrieving token from sso: Token has expired and refresh failed"
	offline := "Could not connect to the endpoint URL"
	type answer struct {
		out   string
		fail  bool
		moves bool // the call renewed the sign-in: the cached token now ends later
	}
	cases := []struct {
		name    string
		answers map[string]answer
		want    bool
		wantErr bool
		asked   []string
	}{
		{"cached keys hide an ended session", map[string]answer{"dev": {}, "dev2": {}, "prod": {out: ended, fail: true}},
			false, false, []string{"dev", "dev2", "prod"}},
		{"the first profile that needs the sign-in renews it", map[string]answer{"dev": {}, "dev2": {moves: true}, "prod": {out: ended, fail: true}},
			true, false, []string{"dev", "dev2"}},
		{"every profile answers from its cache", map[string]answer{"dev": {}, "dev2": {}, "prod": {}},
			true, false, []string{"dev", "dev2", "prod"}},
		{"offline", map[string]answer{"dev": {out: offline, fail: true}, "dev2": {out: offline, fail: true}, "prod": {out: offline, fail: true}},
			false, true, []string{"dev", "dev2", "prod"}},
		{"one broken profile does not decide", map[string]answer{"dev": {out: "ForbiddenException: No access", fail: true}, "dev2": {}, "prod": {}},
			true, false, []string{"dev", "dev2", "prod"}},
	}
	for _, c := range cases {
		end := soon
		var asked []string
		run := func(p string) (string, error) {
			asked = append(asked, p)
			a := c.answers[p]
			if a.moves {
				end = later
			}
			if a.fail {
				return a.out, errors.New("exit status 255")
			}
			return "123456789012\n", nil
		}
		got, err := askProfiles(context.Background(), []string{"dev", "dev2", "prod"}, run, func() time.Time { return end })
		if got != c.want || (err != nil) != c.wantErr || !slices.Equal(asked, c.asked) {
			t.Errorf("%s: got %v err %v asked %v; want %v err %v asked %v", c.name, got, err, asked, c.want, c.wantErr, c.asked)
		}
	}
}
