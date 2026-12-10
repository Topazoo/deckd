package actions

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/topazoo/deckd/internal/engine/gates"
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
