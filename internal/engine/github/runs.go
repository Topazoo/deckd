package github

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// WorkflowRun is one GitHub Actions run a chat pointed you to, as GitHub last said, with the environments that wait
// for a reviewer before the run's deployment jobs go on (note 96: a publish waiting for an npm approval).
type WorkflowRun struct {
	Key        string    `json:"key"` // "owner/repo/runs/123" (RunKey)
	Repo       string    `json:"repo"`
	ID         int64     `json:"id"`
	Name       string    `json:"name"`  // the workflow's name
	Title      string    `json:"title"` // the run's title: a commit's headline, a PR's title
	Status     string    `json:"status"`
	Conclusion string    `json:"conclusion,omitempty"`
	HeadSha    string    `json:"headSha"`
	URL        string    `json:"url"`
	Waiting    []Waiting `json:"waiting,omitempty"`
	ReadAt     time.Time `json:"readAt"`
}

// Waiting is one environment a run waits on for a review.
type Waiting struct {
	EnvID      int64  `json:"envId"`
	Env        string `json:"env"`
	CanApprove bool   `json:"canApprove"` // GitHub's current_user_can_approve: you are one of its required reviewers
	// Bypass: GitHub does not take your review here (you started the run and the environment prevents self-review,
	// or you are not one of its reviewers), but you are an admin of the repository and the environment lets admins
	// go past its rules. The run's page has "Start all waiting jobs" for that; GitHub's API has no call for it, so the
	// deck shows it and opens the page, and approves nothing itself.
	Bypass    bool `json:"bypass,omitempty"`
	WaitTimer int  `json:"waitTimer,omitempty"`
}

// Approvable are the environments the run waits on that you may approve through GitHub's API.
func (r WorkflowRun) Approvable() []Waiting {
	var out []Waiting
	for _, w := range r.Waiting {
		if w.CanApprove {
			out = append(out, w)
		}
	}
	return out
}

// Yours are the environments the run waits on for you: those you may approve, and those you may start on GitHub's
// page as an admin (Bypass).
func (r WorkflowRun) Yours() []Waiting {
	var out []Waiting
	for _, w := range r.Waiting {
		if w.CanApprove || w.Bypass {
			out = append(out, w)
		}
	}
	return out
}

// WaitsOn says whether the run still waits on environment id, and whether you may approve it.
func (r WorkflowRun) WaitsOn(id int64) (w Waiting, ok bool) {
	for _, w := range r.Waiting {
		if w.EnvID == id {
			return w, true
		}
	}
	return Waiting{}, false
}

// RunKey is the map key for a run.
func RunKey(repo string, id int64) string { return repo + "/runs/" + strconv.FormatInt(id, 10) }

// SplitRunKey reads "owner/repo/runs/123".
func SplitRunKey(k string) (repo string, id int64, ok bool) {
	repo, num, found := strings.Cut(k, "/runs/")
	if !found {
		return "", 0, false
	}
	owner, name, found := strings.Cut(repo, "/")
	id, err := strconv.ParseInt(num, 10, 64)
	if !found || err != nil || id <= 0 || !safeName.MatchString(owner) || !safeName.MatchString(name) {
		return "", 0, false
	}
	return repo, id, true
}

// FetchRuns reads the runs named by keys, one after another: the run, and while it is not completed, the
// deployments that wait for a review (a completed run cannot wait for anyone, so it costs one read). A run that
// cannot be read is absent from the map, and the error says how many could not.
func FetchRuns(ctx context.Context, run Runner, keys []string, now time.Time) (map[string]WorkflowRun, error) {
	res := map[string]WorkflowRun{}
	failed := 0
	var first error
	for _, k := range keys {
		repo, id, ok := SplitRunKey(k)
		if !ok {
			continue
		}
		r, err := FetchRun(ctx, run, repo, id, now)
		if err != nil {
			failed++
			first = cmp.Or(first, err)
			continue
		}
		res[k] = r
	}
	if failed > 0 {
		return res, fmt.Errorf("%d of %d run reads failed: %w", failed, len(keys), first)
	}
	return res, nil
}

