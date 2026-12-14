package actions

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/engine/gates"
	"github.com/topazoo/deckd/internal/engine/github"
	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/engine/model"
	"github.com/topazoo/deckd/internal/layout"
)

// Runner starts outside programs. Tests replace it.
type Runner struct {
	Output func(ctx context.Context, name string, args ...string) ([]byte, error)     // wait for the result
	Stdin  func(ctx context.Context, input string, name string, args ...string) error // wait, with input
	Start  func(name string, args ...string) (int, error)                             // start and leave running; its pid
	Signal func(pid int, sig syscall.Signal) error                                    // signal 0 checks it is alive
}

// SystemRunner runs real programs.
func SystemRunner() Runner {
	return Runner{
		Output: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			return exec.CommandContext(ctx, name, args...).CombinedOutput() // #nosec G204 -- callers pass absolute tool paths and checked arguments; no shell
		},
		Stdin: func(ctx context.Context, input, name string, args ...string) error {
			c := exec.CommandContext(ctx, name, args...) // #nosec G204 -- callers pass absolute tool paths and checked arguments; no shell
			c.Stdin = strings.NewReader(input)
			return c.Run()
		},
		Start: func(name string, args ...string) (int, error) {
			c := exec.Command(name, args...)                   // #nosec G204 -- callers pass absolute tool paths and checked arguments; no shell
			c.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // outlives the deck, as a timer or a browser sign-in should
			if err := c.Start(); err != nil {
				return 0, err
			}
			pid := c.Process.Pid
			go c.Wait()
			return pid, nil
		},
		Signal: func(pid int, sig syscall.Signal) error { return syscall.Kill(pid, sig) },
	}
}

const (
	osascript = "/usr/bin/osascript"
	open      = "/usr/bin/open"
)

var ttyRx = regexp.MustCompile(`^ttys\d{3}$`)

func init() {
	Register("raise", Handler{Effect: Go, Run: raise})
	Register("app", Handler{Effect: Go, Run: app})
	Register("url", Handler{Effect: Go, Run: openURL})
	Register("file", Handler{Effect: Go, Run: openFile})
	Register("copy", Handler{Effect: Go, Run: copyText})
	Register("refresh", Handler{Effect: Look, Run: refresh})
	// A sign-in only opens the browser, where the approval stays yours; a start, a new chat or a resume opens a
	// Terminal window; a handoff copies a line and brings its chat forward, and you paste it yourself. All are taps.
	Register("sso", Handler{Effect: Go, Run: ssoLogin})
	Register("start", Handler{Effect: Go, Run: startSession})
	Register("newchat", Handler{Effect: Go, Run: newChat})
	Register("launch", Handler{Effect: Go, Run: launchFixed})
	Register("streamdeckApp", Handler{Effect: Go, Run: openStreamDeckApp})
	Register("resume", Handler{Effect: Go, Run: resumeChat})
	Register("handoff", Handler{Effect: Go, Run: handoff})
	Register("gate", Handler{Effect: Do, Run: runGate})
	Register("awake", Handler{Effect: Do, Run: keepAwake})
	Register("run", Handler{Effect: Do, Run: runScriptHold})
}

