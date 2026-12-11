package github

import (
	"context"
	"errors"
	"maps"
	"strings"
	"testing"
	"time"
)

// fakeGH answers gh api calls by path, and records them.
type fakeGH struct {
	answers map[string]string // path -> JSON
	fail    map[string]bool
	calls   []string
}

func (f *fakeGH) run(_ context.Context, name string, args ...string) ([]byte, error) {
	if name != GH || len(args) != 2 || args[0] != "api" {
		return nil, errors.New("unexpected command: " + name + " " + strings.Join(args, " "))
	}
	f.calls = append(f.calls, args[1])
	if f.fail[args[1]] {
		return nil, errors.New("exit status 1: HTTP 502")
	}
	a, ok := f.answers[args[1]]
	if !ok {
		return nil, errors.New("exit status 1: HTTP 404: Not Found")
	}
	return []byte(a), nil
}

const (
	runPath     = "repos/acme/widgets/actions/runs/123"
	pendingPath = runPath + "/pending_deployments"
	waitingRun  = `{"id":123,"name":"publish","display_title":"release 2.1.0","status":"waiting","conclusion":null,
		"head_sha":"abc1234def","html_url":"https://github.com/acme/widgets/actions/runs/123"}`
	pending = `[{"environment":{"id":77,"name":"production"},"wait_timer":0,"current_user_can_approve":true,
		"reviewers":[{"type":"User","reviewer":{"login":"octo"}}]},
		{"environment":{"id":78,"name":"staging"},"wait_timer":5,"current_user_can_approve":false,"reviewers":[]},
		{"environment":{"name":"broken"},"current_user_can_approve":true}]`
)

func TestARunWaitingForReviewIsReadWithItsEnvironments(t *testing.T) {
	resetAdminSeen()
	gh := &fakeGH{answers: map[string]string{runPath: waitingRun, pendingPath: pending, repoPath: notAdmin}}
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	r, err := FetchRun(context.Background(), gh.run, "acme/widgets", 123, now)
	if err != nil {
		t.Fatal(err)
	}
	// staging waits on a review GitHub will not take from you: one read says you are not an admin who could start it.
	if strings.Join(gh.calls, " ") != runPath+" "+pendingPath+" "+repoPath {
		t.Fatalf("calls %v", gh.calls)
	}
	if r.Key != "acme/widgets/runs/123" || r.Status != "waiting" || r.HeadSha != "abc1234def" || r.Name != "publish" ||
		r.Title != "release 2.1.0" || r.URL != "https://github.com/acme/widgets/actions/runs/123" || !r.ReadAt.Equal(now) {
		t.Fatalf("run %+v", r)
	}
	if len(r.Waiting) != 2 || r.Waiting[0] != (Waiting{EnvID: 77, Env: "production", CanApprove: true}) ||
		r.Waiting[1] != (Waiting{EnvID: 78, Env: "staging", WaitTimer: 5}) {
		t.Fatalf("waiting %+v", r.Waiting)
	}
	if a := r.Approvable(); len(a) != 1 || a[0].EnvID != 77 {
		t.Fatalf("approvable %+v", a)
	}
	if w, ok := r.WaitsOn(78); !ok || w.CanApprove {
		t.Fatalf("waits on staging: %+v %v", w, ok)
	}
	if _, ok := r.WaitsOn(79); ok {
		t.Fatal("waits on an environment it does not name")
	}
}

func TestACompletedRunCostsOneRead(t *testing.T) {
	done := strings.Replace(waitingRun, `"status":"waiting"`, `"status":"completed"`, 1)
	gh := &fakeGH{answers: map[string]string{runPath: done, pendingPath: pending}}
	r, err := FetchRun(context.Background(), gh.run, "acme/widgets", 123, time.Now())
	if err != nil || len(gh.calls) != 1 || len(r.Waiting) != 0 {
		t.Fatalf("err %v calls %v waiting %+v", err, gh.calls, r.Waiting)
	}
}

