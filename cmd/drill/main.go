// Command drill drives the deck's real action code against the live Mac and GitHub, then checks the outcome
// itself instead of trusting the handler's word (note 24: proof that it works all the way through). It writes
// receipts to its own file, never to the deck's receipts log.
//
//	drill raise                       go to every live Claude Code chat, check the right tab came to the front
//	drill gate -cmd "<gh command>"    run a merge or apply gate through the deck's own path (-live to really run)
//	drill mic                         mute and unmute the Mac's microphone through the deck's key action, measuring the
//	                                  input level after each press; the level is put back whatever happens
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/topazoo/deckd/internal/actions"
	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/engine/gates"
	"github.com/topazoo/deckd/internal/engine/github"
	"github.com/topazoo/deckd/internal/layout"
)

var here = filepath.Dir(must(os.Executable()))

func must[T any](v T, err error) T {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	return v
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: drill raise | drill gate -cmd '<gh pr merge ...>' [-live]")
		os.Exit(2)
	}
	switch os.Args[1] {
	case "raise":
		raiseDrill()
	case "gate":
		gateDrill(os.Args[2:])
	case "start":
		startDrill(os.Args[2:])
	case "url":
		e, cfg := env(false)
		o := e.Perform(context.Background(), layout.Action{Kind: "url", URL: os.Args[2], Label: "drill url"}, false)
		time.Sleep(1500 * time.Millisecond)
		app, _ := front()
		fmt.Printf("deck word: %q ok=%v browser=%s front=%s\n", o.Word, o.OK, cfg.Browser, app)
	case "file":
		e, _ := env(false)
		o := e.Perform(context.Background(), layout.Action{Kind: "file", Path: os.Args[2], Label: "drill file"}, false)
		time.Sleep(1500 * time.Millisecond)
		app, _ := front()
		fmt.Printf("deck word: %q ok=%v front=%s\n", o.Word, o.OK, app)
	case "raisetty":
		e, _ := env(false)
		o := e.Perform(context.Background(), layout.Action{Kind: "raise", Tty: os.Args[2], Label: "drill raise tty"}, false)
		time.Sleep(1500 * time.Millisecond)
		app, tty := front()
		fmt.Printf("deck word: %q ok=%v front=%s tab=%s want=%s\n", o.Word, o.OK, app, tty, os.Args[2])
	case "awake":
		e, _ := env(false)
		o := e.Perform(context.Background(), layout.Action{Kind: "awake", Hours: 1, Label: "drill awake"}, true)
		fmt.Printf("deck word: %q ok=%v\n", o.Word, o.OK)
	case "sso":
		e, _ := env(false)
		o := e.Perform(context.Background(), layout.Action{Kind: "sso", Label: "drill sso"}, true)
		fmt.Printf("deck word: %q ok=%v\n", o.Word, o.OK)
	case "awakestop":
		e, _ := env(false)
		o := e.Perform(context.Background(), layout.Action{Kind: "awakeStop", Label: "drill awake stop"}, true)
		fmt.Printf("deck word: %q ok=%v\n", o.Word, o.OK)
	case "newchat": // drill newchat <folder>: a new chat in that folder, in a new Terminal window
		e, _ := env(false)
		o := e.Perform(context.Background(), layout.Action{Kind: "newchat", Path: os.Args[2], Label: "drill new chat"}, false)
		time.Sleep(2500 * time.Millisecond)
		app, tty := front()
		fmt.Printf("deck word: %q ok=%v front=%s tab=%s\n", o.Word, o.OK, app, tty)
	case "resume": // drill resume <session id> <folder>: reopen a closed chat
		e, _ := env(false)
		o := e.Perform(context.Background(), layout.Action{Kind: "resume", ID: os.Args[2], Path: os.Args[3], Label: "drill resume"}, false)
		time.Sleep(2500 * time.Millisecond)
		app, tty := front()
		fmt.Printf("deck word: %q ok=%v front=%s tab=%s\n", o.Word, o.OK, app, tty)
	case "mic":
		micDrill()
	case "handoff": // drill handoff <tty> <command line starting "! ">: copy it and bring that chat forward
		e, _ := env(false)
		o := e.Perform(context.Background(), layout.Action{Kind: "handoff", Tty: os.Args[2], Text: os.Args[3], Label: "drill handoff"}, false)
		time.Sleep(1500 * time.Millisecond)
		app, tty := front()
		fmt.Printf("deck word: %q ok=%v lines=%q front=%s tab=%s want=%s\n", o.Word, o.OK, o.Lines, app, tty, os.Args[2])
	default:
		fmt.Fprintln(os.Stderr, "unknown drill", os.Args[1])
		os.Exit(2)
	}
}

