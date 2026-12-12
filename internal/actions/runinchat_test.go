package actions

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/engine/gates"
	"github.com/topazoo/deckd/internal/engine/github"
	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/engine/model"
	"github.com/topazoo/deckd/internal/layout"
)

const offered = "gh workflow run deploy.yml -R acme/widgets"

// waitingChat is a chat idle at its prompt whose last reply left you one command to run.
func waitingChat() live.SessionSnap {
	return live.SessionSnap{ID: "s1", Pid: 4242, Tty: "ttys004", Status: "idle", Version: "2.1.339",
		Gates: []live.GateSnap{{Gate: gates.Parse(offered), Offer: model.Offer{Kind: "command", Cmd: offered, Verb: "RUN"}}}}
}

// runEnv is a test environment with one chat, where ps answers psOut and osascript answers osaOut.
func runEnv(t *testing.T, s live.SessionSnap, psOut, osaOut string) (*Env, *[]call) {
	t.Helper()
	env, calls := testEnv(t)
	env.ClaudeDir = t.TempDir()
	env.Cfg.Gates = []string{"run"}
	env.Snap = func() live.Snapshot { return live.Snapshot{Sessions: []live.SessionSnap{s}} }
	env.Run.Output = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		*calls = append(*calls, call{name: name, args: args})
		if name == ps {
			return []byte(psOut), nil
		}
		return []byte(osaOut), nil
	}
	return env, calls
}

func runAct(cmd string) layout.Action {
	return layout.Action{Kind: "runInChat", Text: cmd, Session: "s1", Tty: "ttys004", Label: "run in docs: run"}
}

// A hold types the command into its chat's tab, in one write: ctrl+s (a draft is put aside, and back after), backspace
// (out of a shell mode left on), and "! " with the command as one bracketed paste, so a long one arrives whole; do
// script adds the Return. The tab is found by its tty, and both go to osascript as arguments, never inside the script.
// First it checks the chat's process is the one at the tab's prompt. A tap does nothing.
func TestRunInChatTypesTheCommandIntoItsChat(t *testing.T) {
	ctx := context.Background()
	env, calls := runEnv(t, waitingChat(), "S+   ttys004\n", "ok\n")
	if out := env.Perform(ctx, runAct(offered), false); out.OK || out.Word != "HOLD IT" || len(*calls) != 0 {
		t.Fatalf("tap: %+v, calls %+v", out, *calls)
	}
	out := env.Perform(ctx, runAct(offered), true)
	if !out.OK || out.Word != "RUNNING" {
		t.Fatalf("hold: %+v, calls %+v", out, *calls)
	}
	if len(*calls) != 2 || (*calls)[0].name != ps || strings.Join((*calls)[0].args, " ") != "-o stat=,tty= -p 4242" {
		t.Fatalf("ps: %+v", *calls)
	}
	osa := (*calls)[1]
	want := "\x13\x7f\x1b[200~! " + offered + "\x1b[201~"
	if osa.name != osascript || len(osa.args) != 4 || osa.args[0] != "-e" || osa.args[1] != typeIntoTab || osa.args[2] != "/dev/ttys004" || osa.args[3] != want {
		t.Fatalf("osascript: %q", osa.args)
	}
	if strings.Contains(typeIntoTab, offered) || !strings.Contains(typeIntoTab, "do script (item 2 of argv) in t") {
		t.Fatal("the script must take the tab and the text as arguments")
	}
	if rs := receipts(t, env); len(rs) != 2 || rs[0].Kind != "runInChat" || rs[0].Phase != "start" || rs[1].OK == nil || !*rs[1].OK {
		t.Fatalf("receipts: %+v", rs)
	}
}