func TestRunReadsThatFailSayHowMany(t *testing.T) {
	gh := &fakeGH{answers: map[string]string{runPath: waitingRun, pendingPath: pending},
		fail: map[string]bool{"repos/acme/gadgets/actions/runs/9": true}}
	runs, err := FetchRuns(context.Background(), gh.run,
		[]string{"acme/widgets/runs/123", "acme/gadgets/runs/9", "not a key", "acme/widgets/runs/0"}, time.Now())
	if err == nil || !strings.Contains(err.Error(), "1 of 4 run reads failed") {
		t.Fatalf("err %v", err)
	}
	if len(runs) != 1 || runs["acme/widgets/runs/123"].ID != 123 {
		t.Fatalf("runs %+v", runs)
	}
	for _, c := range gh.calls {
		if strings.Contains(c, "not a key") || strings.HasSuffix(c, "/runs/0") {
			t.Fatalf("read a key that is not a run: %v", gh.calls)
		}
	}
}

func TestARunIsReadOnlyForItsOwnID(t *testing.T) {
	other := strings.Replace(waitingRun, `"id":123`, `"id":124`, 1)
	gh := &fakeGH{answers: map[string]string{runPath: other, pendingPath: pending}}
	if _, err := FetchRun(context.Background(), gh.run, "acme/widgets", 123, time.Now()); err == nil {
		t.Fatal("an answer for another run was taken")
	}
	bad := &fakeGH{answers: map[string]string{runPath: waitingRun, pendingPath: `{"message":"oops"}`}}
	if _, err := FetchRun(context.Background(), bad.run, "acme/widgets", 123, time.Now()); err == nil {
		t.Fatal("pending deployments that do not read were taken as none")
	}
	fresh := &fakeGH{answers: map[string]string{runPath: waitingRun, pendingPath: pending}}
	if _, err := FetchRun(context.Background(), fresh.run, "acme/wid gets", 123, time.Now()); err == nil || len(fresh.calls) != 0 {
		t.Fatalf("a repo name with a space was read: %v %v", err, fresh.calls)
	}
}

func TestRunKeys(t *testing.T) {
	if k := RunKey("acme/widgets", 123); k != "acme/widgets/runs/123" {
		t.Fatal(k)
	}
	for k, ok := range map[string]bool{"acme/widgets/runs/123": true, "acme/widgets#123": false, "acme/runs/1": false,
		"acme/widgets/runs/-1": false, "acme/widgets/runs/x": false, "ac me/widgets/runs/1": false} {
		if _, _, got := SplitRunKey(k); got != ok {
			t.Errorf("SplitRunKey(%q) = %v", k, got)
		}
	}
}

func TestAnApprovalIsFoundInTheReviewHistory(t *testing.T) {
	gh := &fakeGH{answers: map[string]string{runPath + "/approvals": `[
		{"state":"rejected","comment":"","user":{"login":"octo"},"environments":[{"id":78,"name":"staging"}]},
		{"state":"approved","comment":"Approved from the Stream Deck (deckd)","user":{"login":"octo"},
		 "environments":[{"id":77,"name":"production"}]}]`}}
	rv, err := FetchReviews(context.Background(), gh.run, "acme/widgets", 123)
	if err != nil || len(rv) != 2 {
		t.Fatalf("%v %+v", err, rv)
	}
	if !ApprovedBy(rv, 77, "octo") {
		t.Fatal("the approval of production by octo was missed")
	}
	if ApprovedBy(rv, 78, "octo") || ApprovedBy(rv, 77, "hubot") || ApprovedBy(nil, 77, "octo") {
		t.Fatal("a rejection, another reviewer or no history read as an approval")
	}
}

func resetAdminSeen() {
	adminSeen.Lock()
	adminSeen.m = map[string]adminRead{}
	adminSeen.Unlock()
}

const (
	repoPath  = "repos/acme/widgets"
	envPath   = repoPath + "/environments/public%20registry"
	notAdmin  = `{"full_name":"acme/widgets","permissions":{"admin":false,"push":true}}`
	isAdmin   = `{"full_name":"acme/widgets","permissions":{"admin":true,"push":true}}`
	adminsMay = `{"name":"public registry","can_admins_bypass":true}`
	// selfStarted waits on a review you may not give: you started the run, and the environment prevents self-review.
	selfStarted = `[{"environment":{"id":91,"name":"public registry"},"wait_timer":0,"current_user_can_approve":false,
		"reviewers":[{"type":"User","reviewer":{"login":"octo"}}]}]`
)