// FetchRun reads one run with the REST API through gh: GET /repos/{repo}/actions/runs/{id}, then, unless the run is
// completed, GET .../pending_deployments, and for an environment that waits on a review GitHub will not take from you,
// whether you may start it as an admin (adminBypass).
func FetchRun(ctx context.Context, run Runner, repo string, id int64, now time.Time) (WorkflowRun, error) {
	if _, _, ok := SplitRunKey(RunKey(repo, id)); !ok {
		return WorkflowRun{}, fmt.Errorf("not a run: %q %d", repo, id)
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	path := "repos/" + repo + "/actions/runs/" + strconv.FormatInt(id, 10)
	out, err := run(ctx, GH, "api", path)
	if err != nil {
		return WorkflowRun{}, err
	}
	var raw struct {
		ID           int64  `json:"id"`
		Name         string `json:"name"`
		DisplayTitle string `json:"display_title"`
		Status       string `json:"status"`
		Conclusion   string `json:"conclusion"`
		HeadSha      string `json:"head_sha"`
		HTMLURL      string `json:"html_url"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return WorkflowRun{}, fmt.Errorf("run %s: %w", RunKey(repo, id), err)
	}
	if raw.ID != id {
		return WorkflowRun{}, fmt.Errorf("run %s: GitHub answered for run %d", RunKey(repo, id), raw.ID)
	}
	r := WorkflowRun{Key: RunKey(repo, id), Repo: repo, ID: id, Name: raw.Name, Title: raw.DisplayTitle, Status: raw.Status,
		Conclusion: raw.Conclusion, HeadSha: raw.HeadSha, URL: raw.HTMLURL, ReadAt: now}
	if r.Status == "completed" {
		return r, nil
	}
	out, err = run(ctx, GH, "api", path+"/pending_deployments")
	if err != nil {
		return WorkflowRun{}, err
	}
	var pending []struct {
		Environment struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"environment"`
		WaitTimer  int  `json:"wait_timer"`
		CanApprove bool `json:"current_user_can_approve"`
	}
	if err := json.Unmarshal(out, &pending); err != nil {
		return WorkflowRun{}, fmt.Errorf("run %s pending deployments: %w", RunKey(repo, id), err)
	}
	for _, p := range pending {
		if p.Environment.ID > 0 {
			r.Waiting = append(r.Waiting, Waiting{EnvID: p.Environment.ID, Env: p.Environment.Name, CanApprove: p.CanApprove,
				WaitTimer: p.WaitTimer})
		}
	}
	for i, w := range r.Waiting {
		if !w.CanApprove {
			r.Waiting[i].Bypass = adminBypass(ctx, run, repo, w.Env, now)
		}
	}
	return r, nil
}

// adminFor is how long the deck keeps what it read of your admin rights and an environment's rules: they seldom
// change, and a run that waits is read every 15 seconds.
const adminFor = 30 * time.Minute

var adminSeen = struct {
	sync.Mutex
	m map[string]adminRead
}{m: map[string]adminRead{}}

type adminRead struct {
	yes bool
	at  time.Time
}

// adminBypass says whether you may start the jobs waiting on environment env of repo yourself: GitHub says you are an
// admin of repo (GET /repos/{repo}: permissions.admin) and env lets admins go past its rules (GET
// /repos/{repo}/environments/{env}: can_admins_bypass). A read that fails says no, and is tried again next time.
func adminBypass(ctx context.Context, run Runner, repo, env string, now time.Time) bool {
	admin := remembered("repo "+repo, now, func() (bool, error) {
		out, err := run(ctx, GH, "api", "repos/"+repo)
		if err != nil {
			return false, err
		}
		var raw struct {
			Permissions *struct {
				Admin bool `json:"admin"`
			} `json:"permissions"`
		}
		if err := json.Unmarshal(out, &raw); err != nil || raw.Permissions == nil {
			return false, fmt.Errorf("repo %s: no permissions in GitHub's answer", repo)
		}
		return raw.Permissions.Admin, nil
	})
	if !admin {
		return false
	}
	return remembered("env "+repo+" "+env, now, func() (bool, error) {
		out, err := run(ctx, GH, "api", "repos/"+repo+"/environments/"+url.PathEscape(env))
		if err != nil {
			return false, err
		}
		var raw struct {
			CanAdminsBypass *bool `json:"can_admins_bypass"`
		}
		if err := json.Unmarshal(out, &raw); err != nil || raw.CanAdminsBypass == nil {
			return false, fmt.Errorf("environment %s of %s: no can_admins_bypass in GitHub's answer", env, repo)
		}
		return *raw.CanAdminsBypass, nil
	})
}

// remembered is read's answer, kept for adminFor under key; a read that fails is not kept, and says no.
func remembered(key string, now time.Time, read func() (bool, error)) bool {
	adminSeen.Lock()
	r, ok := adminSeen.m[key]
	adminSeen.Unlock()
	if ok && !now.Before(r.at) && now.Sub(r.at) < adminFor {
		return r.yes
	}
	yes, err := read()
	if err != nil {
		return false
	}
	adminSeen.Lock()
	adminSeen.m[key] = adminRead{yes: yes, at: now}
	adminSeen.Unlock()
	return yes
}

// Review is one review of a run's deployments: approved or rejected, by whom, for which environments.
type Review struct {
	State string  `json:"state"` // approved, rejected
	User  string  `json:"user"`
	Envs  []int64 `json:"envs"`
}

// FetchReviews reads a run's review history (GET /repos/{repo}/actions/runs/{id}/approvals): how the deck tells an
// approval it sent from an environment that stopped waiting for another reason (rejected, cancelled).
func FetchReviews(ctx context.Context, run Runner, repo string, id int64) ([]Review, error) {
	if _, _, ok := SplitRunKey(RunKey(repo, id)); !ok {
		return nil, fmt.Errorf("not a run: %q %d", repo, id)
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := run(ctx, GH, "api", "repos/"+repo+"/actions/runs/"+strconv.FormatInt(id, 10)+"/approvals")
	if err != nil {
		return nil, err
	}
	var raw []struct {
		State        string                 `json:"state"`
		User         struct{ Login string } `json:"user"`
		Environments []struct {
			ID int64 `json:"id"`
		} `json:"environments"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, fmt.Errorf("run %s reviews: %w", RunKey(repo, id), err)
	}
	reviews := make([]Review, 0, len(raw))
	for _, r := range raw {
		rv := Review{State: r.State, User: r.User.Login}
		for _, e := range r.Environments {
			rv.Envs = append(rv.Envs, e.ID)
		}
		reviews = append(reviews, rv)
	}
	return reviews, nil
}

// ApprovedBy says whether reviews hold an approval of environment env by login.
func ApprovedBy(reviews []Review, env int64, login string) bool {
	for _, r := range reviews {
		if r.State == "approved" && r.User == login && slices.Contains(r.Envs, env) {
			return true
		}
	}
	return false
}