// Before it types, the hold reads the chat again and types nothing when the chat no longer asks for this very command,
// cannot take the keys, has keys of its own, or is not the program at its tab's prompt.
func TestRunInChatRefuses(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name   string
		mut    func(*live.SessionSnap)
		act    layout.Action
		psOut  string
		osaOut string
		keys   bool
		want   string
		typed  bool // osascript ran
	}{
		{name: "off in the settings", want: "RUNNING IS OFF"},
		{name: "closed chat", act: layout.Action{Kind: "runInChat", Text: offered, Session: "gone"}, want: "CHAT CLOSED"},
		{name: "another command", act: runAct("rm -rf ~"), want: "NOT ASKED NOW"},
		{name: "busy", mut: func(s *live.SessionSnap) { s.Status = "busy" }, want: "CHAT IS BUSY"},
		{name: "old claude", mut: func(s *live.SessionSnap) { s.Version = "2.1.200" }, want: "UPDATE CLAUDE"},
		{name: "no tab", mut: func(s *live.SessionSnap) { s.Tty = "" }, want: "NO TAB"},
		{name: "odd tab", mut: func(s *live.SessionSnap) { s.Tty = "console" }, want: "NO TAB"},
		{name: "control characters", mut: func(s *live.SessionSnap) { s.Gates[0].Gate.Cmd = "echo a\x1b[201~b" },
			act: runAct("echo a\x1b[201~b"), want: "ODD CHARACTERS"},
		{name: "custom keys", keys: true, want: "CUSTOM KEYS"},
		{name: "stopped", psOut: "T+   ttys004", want: "NOT AT PROMPT"},
		{name: "in the background", psOut: "S    ttys004", want: "NOT AT PROMPT"},
		{name: "another tty", psOut: "S+   ttys005", want: "NOT AT PROMPT"},
		{name: "gone", psOut: "", want: "NOT AT PROMPT"},
		{name: "tab not found", osaOut: "none", want: "NO TAB", typed: true},
		{name: "terminal not running", osaOut: "notrunning", want: "NO TERMINAL", typed: true},
	}
	for _, c := range cases {
		s := waitingChat()
		if c.mut != nil {
			c.mut(&s)
		}
		psOut, osaOut := c.psOut, c.osaOut
		if psOut == "" && c.name != "gone" {
			psOut = "S+   ttys004"
		}
		if osaOut == "" {
			osaOut = "ok"
		}
		env, calls := runEnv(t, s, psOut, osaOut)
		if c.want == "RUNNING IS OFF" {
			env.Cfg.Gates = nil
		}
		if c.keys {
			os.WriteFile(filepath.Join(env.ClaudeDir, "keybindings.json"), []byte("{}"), 0o600)
		}
		act := c.act
		if act.Kind == "" {
			act = runAct(offered)
		}
		out := env.Perform(ctx, act, true)
		typed := false
		for _, k := range *calls {
			typed = typed || k.name == osascript
		}
		if out.OK || out.Word != c.want || typed != c.typed {
			t.Errorf("%s: %+v, typed %v, calls %+v", c.name, out, typed, *calls)
		}
	}
}

// A dry run says what it would type and types nothing.
func TestRunInChatDryRun(t *testing.T) {
	env, calls := runEnv(t, waitingChat(), "S+   ttys004", "ok")
	env.DryRun = true
	if out := env.Perform(context.Background(), runAct(offered), true); !out.OK || out.Word != "DRY RUN" || len(*calls) != 0 {
		t.Fatalf("%+v, calls %+v", out, *calls)
	}
}

const mergeOffered = "gh pr merge 11 -R acme/widgets --squash"

// mergeChat is a chat idle at its prompt whose last reply asks you to merge acme/widgets#11.
func mergeChat() live.SessionSnap {
	g := gates.Parse(mergeOffered)
	return live.SessionSnap{ID: "s1", Pid: 4242, Tty: "ttys004", Status: "idle", Version: "2.1.339",
		Gates: []live.GateSnap{{Gate: g, Offer: model.Offer{Kind: g.Kind, Cmd: mergeOffered, Verb: "MERGE"}}}}
}

// widgetsPR is acme/widgets#11 in state, with every check passed.
func widgetsPR(state string) github.PR {
	return github.PR{Key: "acme/widgets#11", Repo: "acme/widgets", Number: 11, State: state, Author: "tester", Mergeable: "MERGEABLE",
		Checks: "pass", Review: "APPROVED", Bot: "approved", MergeState: "CLEAN", HeadOid: strings.Repeat("c", 40), ReadAt: time.Now()}
}

// gateEnv is runEnv with merges, applies and running in chats on, as the invented GitHub user "tester". GitHub answers
// each read with the next of answers (the last one repeats), the read back after a typed merge is quick, and the deck
// running gh itself fails the test.
func gateEnv(t *testing.T, s live.SessionSnap, answers ...github.PR) (*Env, *[]call, *int) {
	t.Helper()
	prev := gates.Login()
	gates.SetMe("tester")
	t.Cleanup(func() { gates.SetMe(prev) })
	wait, n := MergeReadWait, MergeReads
	MergeReadWait, MergeReads = time.Millisecond, 3
	t.Cleanup(func() { MergeReadWait, MergeReads = wait, n })
	env, calls := runEnv(t, s, "S+   ttys004\n", "ok\n")
	env.Cfg.Gates = []string{"merge", "apply", "run"}
	reads := 0
	env.Fetch = func(ctx context.Context, keys []string) (map[string]github.PR, error) {
		p := answers[len(answers)-1]
		if reads < len(answers) {
			p = answers[reads]
		}
		reads++
		return map[string]github.PR{p.Key: p}, nil
	}
	env.Exec = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		t.Errorf("the deck ran %s %q itself", name, args)
		return nil, nil
	}
	return env, calls, &reads
}

