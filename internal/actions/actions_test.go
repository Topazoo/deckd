package actions

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/engine/gates"
	"github.com/topazoo/deckd/internal/layout"
)

type call struct {
	name string
	args []string
	in   string
}

func testEnv(t *testing.T) (*Env, *[]call) {
	t.Helper()
	dir := t.TempDir()
	var calls []call
	cfg := &config.Config{Browser: "Dia", BrowserSkip: []string{"slack.com/"}, Apps: []string{"1Password"}, SSOSession: "local",
		Launchers: []config.Launcher{{Name: "Case", Match: `https://cases\.example\.com/c/\d+`, Dir: dir, Prompt: "/investigate {link}"}}}
	b, _ := json.Marshal(cfg)
	path := filepath.Join(dir, "config.json")
	os.WriteFile(path, b, 0o600)
	cfg, _ = config.Load(path) // compiles the launcher patterns
	env := &Env{Cfg: cfg, Receipts: NewReceipts(filepath.Join(dir, "receipts.jsonl")), Run: Runner{
		Output: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			calls = append(calls, call{name: name, args: args})
			return []byte("ok"), nil
		},
		Stdin: func(ctx context.Context, input, name string, args ...string) error {
			calls = append(calls, call{name: name, args: args, in: input})
			return nil
		},
		Start: func(name string, args ...string) (int, error) {
			calls = append(calls, call{name: name, args: args})
			return 4242, nil
		},
		Signal: func(pid int, sig syscall.Signal) error {
			calls = append(calls, call{name: "signal", args: []string{strconv.Itoa(pid), strconv.Itoa(int(sig))}})
			return nil
		},
	}}
	return env, &calls
}

func receipts(t *testing.T, env *Env) []Receipt {
	f, err := os.Open(env.Receipts.Path())
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []Receipt
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var r Receipt
		json.Unmarshal(sc.Bytes(), &r)
		out = append(out, r)
	}
	return out
}

// Only a hold changes something: a merge or apply, keeping the Mac awake, a script's hold, and any kind the deck does
// not know. Signing in to AWS (the browser approval is yours), starting a chat and handing a command to its chat open
// windows and are taps (TestTapsOnlyOpenWindows).
func TestATapNeverChangesAnything(t *testing.T) {
	env, calls := testEnv(t)
	for _, kind := range []string{"gate", "awake", "awakeStop", "run", "not-a-kind"} {
		out := env.Perform(context.Background(), layout.Action{Kind: kind, Hours: 4, URL: "https://cases.example.com/c/1"}, false)
		if out.OK {
			t.Errorf("%s ran from a tap: %+v", kind, out)
		}
	}
	if len(*calls) != 0 || len(receipts(t, env)) != 0 {
		t.Fatalf("a tap ran something: %+v", *calls)
	}
}

func TestReceiptComesFirstAndNoReceiptMeansNoRun(t *testing.T) {
	env, calls := testEnv(t)
	out := env.Perform(context.Background(), layout.Action{Kind: "awake", Hours: 6, Label: "keep awake"}, true)
	if !out.OK || out.Word != "AWAKE 6H" {
		t.Fatalf("%+v", out)
	}
	rs := receipts(t, env)
	if len(rs) != 2 || rs[0].Phase != "start" || rs[1].Phase != "end" || rs[0].Effect != "do" || !rs[0].Hold {
		t.Fatalf("receipts %+v", rs)
	}
	if got := strings.Join(rs[1].Cmd, " "); got != "/usr/bin/caffeinate -i -t 21600" {
		t.Fatalf("cmd %q", got)
	}
	// A log that cannot be written stops the action.
	env.Receipts = NewReceipts(filepath.Join(t.TempDir(), "gone", "x", "receipts.jsonl"))
	os.RemoveAll(filepath.Dir(env.Receipts.Path()))
	os.WriteFile(filepath.Dir(env.Receipts.Path()), []byte("a file where the folder should be"), 0o600)
	n := len(*calls)
	if out := env.Perform(context.Background(), layout.Action{Kind: "awake", Hours: 6}, true); out.OK || out.Word != "NO RECEIPT" {
		t.Fatalf("ran without a receipt: %+v", out)
	}
	if len(*calls) != n {
		t.Fatal("something ran without a receipt")
	}
}

func TestStartQuotesTheLinkAndRefusesShellCharacters(t *testing.T) {
	env, calls := testEnv(t)
	out := env.Perform(context.Background(), layout.Action{Kind: "start", URL: "https://cases.example.com/c/42"}, true)
	if !out.OK {
		t.Fatalf("%+v", out)
	}
	script := (*calls)[0].args[1]
	if !strings.Contains(script, `claude '/investigate https://cases.example.com/c/42'`) || !strings.Contains(script, "do script") {
		t.Fatalf("script %q", script)
	}
	for _, bad := range []string{
		"https://cases.example.com/c/42;rm -rf ~",
		"https://cases.example.com/c/42$(id)",
		"https://cases.example.com/c/42'",
		"https://cases.example.com/c/42\"",
		"https://cases.example.com/c/42 x",
		"https://cases.example.com/c/42`id`",
		"https://other.example.com/c/42",
	} {
		if out := env.Perform(context.Background(), layout.Action{Kind: "start", URL: bad}, true); out.OK {
			t.Errorf("started from %q", bad)
		}
	}
	if len(*calls) != 1 {
		t.Fatalf("%d calls", len(*calls))
	}
}

