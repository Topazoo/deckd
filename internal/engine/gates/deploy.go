package gates

import (
	"context"
	"strconv"

	"github.com/topazoo/deckd/internal/engine/github"
)

// RunGate is the deploy gate for a run a chat linked to: repo "owner/name" and the run's id, as the link gave them.
// ok is false for anything that is not a run.
func RunGate(repo, id, url string) (Gate, bool) {
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil || n <= 0 || !repoRx.MatchString(repo) {
		return Gate{}, false
	}
	return Gate{Kind: Deploy, Repo: repo, RunID: n, Cmd: url}, true
}

// RunKey is the run a deploy gate acts on ("owner/repo/runs/123"), or "".
func (g Gate) RunKey() string {
	if g.Kind != Deploy || g.Repo == "" || g.RunID <= 0 {
		return ""
	}
	return github.RunKey(g.Repo, g.RunID)
}

// PreflightDeploy checks a run a chat linked to against what GitHub last said: "" when an environment waits on you,
// one you may approve or one you may start on GitHub as an admin. Anything else keeps it off the deck: NOT READ YET,
// NOT YOUR REVIEW (it waits on someone else), NOT WAITING (most run links are CI runs, which wait on nobody).
func PreflightDeploy(r *github.WorkflowRun) Check {
	switch {
	case r == nil:
		return Check{Refusal: "NOT READ YET", Pips: []Pip{}}
	case len(r.Yours()) > 0:
		return Check{Pips: []Pip{}}
	case len(r.Waiting) > 0:
		return Check{Refusal: "NOT YOUR REVIEW", Pips: []Pip{}}
	}
	return Check{Refusal: "NOT WAITING", Pips: []Pip{}}
}

// RunFetcher reads one run again, as GitHub says now.
type RunFetcher func(ctx context.Context, repo string, id int64) (github.WorkflowRun, error)

// CheckedDeploy reads the run again just before an approval and gives gh's arguments for it when environment g.EnvID
// may be approved now: the run still waits on it, you may approve it, and the run's head commit is still the one the
// key showed (g.MatchHead), so a hold never approves a run other than the one you saw. word is why not.
func CheckedDeploy(ctx context.Context, g Gate, fetch RunFetcher) (args []string, word string) {
	if g.RunKey() == "" || g.EnvID <= 0 || fetch == nil {
		return nil, "NO RUN"
	}
	r, err := fetch(ctx, g.Repo, g.RunID)
	if err != nil {
		return nil, "CAN'T REACH GITHUB"
	}
	if g.MatchHead == "" || r.HeadSha != g.MatchHead {
		return nil, "RUN CHANGED"
	}
	w, ok := r.WaitsOn(g.EnvID)
	switch {
	case !ok:
		return nil, "NOT WAITING"
	case !w.CanApprove:
		return nil, "NOT YOUR REVIEW"
	}
	return ApproveArgs(g), ""
}

// ApproveComment is the comment GitHub keeps with an approval from the deck, so the run's page says where it came
// from.
const ApproveComment = "Approved from the Stream Deck (deckd)"

// ApproveArgs are gh's arguments that approve environment g.EnvID on run g.RunID: POST
// /repos/{repo}/actions/runs/{id}/pending_deployments with environment_ids, state and comment, which GitHub requires
// all three of. -F sends the id as a number in an array, as GitHub wants it.
func ApproveArgs(g Gate) []string {
	return []string{"api", "--method", "POST", "repos/" + g.Repo + "/actions/runs/" + strconv.FormatInt(g.RunID, 10) +
		"/pending_deployments", "-F", "environment_ids[]=" + strconv.FormatInt(g.EnvID, 10), "-f", "state=approved",
		"-f", "comment=" + ApproveComment}
}