// micLevel is the Mac's input level as macOS reports it, read outside the deck's own code.
func micLevel() (int, error) {
	out, err := exec.Command("/usr/bin/osascript", "-e", "input volume of (get volume settings)").Output()
	if err != nil {
		return 0, fmt.Errorf("can't read the input level: %w", err)
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		return 0, fmt.Errorf("can't read the input level from %q: %w", out, err)
	}
	return n, nil
}

// micDrill runs the mic drill and exits with its code. The exit waits for runMicDrill to return, so the level is
// already back where it was: os.Exit skips deferred calls, and the restore is one.
func micDrill() {
	os.Exit(runMicDrill())
}

// runMicDrill presses the deck's Mac mic key four times, as the key's two faces send it: mute, mute again (must
// change nothing), unmute, unmute again (must change nothing). Each step passes only on the measured level. It
// returns 0 when every step passed and the level ends where it began, 1 when one did not, 2 when it could not run.
func runMicDrill() (code int) {
	before, err := micLevel()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	if before == 0 {
		fmt.Fprintln(os.Stderr, "the microphone is muted now: unmute it first, so the drill can put it back")
		return 2
	}
	defer func() {
		if !restoreMic(before) && code == 0 {
			code = 1
		}
	}()
	e, _ := env(false)
	fails := 0
	for _, step := range []struct {
		text, word string
		want       int
	}{{"off", "MUTED", 0}, {"off", "MUTED", 0}, {"on", "MIC ON", before}, {"on", "MIC ON", before}} {
		o := e.Perform(context.Background(), layout.Action{Kind: "macMic", Text: step.text, Label: "drill mic " + step.text}, false)
		got, err := micLevel()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		pass := o.OK && o.Word == step.word && got == step.want
		if !pass {
			fails++
		}
		fmt.Printf("press %-3s deck word %-8q level %3d (want %q, %d): %s\n", step.text, o.Word, got, step.word, step.want, map[bool]string{true: "pass", false: "FAIL"}[pass])
	}
	if fails > 0 {
		return 1
	}
	return 0
}

// restoreMic puts the input level back to before, outside the deck's code, when the drill left it anywhere else,
// and reports whether it reads as before afterwards.
func restoreMic(before int) bool {
	if now, err := micLevel(); err == nil && now == before {
		return true
	}
	_ = exec.Command("/usr/bin/osascript", "-e", "set volume input volume "+strconv.Itoa(before)).Run() // #nosec G204 -- a fixed path; the script holds only a number the drill read itself
	now, err := micLevel()
	if err != nil || now != before {
		fmt.Fprintf(os.Stderr, "could not put the input level back to %d (it reads %d, %v): set it in System Settings, Sound, Input\n", before, now, err)
		return false
	}
	fmt.Printf("the drill left the level elsewhere and put it back to %d\n", before)
	return true
}

func env(dry bool) (*actions.Env, *config.Config) {
	home := must(os.UserHomeDir())
	cfg := must(config.Load(filepath.Join(home, ".config", "deckd", "config.json")))
	gates.SetMe(cfg.Login(github.GH))
	return &actions.Env{Cfg: cfg, Receipts: actions.NewReceipts(filepath.Join(here, "drill-receipts.jsonl")),
		Fetch: actions.Fetcher(github.Run), Exec: actions.Exec, Run: actions.SystemRunner(), DryRun: dry,
		AwakePath: filepath.Join(home, ".deckd", "awake.json")}, cfg // the deck's own record, so the deck shows it
}