func TestLinksGoToTheConfiguredBrowserExceptSkipped(t *testing.T) {
	env, calls := testEnv(t)
	env.Perform(context.Background(), layout.Action{Kind: "url", URL: "https://github.com/o/r/pull/1"}, false)
	env.Perform(context.Background(), layout.Action{Kind: "url", URL: "https://team.slack.com/archives/C1/p1"}, false)
	if out := env.Perform(context.Background(), layout.Action{Kind: "url", URL: "javascript:alert(1)"}, false); out.OK {
		t.Fatal("opened a non-web link")
	}
	if got := strings.Join((*calls)[0].args, " "); got != "-a Dia https://github.com/o/r/pull/1" {
		t.Fatalf("first open %q", got)
	}
	if got := strings.Join((*calls)[1].args, " "); got != "https://team.slack.com/archives/C1/p1" {
		t.Fatalf("slack open %q", got)
	}
}

func TestRaiseChecksTheTtyAndAppsAreAllowListed(t *testing.T) {
	env, calls := testEnv(t)
	for _, tty := range []string{"", "ttys0", "../ttys001", "ttys001\" & do shell script \"id"} {
		if out := env.Perform(context.Background(), layout.Action{Kind: "raise", Tty: tty}, false); out.OK {
			t.Errorf("raised %q", tty)
		}
	}
	if out := env.Perform(context.Background(), layout.Action{Kind: "app", Text: "Terminal"}, false); out.OK {
		t.Error("brought forward an app not on the list")
	}
	if len(*calls) != 0 {
		t.Fatalf("%+v", *calls)
	}
	if out := env.Perform(context.Background(), layout.Action{Kind: "app", Text: "1Password"}, false); !out.OK {
		t.Fatalf("%+v", out)
	}
}

// A chat key's tap asks whether Terminal runs before it tells Terminal anything: telling an app that is not running
// starts it. With Terminal closed (the chat runs in another terminal) the key says NO TERMINAL and nothing starts.
func TestRaiseLeavesTerminalClosed(t *testing.T) {
	env, calls := testEnv(t)
	env.Run.Output = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		*calls = append(*calls, call{name: name, args: args})
		return []byte("NOTRUNNING\n"), nil
	}
	out := env.Perform(context.Background(), layout.Action{Kind: "raise", Tty: "ttys001"}, false)
	if out.OK || out.Word != "NO TERMINAL" {
		t.Fatalf("%+v", out)
	}
	if len(*calls) != 1 {
		t.Fatalf("%+v", *calls)
	}
	script := (*calls)[0].args[len((*calls)[0].args)-1]
	check, tell := strings.Index(script, `if application "Terminal" is not running`), strings.Index(script, `tell application "Terminal"`)
	if check < 0 || tell < 0 || check > tell {
		t.Fatalf("the script tells Terminal before asking whether it runs:\n%s", script)
	}
}

func TestDryRunRunsNothing(t *testing.T) {
	env, calls := testEnv(t)
	env.DryRun = true
	acts := []layout.Action{{Kind: "awake", Hours: 2}, {Kind: "start", URL: "https://cases.example.com/c/7"}, {Kind: "raise", Tty: "ttys001"}}
	if awsCLI() != "" {
		acts = append(acts, layout.Action{Kind: "sso"})
	}
	for _, a := range acts {
		if out := env.Perform(context.Background(), a, true); !out.OK || out.Word != "DRY RUN" {
			t.Errorf("%s: %+v", a.Kind, out)
		}
	}
	if len(*calls) != 0 {
		t.Fatalf("dry run ran %+v", *calls)
	}
}

func TestScriptHoldRunsOnlyTheConfiguredCommand(t *testing.T) {
	env, calls := testEnv(t)
	env.Cfg.Scripts = map[string]config.Script{"deploy": {Command: []string{"/bin/true"}, Hold: &config.ScriptHold{Run: []string{"/usr/local/bin/deploy", "--env", "prod"}}}}
	if out := env.Perform(context.Background(), layout.Action{Kind: "run", Text: "deploy"}, false); out.OK {
		t.Fatal("a tap ran a script hold")
	}
	if out := env.Perform(context.Background(), layout.Action{Kind: "run", Text: "deploy"}, true); !out.OK {
		t.Fatalf("%+v", out)
	}
	if out := env.Perform(context.Background(), layout.Action{Kind: "run", Text: "other"}, true); out.OK {
		t.Fatal("ran a script with no configured hold")
	}
	if len(*calls) != 1 || (*calls)[0].name != "/usr/local/bin/deploy" || strings.Join((*calls)[0].args, " ") != "--env prod" {
		t.Fatalf("%+v", *calls)
	}
	// ~/ in the program or an argument is your home, as the settings say
	t.Setenv("HOME", "/Users/you")
	env.Cfg.Scripts["home"] = config.Script{Command: []string{"/bin/true"}, Hold: &config.ScriptHold{Run: []string{"~/bin/deploy", "~/env/prod.env"}}}
	if out := env.Perform(context.Background(), layout.Action{Kind: "run", Text: "home"}, true); !out.OK {
		t.Fatalf("%+v", out)
	}
	if c := (*calls)[1]; c.name != "/Users/you/bin/deploy" || strings.Join(c.args, " ") != "/Users/you/env/prod.env" {
		t.Fatalf("%+v", c)
	}
}

