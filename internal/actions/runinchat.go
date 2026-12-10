package actions

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/layout"
)

func init() {
	// A hold that types a command a chat left you into that chat, which runs it in its own shell and sees the result.
	Register("runInChat", Handler{Effect: Do, Run: runInChat})
}

// chatKeys is what the hold types into the chat's tab, in one write. Ctrl+s puts aside anything typed at the prompt,
// and Claude Code puts it back after the command runs. Backspace leaves the shell mode a lone "!" may have left on.
// Then "! " and the command go as one bracketed paste, so a long command arrives whole: typed in one write, a command
// of more than about 55 characters read as a paste whose Return was a new line, and nothing ran (2026-12-09).
// Terminal's do script adds the Return that runs it. Tried from an empty prompt, a typed draft, shell mode left on
// and a shell command half typed, on Claude Code 2.1.333, 2.1.339 and 2.1.341; layout.RunRefusal holds back older ones.
func chatKeys(cmd string) string {
	return "\x13\x7f\x1b[200~! " + cmd + "\x1b[201~"
}

// typeIntoTab types its second argument into the Terminal tab whose tty is its first, and says whether it found the
// tab. Both come in as arguments, never inside the script's text.
const typeIntoTab = `on run argv
  set want to item 1 of argv
  tell application "Terminal"
    repeat with w in windows
      repeat with t in tabs of w
        if tty of t is want then
          do script (item 2 of argv) in t
          return "ok"
        end if
      end repeat
    end repeat
  end tell
  return "none"
end run`

// runInChat types a command a chat left you into that chat's tab, as you would paste it, so the chat runs it in its
// own shell, sees the result and carries on; the deck runs nothing itself. It is off until the settings' gates name
// "run". Before it types, it reads the chat again:
// the chat still offers this very command; layout.RunRefusal passes (a tab, idle at its prompt, a Claude Code the
// keys were tried on, one line); Claude Code's keys are its own (no keybindings.json); and the chat's process is the
// one at its tab's prompt: alive, on that tty, in the foreground and not stopped. A Claude Code put in the background
// with ctrl+z leaves its shell at the prompt, and the shell would run the line itself.
func runInChat(ctx context.Context, e *Env, a layout.Action) Result {
	if !e.Cfg.GateOn("run") {
		return Result{Word: "RUNNING IS OFF"}
	}
	if e.Snap == nil {
		return Result{Word: "NO CHAT"}
	}
	s, ok := sessionIn(e.Snap(), a.Session)
	if !ok {
		return Result{Word: "CHAT CLOSED"}
	}
	if !offers(s, a.Text) {
		return Result{Word: "NOT ASKED NOW"}
	}
	if w := layout.RunRefusal(s, a.Text); w != "" {
		return Result{Word: w}
	}
	if !ttyRx.MatchString(s.Tty) || s.Pid <= 0 {
		return Result{Word: "NO TAB"}
	}
	if customKeys(e) {
		return Result{Word: "CUSTOM KEYS"}
	}
	cmd := []string{osascript, "-e", "(type into " + s.Tty + ")", "! " + a.Text}
	if e.DryRun {
		return Result{OK: true, Word: "DRY RUN", Cmd: cmd}
	}
	out, err := e.Run.Output(ctx, ps, "-o", "stat=,tty=", "-p", strconv.Itoa(s.Pid))
	if err != nil || !atPrompt(string(out), s.Tty) {
		return Result{Word: "NOT AT PROMPT", Cmd: cmd, Out: strings.TrimSpace(string(out))}
	}
	out, err = e.Run.Output(ctx, osascript, "-e", typeIntoTab, "/dev/"+s.Tty, chatKeys(a.Text))
	if err != nil {
		return Result{Word: "NO TERMINAL", Cmd: cmd, Out: string(out) + " " + err.Error()}
	}
	if strings.TrimSpace(string(out)) != "ok" {
		return Result{Word: "NO TAB", Cmd: cmd}
	}
	return Result{OK: true, Word: "RUNNING", Cmd: cmd, Lines: []string{"RUNNING IT", "IN THE CHAT"}}
}

const ps = "/bin/ps"

func sessionIn(snap live.Snapshot, id string) (live.SessionSnap, bool) {
	for _, s := range snap.Sessions {
		if id != "" && s.ID == id {
			return s, true
		}
	}
	return live.SessionSnap{}, false
}

// offers says whether a chat's last reply still asks you to run cmd.
func offers(s live.SessionSnap, cmd string) bool {
	for _, g := range s.Gates {
		if cmd != "" && g.Gate.Cmd == cmd {
			return true
		}
	}
	return false
}

// atPrompt reads `ps -o stat=,tty=` for the chat's process: it is in its terminal's foreground process group ("+"),
// neither stopped ("T") nor gone ("Z"), on the chat's tty.
func atPrompt(out, tty string) bool {
	f := strings.Fields(out)
	return len(f) == 2 && strings.Contains(f[0], "+") && !strings.ContainsAny(f[0], "TZ") && f[1] == tty
}

// customKeys says whether Claude Code may not read the keys the deck types as its own: a keybindings.json can bind
// ctrl+s, backspace or Return to something else. One that cannot be read counts as there.
func customKeys(e *Env) bool {
	dir := e.ClaudeDir
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return true
		}
		dir = filepath.Join(home, ".claude")
	}
	_, err := os.Stat(filepath.Join(dir, "keybindings.json"))
	return !errors.Is(err, fs.ErrNotExist)
}