type agent struct {
	Pid       int    `json:"pid"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	SessionID string `json:"sessionId"`
	Status    string `json:"status"`
}

// front reports which app is frontmost and the tty of Terminal's selected tab in its front window.
func front() (string, string) {
	out, err := exec.Command("/usr/bin/osascript", "-e", `tell application "System Events" to set fa to name of first application process whose frontmost is true
tell application "Terminal" to set t to tty of selected tab of front window
return fa & "|" & t`).CombinedOutput()
	if err != nil {
		return "ERR", strings.TrimSpace(string(out))
	}
	a, t, _ := strings.Cut(strings.TrimSpace(string(out)), "|")
	return a, t
}

func raiseDrill() {
	out := must(exec.Command("claude", "agents", "--json", "--all").Output())
	var list []agent
	must(0, json.Unmarshal(out, &list))
	e, _ := env(false)
	pass, total := 0, 0
	for _, a := range list {
		if a.Kind != "interactive" || a.Pid == 0 {
			continue
		}
		total++
		tty := strings.TrimSpace(string(must(exec.Command("/bin/ps", "-o", "tty=", "-p", strconv.Itoa(a.Pid)).Output()))) // #nosec G204 -- a fixed program and an integer pid
		o := e.Perform(context.Background(), layout.Action{Kind: "raise", Tty: tty, Label: "drill raise " + a.Name, Session: a.SessionID}, false)
		time.Sleep(700 * time.Millisecond)
		app, sel := front()
		ok := o.OK && app == "Terminal" && sel == "/dev/"+tty
		if ok {
			pass++
		}
		fmt.Printf("%-5v %-32s tty=%-8s handler=%v/%q front=%s selected=%s\n", ok, a.Name, tty, o.OK, o.Word, app, sel)
	}
	fmt.Printf("raise drill: %d of %d chats came to the front on the right tab\n", pass, total)
}

func gateDrill(args []string) {
	fs := flag.NewFlagSet("gate", flag.ExitOnError)
	cmd := fs.String("cmd", "", "the gh merge or Atlantis apply command, as a chat would offer it")
	live := fs.Bool("live", false, "really run it (default: dry run through the same path)")
	seen := fs.String("seen", "", "the head the key showed, when it was drawn before a push (NEW PUSH drill)")
	must(0, fs.Parse(args))
	g := gates.Parse(*cmd)
	if g.Kind != gates.Merge && g.Kind != gates.Apply {
		fmt.Println("not a merge or apply:", *cmd)
		os.Exit(1)
	}
	e, _ := env(!*live)
	// The heads the key would have shown: read the PR now, as the live deck does when it draws the key.
	prs, err := e.Fetch(context.Background(), []string{g.Key()})
	if err != nil {
		fmt.Println("drill pre-read failed (the deck's own path runs next):", err)
	}
	p := prs[g.Key()]
	fmt.Printf("me=%q author=%q state=%s checks=%s review=%q mergeState=%s bot=%q head=%.8s\n",
		gates.Login(), p.Author, p.State, p.Checks, p.Review, p.MergeState, p.Bot, p.HeadOid)
	if p.Atlantis != nil {
		fmt.Printf("atlantis: %s discarded=%v projects=%d\n", p.Atlantis.Summary(), p.Atlantis.Discarded, len(p.Atlantis.Projects))
	}
	o := e.Perform(context.Background(), layout.Action{Kind: "gate", Gate: &g, Heads: map[string]string{g.Key(): firstOf(*seen, p.HeadOid)},
		Label: "drill gate " + g.Key()}, true)
	fmt.Printf("deck word: %q ok=%v pending=%v\n", o.Word, o.OK, o.Pending)
	if *live && g.Kind == gates.Merge {
		after, err := e.Fetch(context.Background(), []string{g.Key()})
		if err == nil {
			fmt.Printf("GitHub now says: state=%s\n", after[g.Key()].State)
		}
	}
}

func firstOf(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// startDrill runs the deck's start action with a drill launcher, then finds the new chat in claude agents.
func startDrill(args []string) {
	fs := flag.NewFlagSet("start", flag.ExitOnError)
	cfgPath := fs.String("config", "", "a deck config holding the drill launcher")
	link := fs.String("link", "", "the link the launcher matches")
	must(0, fs.Parse(args))
	cfg := must(config.Load(*cfgPath))
	e := &actions.Env{Cfg: cfg, Receipts: actions.NewReceipts(filepath.Join(here, "drill-receipts.jsonl")),
		Run: actions.SystemRunner()}
	before := map[int]bool{}
	var list []agent
	must(0, json.Unmarshal(must(exec.Command("claude", "agents", "--json", "--all").Output()), &list))
	for _, a := range list {
		before[a.Pid] = true
	}
	o := e.Perform(context.Background(), layout.Action{Kind: "start", URL: *link, Label: "drill start"}, true)
	fmt.Printf("deck word: %q ok=%v\n", o.Word, o.OK)
	for i := 0; i < 20; i++ {
		time.Sleep(1500 * time.Millisecond)
		list = nil
		must(0, json.Unmarshal(must(exec.Command("claude", "agents", "--json", "--all").Output()), &list))
		for _, a := range list {
			if a.Kind == "interactive" && a.Pid != 0 && !before[a.Pid] {
				tty := strings.TrimSpace(string(must(exec.Command("/bin/ps", "-o", "tty=", "-p", strconv.Itoa(a.Pid)).Output()))) // #nosec G204 -- a fixed program and an integer pid
				app, sel := front()
				fmt.Printf("new chat: pid=%d tty=%s status=%s front=%s selected=%s\n", a.Pid, tty, a.Status, app, sel)
				return
			}
		}
	}
	fmt.Println("no new chat appeared in claude agents")
}
