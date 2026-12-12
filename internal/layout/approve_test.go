package layout

import (
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/engine/gates"
	"github.com/topazoo/deckd/internal/engine/github"
	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/engine/model"
	"github.com/topazoo/deckd/internal/face"
)

const runURL = "https://github.com/acme/widgets/actions/runs/77"

// waitingFor is a run GitHub last read at t0, waiting on the environments given, each one you may approve.
func waitingFor(envs ...string) *github.WorkflowRun {
	r := &github.WorkflowRun{Key: "acme/widgets/runs/77", Repo: "acme/widgets", ID: 77, Name: "publish", Status: "waiting",
		HeadSha: "abc1234", URL: runURL, ReadAt: t0}
	for i, e := range envs {
		r.Waiting = append(r.Waiting, github.Waiting{EnvID: int64(5 + i), Env: e, CanApprove: true})
	}
	return r
}

// withRun is a chat whose last reply linked the run, as the engine reads it: an offer, its gate, and GitHub's answer.
func withRun(s live.SessionSnap, r *github.WorkflowRun) live.SessionSnap {
	o := model.RunLinksIn("Approve it here: " + runURL)[0]
	g, _ := gates.RunGate(o.Repo, o.Ref, o.Cmd)
	s.Gates = append(s.Gates, live.GateSnap{Gate: g, Offer: o, Run: r, Check: gates.PreflightDeploy(r)})
	return s
}

func gatesOn(t *testing.T, s live.Snapshot, kinds ...string) Input {
	x := inp(t, s, NewMemory())
	x.Cfg = testCfg(t, config.Config{Gates: kinds})
	return x
}

func commandsView(x Input) [N]Key {
	x.View = View{Name: "commands"}
	return Layout(x)
}

// Note 96: a run a chat linked that waits for your approval is a key on COMMANDS. A tap opens the run, to see what it
// would deploy; a hold approves it. Held where the chat cannot take keys (no tab), the deck approves it itself.
func TestARunThatWaitsForYouIsAKeyOnCommands(t *testing.T) {
	c := withRun(ready(chat("aa01", "release", "decide", "APPROVE", 2*time.Minute)), waitingFor("production"))
	c.Tty = ""
	x := gatesOn(t, snapOf(c), "deploy")
	if k := Layout(x)[6]; k.Face.Name != "1" || k.Tap == nil || k.Tap.View != "commands" {
		t.Fatalf("COMMANDS key: %+v", k.Face)
	}
	k := commandsView(x)[2]
	if k.Face.Name != "APPROVE WIDGETS PRODUCTION" || k.Face.State != "TAP: SEE THE RUN" || k.Face.Icon != "shield-check" ||
		k.Face.Mark != face.MarkOut || k.Face.Lane != face.Decide {
		t.Fatalf("face %+v", k.Face)
	}
	if k.Tap == nil || k.Tap.Kind != "url" || k.Tap.URL != runURL {
		t.Fatalf("tap %+v: want the run's page", k.Tap)
	}
	h := k.Hold
	if h == nil || h.Kind != "approveRun" || h.Session != "" || k.HoldMs != int(GateHold.Milliseconds()) || k.Face.HoldWord != "APPROVE" {
		t.Fatalf("hold %+v %d %q: want the deck's own approval", h, k.HoldMs, k.Face.HoldWord)
	}
	if g := h.Gate; g == nil || g.Kind != gates.Deploy || g.Repo != "acme/widgets" || g.RunID != 77 || g.EnvID != 5 ||
		g.Env != "production" || g.MatchHead != "abc1234" {
		t.Fatalf("gate %+v", h.Gate)
	}
	if k.Ident != "approve:acme/widgets/runs/77:5:abc1234" {
		t.Fatalf("ident %q: a new head or environment under the finger must cancel the hold", k.Ident)
	}
	c.Tty = "ttys001" // a tab, but running in chats is off: still the deck's own
	if k := commandsView(gatesOn(t, snapOf(c), "deploy"))[2]; k.Hold == nil || k.Hold.Session != "" {
		t.Fatalf("running in chats off: hold %+v", k.Hold)
	}
}