// A run you started, where the environment prevents self-review, is no review of yours to give, and GitHub's API takes
// none from you. As an admin of the repository, where the environment lets admins past its rules, you may start it on
// GitHub's page: it waits on you (Yours), and the deck does not approve it (Approvable).
func TestARunYouStartedIsYoursAsAnAdmin(t *testing.T) {
	resetAdminSeen()
	gh := &fakeGH{answers: map[string]string{runPath: waitingRun, pendingPath: selfStarted, repoPath: isAdmin, envPath: adminsMay}}
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	r, err := FetchRun(context.Background(), gh.run, "acme/widgets", 123, now)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(gh.calls, " ") != runPath+" "+pendingPath+" "+repoPath+" "+envPath {
		t.Fatalf("calls %v", gh.calls)
	}
	if len(r.Waiting) != 1 || r.Waiting[0] != (Waiting{EnvID: 91, Env: "public registry", Bypass: true}) {
		t.Fatalf("waiting %+v", r.Waiting)
	}
	if len(r.Approvable()) != 0 || len(r.Yours()) != 1 {
		t.Fatalf("approvable %+v yours %+v: shown, and never approved by the deck", r.Approvable(), r.Yours())
	}
	// What it read of the repository and the environment is kept: the run's next read costs its own two reads.
	gh.calls = nil
	if r, _ = FetchRun(context.Background(), gh.run, "acme/widgets", 123, now.Add(15*time.Second)); len(r.Waiting) != 1 ||
		!r.Waiting[0].Bypass || strings.Join(gh.calls, " ") != runPath+" "+pendingPath {
		t.Fatalf("second read: calls %v waiting %+v", gh.calls, r.Waiting)
	}
	// ...for adminFor, then it is read again.
	gh.calls = nil
	if _, err := FetchRun(context.Background(), gh.run, "acme/widgets", 123, now.Add(adminFor)); err != nil || len(gh.calls) != 4 {
		t.Fatalf("after %v: %v, calls %v: want the repository and the environment read again", adminFor, err, gh.calls)
	}
}

// Not an admin, an environment that holds admins to its rules, or an answer without the field: not yours. A read
// that fails is not kept, so the run's next read asks again.
func TestNoBypassWithoutAdminRights(t *testing.T) {
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		answers map[string]string
		fail    map[string]bool
		calls   int
	}{
		"not an admin":             {map[string]string{repoPath: notAdmin}, nil, 3},
		"admins held to the rules": {map[string]string{repoPath: isAdmin, envPath: `{"can_admins_bypass":false}`}, nil, 4},
		"no permissions answered":  {map[string]string{repoPath: `{"full_name":"acme/widgets"}`}, nil, 3},
		"no bypass field answered": {map[string]string{repoPath: isAdmin, envPath: `{"name":"public registry"}`}, nil, 4},
		"repository read fails":    {map[string]string{repoPath: isAdmin, envPath: adminsMay}, map[string]bool{repoPath: true}, 3},
		"environment read fails":   {map[string]string{repoPath: isAdmin, envPath: adminsMay}, map[string]bool{envPath: true}, 4},
	} {
		resetAdminSeen()
		answers := map[string]string{runPath: waitingRun, pendingPath: selfStarted}
		maps.Copy(answers, c.answers)
		gh := &fakeGH{answers: answers, fail: c.fail}
		r, err := FetchRun(context.Background(), gh.run, "acme/widgets", 123, now)
		if err != nil || len(r.Waiting) != 1 || r.Waiting[0].Bypass || len(r.Yours()) != 0 {
			t.Errorf("%s: err %v waiting %+v", name, err, r.Waiting)
		}
		if len(gh.calls) != c.calls {
			t.Errorf("%s: calls %v, want %d", name, gh.calls, c.calls)
		}
		if c.fail != nil {
			gh.fail = nil
			if r, _ = FetchRun(context.Background(), gh.run, "acme/widgets", 123, now.Add(time.Second)); len(r.Waiting) != 1 || !r.Waiting[0].Bypass {
				t.Errorf("%s: read again after the failure, waiting %+v", name, r.Waiting)
			}
		}
	}
}
