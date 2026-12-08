package github

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// rawWithChecks is an open PR whose head carries these check runs and statuses (JSON nodes as GitHub sends them).
func rawWithChecks(t *testing.T, nodes ...string) *rawPR {
	t.Helper()
	body := `{"number": 7, "title": "infra change", "url": "https://github.com/acme/infra/pull/7", "state": "OPEN",
		"headRefOid": "abc123", "commits": {"nodes": [{"commit": {"committedDate": "2026-12-08T09:00:00Z",
		"statusCheckRollup": {"contexts": {"nodes": [` + strings.Join(nodes, ",") + `]}}}}]}}`
	var pr rawPR
	if err := json.Unmarshal([]byte(body), &pr); err != nil {
		t.Fatal(err)
	}
	return &pr
}

// Atlantis's own statuses are not CI. An apply done one project at a time keeps the overall atlantis/apply status
// pending ("1/3 projects applied."), so every later apply and the merge read CI RUNNING; a failed apply made the
// retry read CI FAILS (41 of 57 applies on a PR's final head, audit 2026-12-08). The Atlantis rules read these
// statuses on their own, and a deck without Atlantis must not count them either (note 63).
func TestAtlantisStatusesAreNotCI(t *testing.T) {
	pr := Summarize("acme/infra#7", rawWithChecks(t,
		`{"context": "ci/build", "state": "SUCCESS", "description": "ok"}`,
		`{"context": "atlantis/plan", "state": "SUCCESS", "description": "3/3 projects planned successfully."}`,
		`{"context": "atlantis/apply", "state": "PENDING", "description": "1/3 projects applied."}`,
		`{"context": "atlantis/apply: dev/app/default", "state": "SUCCESS", "description": "Apply succeeded."}`,
		`{"context": "atlantis/policy_check", "state": "FAILURE", "description": "1 policy failed"}`,
	), time.Now())
	if pr.Checks != "pass" || pr.Pending != 0 || len(pr.Failing) != 0 {
		t.Fatalf("checks %q, pending %d, failing %v: want pass from ci/build alone", pr.Checks, pr.Pending, pr.Failing)
	}
	if pr.Atlantis == nil {
		t.Fatal("the Atlantis statuses are no longer read")
	}
	only := Summarize("acme/infra#7", rawWithChecks(t,
		`{"context": "atlantis/plan", "state": "SUCCESS", "description": "1/1 projects planned successfully."}`,
	), time.Now())
	if only.Checks != "none" {
		t.Fatalf("a PR with only Atlantis statuses: %q, want none", only.Checks)
	}
}

// Only the newest run of a check counts, as GitHub counts a required check: an older run cancelled by a newer one
// read CI FAILS after the newer one passed (14 of 242 of Peter's merges, audit 2026-12-08).
func TestOnlyTheNewestRunOfACheckCounts(t *testing.T) {
	pr := Summarize("acme/app#9", rawWithChecks(t,
		`{"name": "Unit Tests", "conclusion": "CANCELLED", "status": "COMPLETED", "startedAt": "2026-12-08T09:54:00Z"}`,
		`{"name": "Unit Tests", "conclusion": "SUCCESS", "status": "COMPLETED", "startedAt": "2026-12-08T10:00:00Z"}`,
		`{"name": "Lint", "conclusion": "SUCCESS", "status": "COMPLETED", "startedAt": "2026-12-08T09:54:00Z"}`,
	), time.Now())
	if pr.Checks != "pass" || len(pr.Failing) != 0 {
		t.Fatalf("checks %q, failing %v: want pass", pr.Checks, pr.Failing)
	}
	// The other way round, the newer run's failure stands.
	pr = Summarize("acme/app#9", rawWithChecks(t,
		`{"name": "Unit Tests", "conclusion": "FAILURE", "status": "COMPLETED", "startedAt": "2026-12-08T10:00:00Z"}`,
		`{"name": "Unit Tests", "conclusion": "SUCCESS", "status": "COMPLETED", "startedAt": "2026-12-08T09:54:00Z"}`,
	), time.Now())
	if pr.Checks != "fail" || len(pr.Failing) != 1 {
		t.Fatalf("checks %q, failing %v: want the newer run's failure", pr.Checks, pr.Failing)
	}
	// A newer run still going makes the check pending, whatever the older one said.
	pr = Summarize("acme/app#9", rawWithChecks(t,
		`{"name": "Unit Tests", "conclusion": "FAILURE", "status": "COMPLETED", "startedAt": "2026-12-08T09:54:00Z"}`,
		`{"name": "Unit Tests", "conclusion": "", "status": "IN_PROGRESS", "startedAt": "2026-12-08T10:00:00Z"}`,
	), time.Now())
	if pr.Checks != "pending" || len(pr.Failing) != 0 {
		t.Fatalf("checks %q, failing %v: want pending", pr.Checks, pr.Failing)
	}
}
