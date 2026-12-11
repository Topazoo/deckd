package actions

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/engine/gates"
	"github.com/topazoo/deckd/internal/engine/github"
	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/engine/model"
	"github.com/topazoo/deckd/internal/layout"
)

const runLink = "https://github.com/acme/widgets/actions/runs/77"

func waitingRun(head string, canApprove bool) github.WorkflowRun {
	return github.WorkflowRun{Key: "acme/widgets/runs/77", Repo: "acme/widgets", ID: 77, Status: "waiting", HeadSha: head, URL: runLink,
		Waiting: []github.Waiting{{EnvID: 5, Env: "production", CanApprove: canApprove}}}
}

func doneRun() github.WorkflowRun {
	r := waitingRun("abc1234", false)
	r.Status, r.Waiting = "in_progress", nil
	return r
}

// approvalChat is a chat idle at its prompt whose last reply linked the run.
func approvalChat() live.SessionSnap {
	g, _ := gates.RunGate("acme/widgets", "77", runLink)
	return live.SessionSnap{ID: "s1", Pid: 4242, Tty: "ttys004", Status: "idle", Version: "2.1.339",
		Gates: []live.GateSnap{{Gate: g, Offer: model.Offer{Kind: "deployment", Verb: "APPROVE", Repo: "acme/widgets", Ref: "77", Cmd: runLink}}}}
}

// approveEnv is runEnv with "deploy" and running in chats on, as the invented GitHub user "tester". GitHub answers each
// run read with the next of runs (the last one repeats) and the review history with reviews; gh run by the deck itself
// is recorded in execs.
func approveEnv(t *testing.T, s live.SessionSnap, reviews []github.Review, runs ...github.WorkflowRun) (*Env, *[]call, *[][]string, *int) {
	t.Helper()
	prev := gates.Login()
	gates.SetMe("tester")
	t.Cleanup(func() { gates.SetMe(prev) })
	wait, n := ApproveReadWait, ApproveReads
	ApproveReadWait, ApproveReads = time.Millisecond, 3
	t.Cleanup(func() { ApproveReadWait, ApproveReads = wait, n })
	env, calls := runEnv(t, s, "S+   ttys004\n", "ok\n")
	env.Cfg.Gates = []string{"deploy", "run"}
	reads := 0
	env.FetchRun = func(ctx context.Context, repo string, id int64) (github.WorkflowRun, error) {
		if repo != "acme/widgets" || id != 77 {
			t.Errorf("read %s %d", repo, id)
		}
		r := runs[len(runs)-1]
		if reads < len(runs) {
			r = runs[reads]
		}
		reads++
		return r, nil
	}
	env.Reviews = func(ctx context.Context, repo string, id int64) ([]github.Review, error) { return reviews, nil }
	var execs [][]string
	env.Exec = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		execs = append(execs, append([]string{name}, args...))
		return []byte(`[{"id":1}]`), nil
	}
	return env, calls, &execs, &reads
}

func approveAct(inChat bool) layout.Action {
	g, _ := gates.RunGate("acme/widgets", "77", runLink)
	g.EnvID, g.Env, g.MatchHead = 5, "production", "abc1234"
	a := layout.Action{Kind: "approveRun", Gate: &g, Label: "approve production for run acme/widgets/runs/77"}
	if inChat {
		a.Session, a.Tty, a.Text = "s1", "ttys004", runLink
	}
	return a
}

var approvedByTester = []github.Review{{State: "approved", User: "tester", Envs: []int64{5}}}

// Note 96: held, an approval is typed into the chat that linked the run, as the deck checked it (the same head, still
// waiting, still yours), and read back from GitHub until your approval is in the run's history.
func TestAnApprovalIsTypedIntoTheChatThatAsked(t *testing.T) {
	env, calls, execs, reads := approveEnv(t, approvalChat(), approvedByTester, waitingRun("abc1234", true), doneRun())
	if out := env.Perform(context.Background(), approveAct(true), false); out.OK || len(*calls) != 0 || *reads != 0 {
		t.Fatalf("a tap: %+v, calls %+v", out, *calls)
	}
	out := env.Perform(context.Background(), approveAct(true), true)
	if !out.OK || out.Word != "APPROVED" || !slices.Equal(out.Lines, []string{"APPROVED", "IN THE CHAT"}) {
		t.Fatalf("hold: %+v", out)
	}
	if len(*execs) != 0 {
		t.Fatalf("the deck ran gh itself: %q", *execs)
	}
	if len(*calls) != 2 || (*calls)[1].name != osascript {
		t.Fatalf("calls %+v", *calls)
	}
	typed := (*calls)[1].args[3]
	want := "! gh api --method POST repos/acme/widgets/actions/runs/77/pending_deployments -F 'environment_ids[]=5' -f 'state=approved' -f 'comment=Approved from the Stream Deck (deckd)'"
	if typed != "\x13\x7f\x1b[200~"+want+"\x1b[201~" {
		t.Fatalf("typed %q\nwant   %q", typed, want)
	}
	if *reads != 2 {
		t.Fatalf("%d run reads, want the check and one read back", *reads)
	}
}