// A file key may only show a file. Paths come from transcripts, so a path to anything that runs (an app, a .command
// or .terminal file, a script with no extension) is shown in Finder, and so is a link named like a document that
// points at one.
func TestFileKeysNeverRunAnything(t *testing.T) {
	dir := t.TempDir()
	mk := func(name string, mode os.FileMode) string {
		p := filepath.Join(dir, name)
		os.WriteFile(p, []byte("x"), mode)
		return p
	}
	md := mk("notes.md", 0o644)
	js := mk("data.json", 0o644)
	cmdFile := mk("evil.command", 0o755)
	term := mk("evil.terminal", 0o644)
	script := mk("run", 0o755)
	app := filepath.Join(dir, "Evil.app")
	os.MkdirAll(filepath.Join(app, "Contents", "MacOS"), 0o755)
	link := filepath.Join(dir, "report.md")
	os.Symlink(cmdFile, link)
	cases := []struct {
		path string
		want []string
	}{
		{md, []string{"/usr/bin/open", md}},
		{js, []string{"/usr/bin/open", "-t", js}},
		{cmdFile, []string{"/usr/bin/open", "-R", cmdFile}},
		{term, []string{"/usr/bin/open", "-R", term}},
		{script, []string{"/usr/bin/open", "-R", script}},
		{app, []string{"/usr/bin/open", "-R", app}},
		{link, []string{"/usr/bin/open", "-R", cmdFile}},
	}
	for _, c := range cases {
		real, _ := filepath.EvalSymlinks(c.path)
		want := append([]string(nil), c.want...)
		want[len(want)-1], _ = filepath.EvalSymlinks(want[len(want)-1])
		got, word := fileCommand(c.path)
		if strings.Join(got, " ") != strings.Join(want, " ") {
			t.Errorf("%s (%s): got %v %q, want %v", filepath.Base(c.path), real, got, word, want)
		}
	}
	for _, p := range []string{"", "notes.md", filepath.Join(dir, "missing.md")} {
		if got, _ := fileCommand(p); got != nil {
			t.Errorf("%q: got %v, want refused", p, got)
		}
	}
}

func TestGatesRefuseUntilTurnedOn(t *testing.T) {
	env, calls := testEnv(t)
	g := gates.Gate{Kind: gates.Merge, Number: 7, Repo: "Ledgerly/api", Method: "squash", Cmd: "gh pr merge 7 --repo Ledgerly/api --squash"}
	if out := env.Perform(context.Background(), layout.Action{Kind: "gate", Gate: &g}, true); out.Word != "GATES OFF" {
		t.Fatalf("gate ran with gates off: %+v", out)
	}
	if len(*calls) != 0 {
		t.Fatalf("ran %+v", *calls)
	}
	env.Cfg.Gates = []string{"apply"}
	if out := env.Perform(context.Background(), layout.Action{Kind: "gate", Gate: &g}, true); out.Word != "GATES OFF" {
		t.Fatalf("a merge ran with only applies on: %+v", out)
	}
}

// A tab's press brings it forward in its own browser: Chrome's tab goes to Chrome's script, with the ids as arguments.
// A browser the deck does not read gets nothing run.
func TestATabComesForwardInItsOwnBrowser(t *testing.T) {
	env, calls := testEnv(t)
	if out := env.Perform(context.Background(), layout.Action{Kind: "tab", ID: "Google Chrome/7/1234"}, false); !out.OK {
		t.Fatalf("focus: %+v", out)
	}
	c := (*calls)[0]
	if n := len(c.args); c.name != "/usr/bin/osascript" || n < 3 || !strings.Contains(c.args[1], `tell application "Google Chrome"`) || c.args[n-2] != "7" || c.args[n-1] != "1234" {
		t.Fatalf("ran %s %q", c.name, c.args)
	}
	for _, id := range []string{"Netscape/7/1", "7/1234"} {
		if out := env.Perform(context.Background(), layout.Action{Kind: "tab", ID: id}, false); out.OK {
			t.Errorf("focused %q", id)
		}
	}
	if len(*calls) != 1 {
		t.Fatalf("ran more: %+v", *calls)
	}
}