// With running in chats on, the hold goes into the chat that linked the run, so the chat sees it done; a
// busy chat makes the key wait, as a merge does.
func TestAnApprovalGoesIntoTheChatThatAsked(t *testing.T) {
	c := withRun(ready(chat("aa01", "release", "decide", "APPROVE", 2*time.Minute)), waitingFor("production"))
	k := commandsView(gatesOn(t, snapOf(c), "deploy", "run"))[2]
	if h := k.Hold; h == nil || h.Session != "aa01" || h.Tty != "ttys001" || h.Text != runURL || h.Gate == nil {
		t.Fatalf("hold %+v: want it typed into the chat that linked the run", k.Hold)
	}
	if k.Ident != "approve:acme/widgets/runs/77:5:abc1234:chat:aa01" {
		t.Fatalf("ident %q", k.Ident)
	}
	c.Status = "busy"
	k = commandsView(gatesOn(t, snapOf(c), "deploy", "run"))[2]
	if k.Hold != nil || k.NoHold == nil || k.NoHold.Word != "CAN'T APPROVE" || k.NoHold.Why != "CHAT IS BUSY" {
		t.Fatalf("busy chat: hold %+v no %+v", k.Hold, k.NoHold)
	}
	if k.Tap == nil || k.Tap.URL != runURL {
		t.Fatalf("busy chat: the tap still opens the run: %+v", k.Tap)
	}
	// Asking you something or running a command typed into it, the chat makes the approval wait too, saying which;
	// with only background shells running after its turn, the approval goes in.
	for _, w := range []struct {
		mut func()
		why string
	}{
		{func() { c.Status, c.BangRun, c.AtPrompt = "waiting", false, false }, "CHAT IS ASKING"},
		{func() { c.Status, c.BangRun, c.AtPrompt = "shell", true, false }, "COMMAND RUNNING"},
		{func() { c.Status, c.BangRun, c.AtPrompt = "shell", false, true }, ""},
	} {
		w.mut()
		k = commandsView(gatesOn(t, snapOf(c), "deploy", "run"))[2]
		switch {
		case w.why == "" && (k.Hold == nil || k.Hold.Session != "aa01"):
			t.Errorf("background shells: hold %+v, want it typed into the chat", k.Hold)
		case w.why != "" && (k.Hold != nil || k.NoHold == nil || k.NoHold.Word != "CAN'T APPROVE" || k.NoHold.Why != w.why):
			t.Errorf("%s: hold %+v no %+v", w.why, k.Hold, k.NoHold)
		}
	}
}

// The hold re-reads the run, but a key drawn from an old read may show an approval already gone: past runStale, the
// hold says so and does nothing.
func TestAnOldReadDoesNotApprove(t *testing.T) {
	r := waitingFor("production")
	r.ReadAt = t0.Add(-4 * time.Minute)
	k := commandsView(gatesOn(t, snapOf(withRun(chat("aa01", "release", "decide", "APPROVE", time.Minute), r)), "deploy"))[2]
	if k.Hold != nil || k.NoHold == nil || k.NoHold.Word != "CAN'T APPROVE" || k.NoHold.Why != "GITHUB 4M OLD" {
		t.Fatalf("hold %+v no %+v", k.Hold, k.NoHold)
	}
}

// With "deploy" off there is nothing to approve from the deck: the key still opens the run, and a long press does too.
func TestWithDeployOffTheKeyOnlyOpensTheRun(t *testing.T) {
	c := withRun(ready(chat("aa01", "release", "decide", "APPROVE", time.Minute)), waitingFor("production"))
	k := commandsView(gatesOn(t, snapOf(c), "merge", "run"))[2]
	if k.Hold != nil || k.NoHold != nil || k.Tap == nil || k.Tap.URL != runURL {
		t.Fatalf("hold %+v no %+v tap %+v", k.Hold, k.NoHold, k.Tap)
	}
	if ck := Layout(gatesOn(t, snapOf(c), "merge", "run"))[0]; ck.Hold == nil || ck.Hold.Kind != "later" {
		t.Fatalf("the chat's key: hold %+v, want the hold that sets it aside", ck.Hold)
	}
}