// Held where no chat can take it, the deck approves it itself, with the same checks and the same read back.
func TestTheDeckApprovesItselfWhenNoChatCan(t *testing.T) {
	env, calls, execs, _ := approveEnv(t, approvalChat(), approvedByTester, waitingRun("abc1234", true), doneRun())
	out := env.Perform(context.Background(), approveAct(false), true)
	if !out.OK || out.Word != "APPROVED" || len(*calls) != 0 {
		t.Fatalf("hold: %+v calls %+v", out, *calls)
	}
	want := append([]string{github.GH}, gates.ApproveArgs(*approveAct(false).Gate)...)
	if len(*execs) != 1 || !slices.Equal((*execs)[0], want) {
		t.Fatalf("ran %q\nwant %q", *execs, want)
	}
	if rs := receipts(t, env); len(rs) != 2 || rs[1].OK == nil || !*rs[1].OK || !strings.Contains(strings.Join(rs[1].Cmd, " "), "pending_deployments") {
		t.Fatalf("receipts %+v", rs)
	}
}

// Nothing is approved unless every check passes when the hold completes.
func TestAnApprovalRefuses(t *testing.T) {
	moved := waitingRun("fff9999", true)
	cases := []struct {
		name  string
		mut   func(*Env, *layout.Action)
		run   github.WorkflowRun
		want  string
		typed bool
	}{
		{name: "deploy off", mut: func(e *Env, a *layout.Action) { e.Cfg.Gates = []string{"merge", "run"} }, want: "GATES OFF"},
		{name: "no login", mut: func(e *Env, a *layout.Action) { gates.SetMe("") }, want: "NO LOGIN"},
		{name: "not a deploy", mut: func(e *Env, a *layout.Action) { a.Gate.Kind = gates.Merge }, want: "NO GATE"},
		{name: "chat moved on", mut: func(e *Env, a *layout.Action) { a.Text = runLink + "x" }, want: "NOT ASKED NOW"},
		{name: "running in chats off", mut: func(e *Env, a *layout.Action) { e.Cfg.Gates = []string{"deploy"} }, want: "RUNNING IS OFF"},
		{name: "new head", run: moved, want: "RUN CHANGED"},
		{name: "approved already", run: doneRun(), want: "NOT WAITING"},
		{name: "not yours now", run: waitingRun("abc1234", false), want: "NOT YOUR REVIEW"},
	}
	for _, c := range cases {
		run := c.run
		if run.Key == "" {
			run = waitingRun("abc1234", true)
		}
		env, calls, execs, _ := approveEnv(t, approvalChat(), approvedByTester, run)
		a := approveAct(true)
		if c.mut != nil {
			c.mut(env, &a)
		}
		out := env.Perform(context.Background(), a, true)
		if out.OK || out.Word != c.want || len(*execs) != 0 || len(*calls) != 0 {
			t.Errorf("%s: %+v, ran %q, calls %+v; want %s and nothing run", c.name, out, *execs, *calls, c.want)
		}
	}
	env, _, execs, _ := approveEnv(t, approvalChat(), approvedByTester, waitingRun("abc1234", true))
	env.FetchRun = func(ctx context.Context, repo string, id int64) (github.WorkflowRun, error) {
		return github.WorkflowRun{}, errors.New("offline")
	}
	if out := env.Perform(context.Background(), approveAct(false), true); out.Word != "CAN'T REACH GITHUB" || len(*execs) != 0 {
		t.Errorf("offline: %+v ran %q", out, *execs)
	}
}

// An environment also stops waiting when someone rejects the run or cancels it: only your approval in the run's
// history says APPROVED. A read back that never sees it stop says where to look.
func TestOnlyYourApprovalReadsAsApproved(t *testing.T) {
	rejected := []github.Review{{State: "rejected", User: "someone", Envs: []int64{5}}}
	env, _, _, _ := approveEnv(t, approvalChat(), rejected, waitingRun("abc1234", true), doneRun())
	if out := env.Perform(context.Background(), approveAct(false), true); out.OK || out.Word != "NOT APPROVED" {
		t.Fatalf("rejected by someone else: %+v", out)
	}
	env, _, _, reads := approveEnv(t, approvalChat(), nil, waitingRun("abc1234", true))
	if out := env.Perform(context.Background(), approveAct(true), true); out.OK || out.Word != "SEE THE CHAT" || *reads != 1+ApproveReads {
		t.Fatalf("still waiting: %+v after %d reads", out, *reads)
	}
	env, _, _, _ = approveEnv(t, approvalChat(), nil, waitingRun("abc1234", true))
	if out := env.Perform(context.Background(), approveAct(false), true); out.OK || out.Word != "SEE THE RUN" {
		t.Fatalf("still waiting, the deck's own: %+v", out)
	}
	env, _, _, _ = approveEnv(t, approvalChat(), nil, waitingRun("abc1234", true))
	env.Exec = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return []byte("HTTP 422: Unprocessable Entity"), errors.New("exit status 1")
	}
	if out := env.Perform(context.Background(), approveAct(false), true); out.OK || out.Word != "GITHUB SAID NO" {
		t.Fatalf("gh failed: %+v", out)
	}
}

// A dry run says what it would run and runs nothing.
func TestADryRunApprovesNothing(t *testing.T) {
	for _, inChat := range []bool{true, false} {
		env, calls, execs, _ := approveEnv(t, approvalChat(), approvedByTester, waitingRun("abc1234", true))
		env.DryRun = true
		out := env.Perform(context.Background(), approveAct(inChat), true)
		if !out.OK || out.Word != "DRY RUN" || len(*execs) != 0 || len(*calls) != 0 {
			t.Errorf("in chat %v: %+v ran %q calls %+v", inChat, out, *execs, *calls)
		}
	}
}
