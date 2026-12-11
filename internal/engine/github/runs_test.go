package github

import (
	"context"
	"errors"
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
	gh := &fakeGH{answers: map[string]string{runPath: waitingRun, pendingPath: pending}}
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	r, err := FetchRun(context.Background(), gh.run, "acme/widgets", 123, now)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(gh.calls, " ") != runPath+" "+pendingPath {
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