// A run that waits on someone else, or on nobody, asks nothing of you: no key, and COMMANDS says so.
func TestARunNotWaitingForYouHasNoKey(t *testing.T) {
	theirs := waitingFor("production")
	theirs.Waiting[0].CanApprove = false
	done := waitingFor()
	done.Status = "completed"
	for name, r := range map[string]*github.WorkflowRun{"someone else's": theirs, "finished": done, "not read yet": nil} {
		x := gatesOn(t, snapOf(withRun(chat("aa01", "release", "turn", "YOUR TURN", time.Minute), r)), "deploy")
		if k := Layout(x)[6]; k.Face.Name != "0" {
			t.Errorf("%s run: COMMANDS says %q", name, k.Face.Name)
		}
		if k := commandsView(x)[2]; k.Face.Name != "NO COMMANDS" {
			t.Errorf("%s run: first key %q", name, k.Face.Name)
		}
	}
}

// One key for each environment you may approve, and the home count agrees with the page.
func TestEachEnvironmentHasItsKey(t *testing.T) {
	x := gatesOn(t, snapOf(withRun(chat("aa01", "release", "decide", "APPROVE", time.Minute), waitingFor("staging", "production"))), "deploy")
	if k := Layout(x)[6]; k.Face.Name != "2" {
		t.Fatalf("COMMANDS says %q, want 2", k.Face.Name)
	}
	ks := commandsView(x)
	if ks[2].Face.Name != "APPROVE WIDGETS STAGING" || ks[3].Face.Name != "APPROVE WIDGETS PRODUCTION" ||
		ks[2].Hold == nil || ks[3].Hold == nil || ks[2].Hold.Gate.EnvID != 5 || ks[3].Hold.Gate.EnvID != 6 {
		t.Fatalf("keys %q %q", ks[2].Face.Name, ks[3].Face.Name)
	}
}

// A name too long for the key drops the repo, then the environment.
func TestApprovalNamesFit(t *testing.T) {
	r := github.WorkflowRun{Repo: "acme/widgets"}
	for env, want := range map[string]string{
		"production":                        "APPROVE WIDGETS PRODUCTION",
		"production-eu-west-and-the-rest-1": "APPROVE WIDGETS",
		"":                                  "APPROVE WIDGETS",
	} {
		if got := approveName(r, github.Waiting{Env: env}); got != want {
			t.Errorf("%q: %q, want %q", env, got, want)
		}
	}
	long := github.WorkflowRun{Repo: "acme/the-widget-factory-control-plane-service"}
	if got := approveName(long, github.Waiting{Env: "production"}); got != "APPROVE PRODUCTION" {
		t.Errorf("long repo: %q", got)
	}
}