func mergeAct(head string) layout.Action {
	g := gates.Parse(mergeOffered)
	return layout.Action{Kind: "gateInChat", Gate: &g, Heads: map[string]string{"acme/widgets#11": head}, Session: "s1", Tty: "ttys004",
		Text: mergeOffered, Label: "merge acme/widgets#11 in its chat"}
}

// A merge a chat asked for is typed into that chat once the deck's checks pass: the command the deck
// checked, pinned to the head it read, so the chat runs it in its own shell and sees it done. GitHub is then read
// until it says merged. A tap does nothing, and the deck never runs gh itself.
func TestAMergeIsTypedIntoTheChatThatAskedForIt(t *testing.T) {
	ctx := context.Background()
	open, merged := widgetsPR("OPEN"), widgetsPR("MERGED")
	env, calls, reads := gateEnv(t, mergeChat(), open, open, merged)
	if out := env.Perform(ctx, mergeAct(open.HeadOid), false); out.OK || len(*calls) != 0 || *reads != 0 {
		t.Fatalf("tap: %+v, calls %+v, reads %d", out, *calls, *reads)
	}
	out := env.Perform(ctx, mergeAct(open.HeadOid), true)
	if !out.OK || out.Word != "MERGED" || strings.Join(out.Lines, " ") != "MERGED IN THE CHAT" {
		t.Fatalf("hold: %+v, calls %+v", out, *calls)
	}
	line := "gh pr merge 11 --repo acme/widgets --squash --match-head-commit " + open.HeadOid
	if len(*calls) != 2 || (*calls)[0].name != ps || (*calls)[1].name != osascript || (*calls)[1].args[3] != chatKeys(line) {
		t.Fatalf("typed: %+v", *calls)
	}
	rs := receipts(t, env)
	if len(rs) != 2 || rs[0].Kind != "gateInChat" || rs[1].OK == nil || !*rs[1].OK || rs[1].Word != "MERGED" ||
		!strings.Contains(strings.Join(rs[1].Cmd, " "), "! "+line) {
		t.Fatalf("receipts: %+v", rs)
	}
}

const chainOffered = "gh pr merge 11 -R acme/widgets --squash && gh pr merge 12 -R acme/widgets --squash"

// chainEnv is gateEnv for a chat offering chainOffered. GitHub answers with prs until the chain is typed into the
// chat, then with after: what merging did.
func chainEnv(t *testing.T, s live.SessionSnap, prs, after map[string]github.PR) (*Env, *[]call) {
	t.Helper()
	env, calls, _ := gateEnv(t, s, widgetsPR("OPEN"))
	env.Fetch = func(ctx context.Context, keys []string) (map[string]github.PR, error) {
		from := prs
		for _, c := range *calls {
			if c.name == osascript {
				from = after
			}
		}
		out := map[string]github.PR{}
		for _, k := range keys {
			if p, ok := from[k]; ok {
				out[k] = p
			}
		}
		return out, nil
	}
	return env, calls
}

func chainChat() live.SessionSnap {
	g := gates.Parse(chainOffered)
	return live.SessionSnap{ID: "s1", Pid: 4242, Tty: "ttys004", Status: "idle", Version: "2.1.339",
		Gates: []live.GateSnap{{Gate: g, Offer: model.Offer{Kind: g.Kind, Cmd: chainOffered, Verb: "MERGE"}}}}
}

// gadgetsPR is acme/widgets#12, the chain's second PR, in state.
func gadgetsPR(state string) github.PR {
	p := widgetsPR(state)
	p.Key, p.Number = "acme/widgets#12", 12
	return p
}

