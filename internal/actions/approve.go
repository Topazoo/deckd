package actions

import (
	"context"
	"time"

	"github.com/topazoo/deckd/internal/engine/gates"
	"github.com/topazoo/deckd/internal/engine/github"
	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/layout"
)

func init() {
	// A hold that approves an environment a GitHub Actions run waits on, from a run a chat linked to (note 96).
	Register("approveRun", Handler{Effect: Do, Run: approveRun})
}

// ApproveReadWait and ApproveReads pace the read back after an approval: GitHub is read every ApproveReadWait, at
// most ApproveReads times, until the environment no longer waits. Tests shorten them.
var (
	ApproveReadWait = 2 * time.Second
	ApproveReads    = 20
)

// approveRun approves the environment a key showed waiting on a run. Its gate names the run, the environment and the
// run's head commit the key drew. First it reads the chat again when the hold goes into one (askingChat: running in
// chats is on, the chat is open and still links the run), then the run (gates.CheckedDeploy: the same head, the
// environment still waiting, still yours to approve). Then it types the gh api call it checked into that chat, so the
// chat sees it done (note 88), or, held where no chat can take it, runs that call itself. It says APPROVED only once
// GitHub's review history holds your approval of that environment: an environment also stops waiting when someone
// rejects the run or cancels it.
func approveRun(ctx context.Context, e *Env, a layout.Action) Result {
	if a.Gate == nil || a.Gate.Kind != gates.Deploy {
		return Result{Word: "NO GATE"}
	}
	if !layout.GateOn(e.Cfg, *a.Gate) {
		return Result{Word: "GATES OFF"}
	}
	if gates.Login() == "" { // the read back could not tell your approval from someone else's: a deck that does not
		return Result{Word: "NO LOGIN"} // know who you are runs nothing, as for merges
	}
	g := *a.Gate
	checks := map[string]any{"run": g.RunKey(), "env": g.Env, "envId": g.EnvID, "head": g.MatchHead}
	inChat := a.Session != ""
	var s live.SessionSnap
	if inChat {
		var word string
		if s, word = askingChat(e, a); word != "" {
			return Result{Word: word, Checks: checks}
		}
	}
	args, word := gates.CheckedDeploy(ctx, g, e.FetchRun)
	if word != "" {
		return Result{Word: word, Checks: checks}
	}
	var r Result
	if inChat {
		r = typeIntoChat(ctx, e, s, layout.ShellLine(append([]string{"gh"}, args...)))
		r.Checks = checks
		if !r.OK || e.DryRun {
			return r
		}
	} else {
		cmd := append([]string{github.GH}, args...)
		if e.DryRun {
			return Result{OK: true, Word: "DRY RUN", Cmd: cmd, Checks: checks}
		}
		out, err := e.Exec(ctx, github.GH, args...)
		if err != nil {
			return Result{Word: "GITHUB SAID NO", Cmd: cmd, Out: firstLine(string(out)), Checks: checks}
		}
		r = Result{OK: true, Cmd: cmd, Checks: checks, Out: firstLine(string(out))}
	}
	defer func() {
		if e.Hub != nil {
			e.Hub.Refresh("github")
		}
	}()
	for i := 0; i < ApproveReads && ctx.Err() == nil; i++ {
		select {
		case <-ctx.Done():
		case <-time.After(ApproveReadWait):
			run, err := e.FetchRun(ctx, g.Repo, g.RunID)
			if err != nil {
				continue
			}
			if _, waits := run.WaitsOn(g.EnvID); waits {
				continue
			}
			reviews, err := e.Reviews(ctx, g.Repo, g.RunID)
			if err == nil && github.ApprovedBy(reviews, g.EnvID, gates.Login()) {
				r.OK, r.Word, r.Lines = true, "APPROVED", nil
				if inChat {
					r.Lines = []string{"APPROVED", "IN THE CHAT"}
				}
				return r
			}
			// It stopped waiting, but not with your approval: someone rejected it, or the run was cancelled.
			r.OK, r.Word, r.Lines = false, "NOT APPROVED", nil
			return r
		}
	}
	// Sent, but GitHub has not said so: the chat shows what gh printed; the run's page says where it stands.
	r.OK, r.Word, r.Lines = false, "SEE THE RUN", nil
	if inChat {
		r.Word = "SEE THE CHAT"
	}
	return r
}
