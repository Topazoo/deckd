package github

import (
	"encoding/json"
	"testing"
	"time"
)

// rawWithRecent is a PR the bot approved at 10:00 whose last commits are given (oldest first).
func rawWithRecent(t *testing.T, recent string) *rawPR {
	t.Helper()
	body := `{"number": 9, "title": "spec change", "url": "https://github.com/acme/spec/pull/9", "state": "OPEN", "baseRefName": "main",
		"headRefOid": "abc123", "commits": {"nodes": [{"commit": {"committedDate": "2026-12-08T11:00:00Z"}}]},
		"recent": {"nodes": [` + recent + `]},
		"reviews": {"nodes": [{"author": {"login": "review-bot"}, "state": "APPROVED", "submittedAt": "2026-12-08T10:00:00Z"}]}}`
	var pr rawPR
	if err := json.Unmarshal([]byte(body), &pr); err != nil {
		t.Fatal(err)
	}
	return &pr
}

const (
	codeAt9    = `{"commit": {"committedDate": "2026-12-08T09:00:00Z", "messageHeadline": "feat: add the field", "parents": {"totalCount": 1}, "signature": {"isValid": true, "signer": {"login": "someone"}}}}`
	updateAt11 = `{"commit": {"committedDate": "2026-12-08T11:00:00Z", "messageHeadline": "Merge branch 'main' into feat/field", "parents": {"totalCount": 2}, "signature": {"isValid": true, "signer": {"login": "web-flow"}}}}`
)

// GitHub's Update branch merge brings the branch up to date with its base and adds no code to review, so the bot's
// approval before it stays fresh. In a repo that requires up-to-date branches it read BOT: OLD after each update, 21
// of 48 merges in a week, and all 22 such cases in the audit were GitHub's own merges (audit 2026-12-08). A merge
// made anywhere else may carry hand-made conflict fixes, and a code commit is new code: both still make it old.
func TestAnUpdateFromTheBaseKeepsTheBotsApproval(t *testing.T) {
	Bot = "review-bot"
	t.Cleanup(func() { Bot = "" })
	for _, c := range []struct {
		name, recent, want string
	}{
		{"GitHub's update from main", codeAt9 + "," + updateAt11, "approved"},
		{"two updates", codeAt9 + "," + updateAt11 + "," + updateAt11, "approved"},
		{"a merge made on a laptop", codeAt9 + `,{"commit": {"committedDate": "2026-12-08T11:00:00Z", "messageHeadline": "Merge remote-tracking branch 'origin/main' into feat/field", "parents": {"totalCount": 2}, "signature": {"isValid": true, "signer": {"login": "someone"}}}}`, "stale"},
		{"a laptop merge named like GitHub's", codeAt9 + `,{"commit": {"committedDate": "2026-12-08T11:00:00Z", "messageHeadline": "Merge branch 'main' into feat/field", "parents": {"totalCount": 2}, "signature": null}}`, "stale"},
		{"GitHub's merge of another branch", codeAt9 + `,{"commit": {"committedDate": "2026-12-08T11:00:00Z", "messageHeadline": "Merge branch 'release' into feat/field", "parents": {"totalCount": 2}, "signature": {"isValid": true, "signer": {"login": "web-flow"}}}}`, "stale"},
		{"an edit on github.com", codeAt9 + `,{"commit": {"committedDate": "2026-12-08T11:00:00Z", "messageHeadline": "Update spec.yaml", "parents": {"totalCount": 1}, "signature": {"isValid": true, "signer": {"login": "web-flow"}}}}`, "stale"},
		{"a code commit after the update", codeAt9 + "," + updateAt11 + `,{"commit": {"committedDate": "2026-12-08T11:30:00Z", "messageHeadline": "fix: typo", "parents": {"totalCount": 1}}}`, "stale"},
		{"only updates in view", updateAt11, "stale"},
	} {
		if got := Summarize("acme/spec#9", rawWithRecent(t, c.recent), time.Now()).Bot; got != c.want {
			t.Errorf("%s: bot %q, want %q", c.name, got, c.want)
		}
	}
}