// runScriptHold runs the hold command the config gives a script tile. The command comes from the config only, never
// from the script's output.
func runScriptHold(ctx context.Context, e *Env, a layout.Action) Result {
	sc, ok := e.Cfg.Scripts[a.Text]
	if !ok || sc.Hold == nil || len(sc.Hold.Run) == 0 {
		return Result{Word: "NO COMMAND"}
	}
	cmd := config.ExpandArgs(sc.Hold.Run)
	if e.DryRun {
		return Result{OK: true, Word: "DRY RUN", Cmd: cmd}
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	out, err := e.Run.Output(ctx, cmd[0], cmd[1:]...)
	if err != nil {
		return Result{Word: "FAILED", Cmd: cmd, Out: string(out) + " " + err.Error()}
	}
	return Result{OK: true, Word: "DONE", Cmd: cmd, Out: string(out)}
}

// raise brings the Terminal window forward and selects the tab on this tty. It asks first whether Terminal runs:
// telling an app that is not running starts it, so a chat in another terminal (iTerm2, Ghostty) started Terminal,
// hidden, and the key said NO TAB (Mac integrations review, 2026-12-11).
func raise(ctx context.Context, e *Env, a layout.Action) Result {
	if !ttyRx.MatchString(a.Tty) {
		return Result{Word: "NO TAB"}
	}
	script := `if application "Terminal" is not running then return "NOTRUNNING"
tell application "Terminal"
  repeat with w in windows
    repeat with t in tabs of w
      if tty of t is "/dev/` + a.Tty + `" then
        set selected of t to true
        set index of w to 1
        activate
        return "ok"
      end if
    end repeat
  end repeat
  return "none"
end tell`
	cmd := []string{osascript, "-e", "(raise " + a.Tty + ")"}
	if e.DryRun {
		return Result{OK: true, Word: "DRY RUN", Cmd: cmd}
	}
	out, err := e.Run.Output(ctx, osascript, "-e", script)
	if err != nil {
		return Result{Word: "NO TERMINAL", Cmd: cmd, Out: string(out) + " " + err.Error()}
	}
	switch strings.TrimSpace(string(out)) {
	case "ok":
		return Result{OK: true, Cmd: cmd}
	case "NOTRUNNING":
		return Result{Word: "NO TERMINAL", Cmd: cmd}
	}
	return Result{Word: "NO TAB", Cmd: cmd}
}

// app brings an allowed app forward (the 1Password prompt).
func app(ctx context.Context, e *Env, a layout.Action) Result {
	allowed := false
	for _, n := range e.Cfg.Apps {
		if n == a.Text {
			allowed = true
		}
	}
	if !allowed {
		return Result{Word: "NOT ALLOWED"}
	}
	cmd := []string{open, "-a", a.Text}
	if e.DryRun {
		return Result{OK: true, Word: "DRY RUN", Cmd: cmd}
	}
	if out, err := e.Run.Output(ctx, open, "-a", a.Text); err != nil {
		return Result{Word: "NO APP", Cmd: cmd, Out: string(out)}
	}
	return Result{OK: true, Cmd: cmd}
}

// openURL opens an https link, in the configured browser unless the link is one it skips.
func openURL(ctx context.Context, e *Env, a layout.Action) Result {
	if !config.WebURL(a.URL) {
		return Result{Word: "BAD LINK"}
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	cmd := []string{open, a.URL}
	if e.Cfg.OpensInBrowser(a.URL) {
		cmd = []string{open, "-a", e.Cfg.Browser, a.URL}
	}
	if e.DryRun {
		return Result{OK: true, Word: "DRY RUN", Cmd: cmd}
	}
	if r, ok := openTab(ctx, e, a.URL); ok {
		return r
	}
	if out, err := e.Run.Output(ctx, cmd[0], cmd[1:]...); err != nil {
		return Result{Word: "FAILED", Cmd: cmd, Out: string(out)}
	}
	if e.Cfg.Console {
		return Result{OK: true, Word: "REQUEST SENT", Cmd: cmd}
	}
	return Result{OK: true, Cmd: cmd}
}

// openFile opens a file in its usual app, or as text when no app claims it.
// File paths come from transcripts, which anyone's text can reach, so a tap may only show a file, never run one.
// Documents and pictures open in their usual app; code and data open as text (open -t never runs anything); every
// other path, including apps, .command, .terminal and .workflow files, folders and files with no extension, is shown
// in Finder (open -R). The kind is read from the file a symlink finally names, so a link named notes.md that points
// at a .command file is only shown in Finder.
var (
	viewInApp  = map[string]bool{".md": true, ".markdown": true, ".txt": true, ".pdf": true, ".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".html": true, ".htm": true}
	viewAsText = map[string]bool{".json": true, ".jsonl": true, ".yaml": true, ".yml": true, ".toml": true, ".csv": true, ".log": true, ".go": true, ".ts": true, ".tsx": true, ".js": true, ".mjs": true, ".py": true, ".sql": true, ".sh": true, ".zsh": true, ".tf": true, ".hcl": true, ".css": true, ".xml": true, ".diff": true, ".patch": true}
)

// fileCommand is how a tap shows the file at path: the open arguments, or a word when it will not.
func fileCommand(path string) ([]string, string) {
	if path == "" || !filepath.IsAbs(path) {
		return nil, "NO FILE"
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, "GONE"
	}
	st, err := os.Stat(real)
	if err != nil {
		return nil, "GONE"
	}
	ext := strings.ToLower(filepath.Ext(real))
	switch {
	case !st.Mode().IsRegular():
		return []string{open, "-R", real}, ""
	case viewInApp[ext]:
		return []string{open, real}, ""
	case viewAsText[ext]:
		return []string{open, "-t", real}, ""
	}
	return []string{open, "-R", real}, ""
}

func openFile(ctx context.Context, e *Env, a layout.Action) Result {
	cmd, word := fileCommand(a.Path)
	if cmd == nil {
		return Result{Word: word}
	}
	if e.DryRun {
		return Result{OK: true, Word: "DRY RUN", Cmd: cmd}
	}
	if out, err := e.Run.Output(ctx, cmd[0], cmd[1:]...); err != nil {
		return Result{Word: "FAILED", Cmd: cmd, Out: string(out)}
	}
	if cmd[1] == "-R" {
		return Result{OK: true, Word: "IN FINDER", Cmd: cmd}
	}
	return Result{OK: true, Cmd: cmd}
}

// copyText puts text on the clipboard.
func copyText(ctx context.Context, e *Env, a layout.Action) Result {
	if a.Text == "" {
		return Result{Word: "EMPTY"}
	}
	cmd := []string{"/usr/bin/pbcopy"}
	if e.DryRun {
		return Result{OK: true, Word: "DRY RUN", Cmd: cmd}
	}
	if err := e.Run.Stdin(ctx, a.Text, "/usr/bin/pbcopy"); err != nil {
		return Result{Word: "FAILED", Cmd: cmd, Out: err.Error()}
	}
	return Result{OK: true, Word: "COPIED", Cmd: cmd}
}

// Sources a refresh key may name: the hub's, then the apps poller's.
var (
	hubSources  = []string{"github", "agents", "focus"}
	appsSources = []string{"browser", "call", "slack", "mic", "aws"}
)

// refresh reads sources again now. Text names one source (see hubSources and appsSources), or is empty for all of
// them but aws, whose check starts the AWS CLI once per role. A name the deck does not have answers UNKNOWN, so a key
// built with a typo says so instead of reading nothing.
func refresh(ctx context.Context, e *Env, a layout.Action) Result {
	var toHub, toApps []string
	switch {
	case a.Text == "":
		toHub, toApps = hubSources, appsSources[:len(appsSources)-1]
	case slices.Contains(hubSources, a.Text):
		toHub = []string{a.Text}
	case slices.Contains(appsSources, a.Text):
		toApps = []string{a.Text}
	default:
		return Result{Word: "UNKNOWN", Out: "no source named " + a.Text}
	}
	if e.Hub != nil {
		e.Hub.Refresh(toHub...)
	}
	if e.Apps != nil {
		e.Apps.Refresh(toApps...)
	}
	return Result{OK: true, Word: "READING"}
}

// runGate merges or applies through gates.Run: it reads the PR again, refuses on any failed check or a head that moved
// since the key was drawn, runs gh without a shell, and reads a merge back.
func runGate(ctx context.Context, e *Env, a layout.Action) Result {
	if a.Gate == nil {
		return Result{Word: "NO GATE"}
	}
	if !layout.GateOn(e.Cfg, *a.Gate) {
		return Result{Word: "GATES OFF"} // the person has not turned this kind of gate on (config "gates")
	}
	res := gates.Run(ctx, *a.Gate, gates.Seen(a.Heads), e.Fetch, e.Exec, e.DryRun)
	word := res.Word
	if !res.OK {
		word = layout.Plain(word) // a refusal in plain words; MERGED from a merge that ran is not ALREADY MERGED
	}
	r := Result{OK: res.OK, Word: word, Out: res.Out, Cmd: res.Argv, Checks: map[string]any{"heads": a.Heads}}
	for _, s := range res.Steps {
		if len(s.Argv) > 0 {
			r.Cmd = append(r.Cmd, strings.Join(s.Argv, " "))
		}
		if s.Out != "" {
			r.Out = strings.TrimSpace(r.Out + " " + s.Out)
		}
	}
	if res.OK && !res.DryRun && a.Gate.Kind == gates.Apply {
		r.Pending = true // APPLIED is read back from Atlantis's answer on the PR
	}
	if e.Hub != nil {
		e.Hub.Refresh("github")
	}
	return r
}

// awsCLI is the AWS CLI's path, or "" when it is not installed. Tests replace it.
var awsCLI = findAWSCLI

func findAWSCLI() string {
	for _, p := range []string{"/opt/homebrew/bin/aws", "/usr/local/bin/aws"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// CheckSSO asks AWS whether the sign-in still works, with read-only calls (sts get-caller-identity) through the
// deck's own roles (ssoCheckProfiles). A working sign-in renews the cached access token as it answers, so the deck's
// watcher sees the new expiry. signedIn false with a nil error: AWS said the session ended. An error: it could not
// tell (AWS off, no network, no CLI, no role on the session).
func CheckSSO(ctx context.Context, cfg *config.Config) (signedIn bool, err error) {
	aws, profiles := awsCLI(), ssoCheckProfiles(cfg)
	switch {
	case !cfg.ToolOn("aws"):
		return false, errors.New("aws is off")
	case aws == "":
		return false, errors.New("no aws cli")
	case len(profiles) == 0:
		return false, errors.New("no role of the deck's is on the sso session")
	}
	home, _ := os.UserHomeDir()
	run := func(profile string) (string, error) {
		out, err := exec.CommandContext(ctx, aws, "sts", "get-caller-identity", "--profile", profile, "--query", "Account", "--output", "text").CombinedOutput() // #nosec G204 -- fixed tool path and arguments; the profile name is checked
		return string(out), err
	}
	ends := func() time.Time {
		t, _ := live.SSOTokenEnds(home)
		return t
	}
	return askProfiles(ctx, profiles, run, ends)
}

// ssoCheckProfiles are the profiles the sign-in check may ask through: the roles the AWS page lists, never another
// profile on the session. A profile without cached keys fetches new ones when asked, which starts a role session in
// AWS; through every profile on the session that reached an administrator role the deck never shows (audit
// 2026-12-08). None while AWS is off.
func ssoCheckProfiles(cfg *config.Config) []string {
	if !cfg.ToolOn("aws") {
		return nil
	}
	return cfg.AWSRoleProfiles()
}

// askProfiles is CheckSSO's reasoning. A profile whose role keys are still cached answers without the sign-in, so
// one profile can say yes after the session ended (observed 2026-12-07 23:46: two dev profiles worked on cached keys
// while the prod profiles said "Token has expired and refresh failed", and the deck showed AWS signed in). So the
// profiles are asked in turn until one has to use the sign-in itself: it renews it (the cached token's end moves on)
// or finds it ended. At most that one profile fetches new keys; the others answer from their cache. When every
// profile answers from its cache, every one works: signed in until the next check.
func askProfiles(ctx context.Context, profiles []string, run func(string) (string, error), ends func() time.Time) (bool, error) {
	before := ends()
	worked := 0
	var firstErr error
	for _, p := range profiles {
		if ctx.Err() != nil {
			break
		}
		out, err := run(p)
		switch {
		case err != nil && ssoEnded(out):
			return false, nil
		case err != nil:
			if firstErr == nil {
				msg := strings.TrimSpace(out)
				if len(msg) > 160 {
					msg = msg[:160]
				}
				firstErr = fmt.Errorf("aws sts (%s): %s", p, msg)
			}
			continue
		}
		worked++
		if after := ends(); after.After(before) && after.After(time.Now()) {
			return true, nil // this profile renewed the sign-in
		}
	}
	switch {
	case worked > 0 && ctx.Err() == nil:
		return true, nil
	case firstErr != nil:
		return false, firstErr
	}
	return false, errors.New("the check ran out of time")
}

// ssoEnded reads the AWS CLI's answer for a session that ended, as against one it could not reach.
func ssoEnded(out string) bool {
	o := strings.ToLower(out)
	return strings.Contains(o, "aws sso login") || strings.Contains(o, "token has expired") ||
		strings.Contains(o, "session associated with this profile has expired") || strings.Contains(o, "refresh failed")
}

// signIn is the sign-in the deck started last, so a second tap while it waits in the browser starts no second one.
type signIn struct {
	mu  sync.Mutex
	pid int
}

// ssoLogin starts the AWS SSO sign-in; the approval in the browser stays the person's. The key waits (Pending) until
// the deck reads the new sign-in. While the sign-in it started still runs, a tap on any sign-in key starts no other:
// a second page with a second code left one of them waiting until it timed out (audit 2026-12-08).
func ssoLogin(ctx context.Context, e *Env, a layout.Action) Result {
	aws, session := awsCLI(), e.Cfg.SSO()
	switch {
	case aws == "":
		return Result{Word: "NO AWS CLI"}
	case session == "":
		return Result{Word: "SET SSO"}
	}
	cmd := []string{aws, "sso", "login", "--sso-session", session}
	if e.DryRun {
		return Result{OK: true, Word: "DRY RUN", Cmd: cmd}
	}
	e.sso.mu.Lock()
	defer e.sso.mu.Unlock()
	if e.sso.pid != 0 && e.Run.Signal != nil && e.Run.Signal(e.sso.pid, 0) == nil {
		return Result{OK: true, Word: "IN BROWSER", Pending: true} // the first still waits for your approval
	}
	pid, err := e.Run.Start(cmd[0], cmd[1:]...)
	if err != nil {
		return Result{Word: "FAILED", Cmd: cmd, Out: err.Error()}
	}
	e.sso.pid = pid
	if e.Hub != nil {
		e.Hub.Refresh("sso")
	}
	return Result{OK: true, Word: "IN BROWSER", Pending: true, Cmd: cmd}
}

// shellQuote quotes s for a POSIX shell.
func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// appleString quotes s for an AppleScript string literal.
func appleString(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// startLine is the command START types into a new Terminal window: cd into the folder, then claude with the prompt.
// Both are single-quoted for the shell (zsh, bash or sh read them the same way: tests run it through each); the link
// was already held to letters, digits and ./_?=&%:+~#- by the launcher. A folder or prompt with a control character
// (a line break would end the typed line early) is refused.
func startLine(dir, prompt, link string) (string, bool) {
	p := strings.ReplaceAll(prompt, "{link}", link)
	for _, s := range []string{dir, p} {
		if strings.IndexFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0 {
			return "", false
		}
	}
	return "cd " + shellQuote(dir) + " && claude " + shellQuote(p), true
}

// terminalScript is the AppleScript that types line into a new Terminal window.
func terminalScript(line string) string {
	return "tell application \"Terminal\"\n  do script " + appleString(line) + "\n  activate\nend tell"
}

// startSession opens a new Terminal window in the launcher's folder running Claude Code with the launcher's prompt.
func startSession(ctx context.Context, e *Env, a layout.Action) Result {
	l := e.Cfg.Launcher(a.URL)
	if l == nil {
		return Result{Word: "NO LAUNCHER"}
	}
	if st, err := os.Stat(l.Dir); err != nil || !st.IsDir() {
		return Result{Word: "NO FOLDER"}
	}
	line, ok := startLine(l.Dir, l.Prompt, a.URL)
	if !ok {
		return Result{Word: "BAD PROMPT"}
	}
	return inTerminal(ctx, e, line, "STARTED")
}

// launchFixed opens a new Terminal window in a fixed launcher's folder running Claude Code with its prompt as it is.
// The launcher comes from the settings by its name; a launcher with a match only starts from a copied link.
func launchFixed(ctx context.Context, e *Env, a layout.Action) Result {
	l := e.Cfg.LauncherNamed(a.ID)
	if l == nil || !l.Fixed() {
		return Result{Word: "NO LAUNCHER"}
	}
	if strings.Contains(l.Prompt, "{link}") { // no match to take a link from: doctor says so too
		return Result{Word: "BAD PROMPT"}
	}
	if !folderOK(l.Dir) {
		return Result{Word: "NO FOLDER"}
	}
	if l.Prompt == "" {
		return inTerminal(ctx, e, "cd "+shellQuote(l.Dir)+" && claude", "STARTED")
	}
	line, ok := startLine(l.Dir, l.Prompt, "")
	if !ok {
		return Result{Word: "BAD PROMPT"}
	}
	return inTerminal(ctx, e, line, "STARTED")
}

// openStreamDeckApp brings the Stream Deck app forward, where a profile is picked: PREVIOUS PROFILE's way out when
// the app has no profile on record before deckd's, as a plugin may switch only to the profiles it ships.
func openStreamDeckApp(ctx context.Context, e *Env, a layout.Action) Result {
	cmd := []string{open, "-b", "com.elgato.StreamDeck"}
	if e.DryRun {
		return Result{OK: true, Word: "DRY RUN", Cmd: cmd}
	}
	out, err := e.Run.Output(ctx, cmd[0], cmd[1:]...)
	if err != nil {
		return Result{Word: "FAILED", Cmd: cmd, Out: string(out) + " " + err.Error()}
	}
	return Result{OK: true, Word: "OPENED", Cmd: cmd}
}

// folderOK reports whether dir is a folder a new Terminal window may cd into: a full path to an existing folder with
// no control characters (a line break would end the typed line early).
func folderOK(dir string) bool {
	if !filepath.IsAbs(dir) || strings.IndexFunc(dir, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0 {
		return false
	}
	st, err := os.Stat(dir)
	return err == nil && st.IsDir()
}

// inTerminal types line into a new Terminal window and brings it forward.
func inTerminal(ctx context.Context, e *Env, line, word string) Result {
	cmd := []string{osascript, "-e", "Terminal: do script " + line}
	if e.DryRun {
		return Result{OK: true, Word: "DRY RUN", Cmd: cmd}
	}
	if out, err := e.Run.Output(ctx, osascript, "-e", terminalScript(line)); err != nil {
		return Result{Word: "FAILED", Cmd: cmd, Out: string(out) + " " + err.Error()}
	}
	return Result{OK: true, Word: word, Cmd: cmd}
}

// newChat opens a new Terminal window in a folder running Claude Code.
func newChat(ctx context.Context, e *Env, a layout.Action) Result {
	if !folderOK(a.Path) {
		return Result{Word: "NO FOLDER"}
	}
	return inTerminal(ctx, e, "cd "+shellQuote(a.Path)+" && claude", "OPENED")
}

// resumeChat reopens an ended chat in a new Terminal window, in the folder it ran in.
func resumeChat(ctx context.Context, e *Env, a layout.Action) Result {
	if !live.ValidSessionID(a.ID) {
		return Result{Word: "BAD CHAT"}
	}
	if !folderOK(a.Path) {
		return Result{Word: "NO FOLDER"}
	}
	return inTerminal(ctx, e, "cd "+shellQuote(a.Path)+" && claude --resume "+shellQuote(a.ID), "OPENED")
}

// handoff puts a command a chat proposed on the clipboard, "! " in front, and brings the chat forward. You paste it
// into the chat and press Return, so the chat runs it in its own shell and sees the result. The deck runs nothing.
// A command is one line, or a command line with the heredocs it feeds, to their end words (a JSON body for gh api).
func handoff(ctx context.Context, e *Env, a layout.Action) Result {
	multi := strings.Contains(a.Text, "\n")
	if !strings.HasPrefix(a.Text, "! ") || strings.Contains(a.Text, "\r") || (multi && !model.IsHeredocCommand(a.Text)) {
		return Result{Word: "BAD COMMAND"}
	}
	c := copyText(ctx, e, layout.Action{Text: a.Text})
	if !c.OK {
		return c
	}
	r := raise(ctx, e, a)
	r.Cmd = append(c.Cmd, r.Cmd...)
	if !r.OK {
		r.Lines = []string{"COPIED, BUT", r.Word}
		return r
	}
	r.Lines = []string{"COPIED.", "PASTE IT IN THE CHAT", "AND PRESS RETURN"}
	return r
}

// Fetcher reads PRs through gh for the gate re-check.
func Fetcher(run github.Runner) gates.Fetcher {
	return func(ctx context.Context, keys []string) (map[string]github.PR, error) {
		return github.Fetch(ctx, run, keys, time.Now())
	}
}

// RunFetcher reads one GitHub Actions run with run (gh), as GitHub says now, for an approval's hold.
func RunFetcher(run github.Runner) gates.RunFetcher {
	return func(ctx context.Context, repo string, id int64) (github.WorkflowRun, error) {
		return github.FetchRun(ctx, run, repo, id, time.Now())
	}
}

// ReviewFetcher reads a run's review history with run (gh), to confirm an approval.
func ReviewFetcher(run github.Runner) func(ctx context.Context, repo string, id int64) ([]github.Review, error) {
	return func(ctx context.Context, repo string, id int64) ([]github.Review, error) {
		return github.FetchReviews(ctx, run, repo, id)
	}
}

// Exec runs gh for a gate, without a shell.
func Exec(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).CombinedOutput() // #nosec G204 -- gh for a gate: gates.Run checked every argument; no shell
}