// A chain of merges a chat asked for is typed into that chat only after every step passes the deck's checks, as the
// lines the deck checked, each pinned to its head; a step that fails names its PR and nothing is typed. Each merge is
// read back.
func TestAChainIsCheckedThenTypedIntoItsChat(t *testing.T) {
	ctx := context.Background()
	o11, o12, m11, m12 := widgetsPR("OPEN"), gadgetsPR("OPEN"), widgetsPR("MERGED"), gadgetsPR("MERGED")
	g := gates.Parse(chainOffered)
	act := layout.Action{Kind: "gateInChat", Gate: &g, Heads: map[string]string{o11.Key: o11.HeadOid, o12.Key: o12.HeadOid},
		Session: "s1", Tty: "ttys004", Text: chainOffered, Label: "merge acme/widgets#11 and acme/widgets#12 in its chat"}
	open := map[string]github.PR{o11.Key: o11, o12.Key: o12}

	env, calls := chainEnv(t, chainChat(), open, map[string]github.PR{o11.Key: m11, o12.Key: m12})
	out := env.Perform(ctx, act, true)
	if !out.OK || out.Word != "MERGED" || strings.Join(out.Lines, " ") != "ALL 2 MERGED IN THE CHAT" {
		t.Fatalf("hold: %+v, calls %+v", out, *calls)
	}
	pin := " --match-head-commit " + o11.HeadOid
	line := "gh pr merge 11 --repo acme/widgets --squash" + pin + " && gh pr merge 12 --repo acme/widgets --squash" + pin
	if len(*calls) != 2 || (*calls)[1].name != osascript || (*calls)[1].args[3] != chatKeys(line) {
		t.Fatalf("typed: %+v", *calls)
	}

	review := o12
	review.Review, review.MergeState = "REVIEW_REQUIRED", "BLOCKED"
	pushed := o12
	pushed.HeadOid = strings.Repeat("d", 40)
	for name, c := range map[string]struct {
		prs  map[string]github.PR
		want string
	}{
		"the second needs a review":  {map[string]github.PR{o11.Key: o11, o12.Key: review}, "#12 NEEDS A REVIEW"},
		"a push to the second":       {map[string]github.PR{o11.Key: o11, o12.Key: pushed}, "#12 NEW COMMITS"},
		"the first merged before it": {map[string]github.PR{o11.Key: m11, o12.Key: o12}, "#11 ALREADY MERGED"},
	} {
		env, calls := chainEnv(t, chainChat(), c.prs, c.prs)
		if out := env.Perform(ctx, act, true); out.OK || out.Word != c.want {
			t.Errorf("%s: %+v, want %s", name, out, c.want)
		}
		for _, cl := range *calls {
			if cl.name == osascript {
				t.Errorf("%s: typed %q", name, cl.args)
			}
		}
	}

	// typed, and GitHub merged the first only (the second failed in the chat): the chat has what gh printed
	env, _ = chainEnv(t, chainChat(), open, map[string]github.PR{o11.Key: m11, o12.Key: o12})
	if out := env.Perform(ctx, act, true); out.OK || out.Word != "SEE THE CHAT" {
		t.Errorf("half merged: %+v", out)
	}
}

// Before it types, the deck checks the PR as its own merge would and reads the chat again; any refusal types nothing.
func TestAMergeInItsChatChecksFirst(t *testing.T) {
	ctx := context.Background()
	open := widgetsPR("OPEN")
	review := open
	review.Review, review.MergeState = "REVIEW_REQUIRED", "BLOCKED"
	pushed := open
	pushed.HeadOid = strings.Repeat("d", 40)
	busy := mergeChat()
	busy.Status = "busy"
	done := mergeChat()
	done.Gates = nil
	all := []string{"merge", "apply", "run"}
	cases := []struct {
		name  string
		s     live.SessionSnap
		pr    github.PR
		gates []string
		want  string
	}{
		{"needs a review", mergeChat(), review, all, "NEEDS A REVIEW"},
		{"a push since the key was drawn", mergeChat(), pushed, all, "NEW COMMITS"},
		{"merged before the hold", mergeChat(), widgetsPR("MERGED"), all, "ALREADY MERGED"},
		{"the chat is busy", busy, open, all, "CHAT IS BUSY"},
		{"the chat no longer asks", done, open, all, "NOT ASKED NOW"},
		{"running in chats is off", mergeChat(), open, []string{"merge"}, "RUNNING IS OFF"},
		{"merging is off", mergeChat(), open, []string{"run"}, "GATES OFF"},
	}
	for _, c := range cases {
		env, calls, _ := gateEnv(t, c.s, c.pr)
		env.Cfg.Gates = c.gates
		out := env.Perform(ctx, mergeAct(open.HeadOid), true)
		if out.OK || out.Word != c.want {
			t.Errorf("%s: %+v, want %s", c.name, out, c.want)
		}
		for _, cl := range *calls {
			if cl.name == osascript {
				t.Errorf("%s: typed %q", c.name, cl.args)
			}
		}
	}
}

