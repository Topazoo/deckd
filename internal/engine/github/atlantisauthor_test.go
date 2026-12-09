package github

import (
	"encoding/json"
	"testing"
	"time"
)

func rawWithComment(t *testing.T, login, typename, body string) *rawPR {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"number": 7, "title": "infra change", "url": "https://github.com/acme/infra/pull/7", "state": "OPEN",
		"headRefOid": "abc123", "commits": map[string]any{"nodes": []any{map[string]any{"commit": map[string]any{
			"committedDate": "2026-12-08T09:00:00Z", "statusCheckRollup": map[string]any{"contexts": map[string]any{"nodes": []any{
				map[string]any{"context": "atlantis/plan: infra/app/default", "state": "SUCCESS", "description": "Plan: 1 to add, 0 to change, 0 to destroy."},
			}}}}}}},
		"comments": map[string]any{"nodes": []any{map[string]any{"author": map[string]any{"login": login, "__typename": typename},
			"createdAt": "2026-12-08T09:05:00Z", "body": body, "url": "https://github.com/acme/infra/pull/7#issuecomment-1"}}}})
	var pr rawPR
	if err := json.Unmarshal(b, &pr); err != nil {
		t.Fatal(err)
	}
	return &pr
}

// Only Atlantis's own comments are read as Atlantis: a GitHub App whose login names it, or the login set as
// atlantisUser for an Atlantis that runs with a user token. Any account can call itself atlantis-something and
// comment on a PR; its "Ran Plan" would become the plan key's link, and "plans discarded" would stop the apply
// (audit 2026-12-08, note 11).
func TestOnlyAtlantisItselfIsReadAsAtlantis(t *testing.T) {
	AtlantisOn = true
	t.Cleanup(func() { AtlantisUser, AtlantisOn = "", false })
	plan := "Ran Plan for dir: `infra/app` workspace: `default`"
	for _, c := range []struct {
		name, login, typename, user, body string
		planURL                           bool
		discarded                         bool
	}{
		{"the Atlantis app", "acme-atlantis", "Bot", "", plan, true, false},
		{"an account named like Atlantis", "atlantis-fan", "User", "", plan, false, false},
		{"an account discarding plans", "atlantis-fan", "User", "", "Locks and plans discarded for PR #7", false, false},
		{"another app", "acme-helper", "Bot", "", plan, false, false},
		{"the user Atlantis runs as", "infra-ops", "User", "infra-ops", plan, true, false},
		{"the Atlantis app discarding plans", "acme-atlantis", "Bot", "", "Locks and plans discarded for PR #7", false, true},
	} {
		AtlantisUser = c.user
		a := Summarize("acme/infra#7", rawWithComment(t, c.login, c.typename, c.body), time.Now()).Atlantis
		if a == nil {
			t.Fatalf("%s: no Atlantis read at all", c.name)
		}
		if (a.PlanURL != "") != c.planURL || a.Discarded != c.discarded {
			t.Errorf("%s: plan link %q, discarded %v; want link %v, discarded %v", c.name, a.PlanURL, a.Discarded, c.planURL, c.discarded)
		}
	}
}