// The chat's own key names the approval, and when it is the one thing the chat waits on its hold approves it, as
// its key on COMMANDS does; a busy chat's key says why it cannot.
func TestTheChatKeyApprovesItsOneRun(t *testing.T) {
	c := withRun(ready(chat("aa01", "release", "decide", "APPROVE", 2*time.Minute)), waitingFor("production"))
	k := Layout(gatesOn(t, snapOf(c), "deploy", "run"))[0]
	if k.Ident == "chat:aa01" || k.Hold == nil || k.Hold.Kind != "approveRun" || k.Hold.Session != "aa01" || k.Face.HoldWord != "APPROVE" {
		t.Fatalf("chat key: ident %q hold %+v word %q", k.Ident, k.Hold, k.Face.HoldWord)
	}
	if k.Face.State != "APPROVE? 2M" { // APPROVE PRODUCTION? does not fit a chat key
		t.Fatalf("state %q", k.Face.State)
	}
	short := withRun(ready(chat("aa02", "release", "decide", "APPROVE", 2*time.Minute)), waitingFor("prod"))
	if st := Layout(gatesOn(t, snapOf(short), "deploy"))[0].Face.State; st != "APPROVE PROD? 2M" {
		t.Fatalf("a short environment is named: %q", st)
	}
	if k.Tap == nil || k.Tap.Kind != "raise" {
		t.Fatalf("tap %+v: a tap still brings the chat forward", k.Tap)
	}
	c.Status = "busy"
	k = Layout(gatesOn(t, snapOf(c), "deploy", "run"))[0]
	if k.Hold != nil || k.NoHold == nil || k.NoHold.Why != "CHAT IS BUSY" {
		t.Fatalf("busy chat key: hold %+v no %+v", k.Hold, k.NoHold)
	}
	// A permission prompt while the run's approval is open: the key asks about the permission, and its hold must not
	// approve the run.
	asks := withRun(ready(chat("aa01", "release", "decide", "APPROVE?", time.Minute)), waitingFor("production"))
	if k = Layout(gatesOn(t, snapOf(asks), "deploy", "run"))[0]; k.Hold != nil && k.Hold.Kind == "approveRun" {
		t.Fatalf("a permission prompt's hold approved the run: %+v", k.Hold)
	}
	// Two things to do: a tap opens its commands, each with its hold.
	two := withGate(withRun(ready(chat("aa01", "release", "decide", "APPROVE +1", time.Minute)), waitingFor("production")), "npm login", nil)
	k = Layout(gatesOn(t, snapOf(two), "deploy", "run"))[0]
	if k.Hold != nil && k.Hold.Kind == "approveRun" {
		t.Fatalf("a chat with two offers approved from its key: %+v", k.Hold)
	}
}

// A run you started, where the environment prevents self-review, takes no approval through GitHub's API; as an admin
// you start it on the run's page. It still lights its chat and is a key on COMMANDS, whose tap opens that page and
// whose hold says only GitHub takes it: a hold that fired the tap would look like an approval.
func TestARunYouMayOnlyStartOnGitHubIsAKeyThatOpensIt(t *testing.T) {
	r := waitingFor("pypi")
	r.Waiting[0].CanApprove, r.Waiting[0].Bypass = false, true
	c := withRun(ready(chat("aa01", "release", "decide", "APPROVE", 2*time.Minute)), r)
	x := gatesOn(t, snapOf(c), "deploy", "run")
	if k := Layout(x)[6]; k.Face.Name != "1" {
		t.Fatalf("COMMANDS key: %+v", k.Face)
	}
	k := commandsView(x)[2]
	if k.Face.Name != "APPROVE WIDGETS PYPI" || k.Face.State != "APPROVE ON GITHUB" || k.Face.Mark != face.MarkOut ||
		k.Face.Lane != face.Decide {
		t.Fatalf("face %+v", k.Face)
	}
	if k.Tap == nil || k.Tap.Kind != "url" || k.Tap.URL != runURL {
		t.Fatalf("tap %+v: want the run's page", k.Tap)
	}
	if k.Hold != nil || k.NoHold == nil || *k.NoHold != (Refusal{Word: "ON GITHUB ONLY", Why: "TAP TO OPEN IT"}) {
		t.Fatalf("hold %+v no %+v: the deck cannot approve it", k.Hold, k.NoHold)
	}
	// The chat's own key: its tap goes to the chat, so its hold points to COMMANDS.
	ck := Layout(x)[0]
	if ck.Face.State != "APPROVE PYPI? 2M" {
		t.Fatalf("chat state %q", ck.Face.State)
	}
	if (ck.Hold != nil && ck.Hold.Kind == "approveRun") || ck.NoHold == nil ||
		*ck.NoHold != (Refusal{Word: "ON GITHUB ONLY", Why: "OPEN IT ON COMMANDS"}) {
		t.Fatalf("chat key: hold %+v no %+v", ck.Hold, ck.NoHold)
	}
	// With "deploy" off there is nothing to try: a long press opens the run, as a tap does.
	if k := commandsView(gatesOn(t, snapOf(c), "run"))[2]; k.Hold != nil || k.NoHold != nil {
		t.Fatalf("deploy off: hold %+v no %+v", k.Hold, k.NoHold)
	}
}