// Typed, but GitHub never says merged (gh failed in the chat, say): the key says to look at the chat, not MERGED.
func TestAMergeTypedButNotMergedSaysSeeTheChat(t *testing.T) {
	open := widgetsPR("OPEN")
	env, calls, reads := gateEnv(t, mergeChat(), open)
	out := env.Perform(context.Background(), mergeAct(open.HeadOid), true)
	if out.OK || out.Word != "SEE THE CHAT" || len(*calls) != 2 || *reads != 1+MergeReads {
		t.Fatalf("%+v, calls %+v, reads %d", out, *calls, *reads)
	}
}

// An apply a chat asked for is typed into that chat the same way: its Atlantis comment, as the deck checked it. Its
// result is read back from Atlantis's answer later, as the deck's own apply's is.
func TestAnApplyIsTypedIntoTheChatThatAskedForIt(t *testing.T) {
	cmd := `gh pr comment 7 -R acme/infra --body "atlantis apply -d prod"`
	g := gates.Parse(cmd)
	s := live.SessionSnap{ID: "s1", Pid: 4242, Tty: "ttys004", Status: "idle", Version: "2.1.339",
		Gates: []live.GateSnap{{Gate: g, Offer: model.Offer{Kind: g.Kind, Cmd: cmd, Verb: "APPLY"}}}}
	p := github.PR{Key: "acme/infra#7", Repo: "acme/infra", Number: 7, State: "OPEN", Author: "tester", Mergeable: "MERGEABLE",
		Checks: "pass", Review: "APPROVED", Bot: "approved", MergeState: "CLEAN", HeadOid: strings.Repeat("e", 40), ReadAt: time.Now(),
		Atlantis: &github.Atlantis{Projects: []github.AtlantisProject{{Dir: "prod", Workspace: "default", Plan: "planned", Changes: true}}}}
	env, calls, _ := gateEnv(t, s, p)
	env.Cfg.Tools = append(env.Cfg.Tools, "atlantis") // applies need Atlantis named in the settings
	act := layout.Action{Kind: "gateInChat", Gate: &g, Heads: map[string]string{p.Key: p.HeadOid}, Session: "s1", Tty: "ttys004", Text: cmd}
	out := env.Perform(context.Background(), act, true)
	if !out.OK || out.Word != "APPLY SENT" || !out.Pending {
		t.Fatalf("%+v, calls %+v", out, *calls)
	}
	if want := chatKeys(`gh pr comment 7 --repo acme/infra --body 'atlantis apply -d prod'`); len(*calls) != 2 || (*calls)[1].args[3] != want {
		t.Fatalf("typed: %+v", *calls)
	}
}

// A merge the deck ran itself says MERGED: ALREADY MERGED is for a PR merged before the hold. The deck said ALREADY
// MERGED over a merge it had just done (2026-12-09).
func TestAMergeTheDeckRanSaysMerged(t *testing.T) {
	open, merged := widgetsPR("OPEN"), widgetsPR("MERGED")
	env, _, _ := gateEnv(t, mergeChat(), open, merged)
	ran := 0
	env.Exec = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		ran++
		return []byte("merged"), nil
	}
	g := gates.Parse(mergeOffered)
	act := layout.Action{Kind: "gate", Gate: &g, Heads: map[string]string{open.Key: open.HeadOid}, Label: "merge acme/widgets#11"}
	if out := env.Perform(context.Background(), act, true); !out.OK || out.Word != "MERGED" || ran != 1 {
		t.Fatalf("a merge the deck ran: %+v, ran %d", out, ran)
	}
	env2, _, _ := gateEnv(t, mergeChat(), merged)
	env2.Exec = env.Exec
	if out := env2.Perform(context.Background(), act, true); out.OK || out.Word != "ALREADY MERGED" || ran != 1 {
		t.Fatalf("merged before the hold: %+v, ran %d", out, ran)
	}
}

// The script that types into a chat asks whether Terminal runs before it tells Terminal anything: telling an app that
// is not running starts it.
func TestTypingAsksWhetherTerminalRunsFirst(t *testing.T) {
	check, tell := strings.Index(typeIntoTab, `if application "Terminal" is not running`), strings.Index(typeIntoTab, `tell application "Terminal"`)
	if check < 0 || tell < 0 || check > tell {
		t.Fatalf("typeIntoTab tells Terminal before asking whether it runs:\n%s", typeIntoTab)
	}
}
