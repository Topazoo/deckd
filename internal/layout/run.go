package layout

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/topazoo/deckd/internal/engine/gates"
	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/engine/model"
)

// Running a command in its chat, on with "run" in the settings' gates. A hold types the "! " line a chat left you into that chat's Terminal tab, as you
// would, so the chat runs it in its own shell (Claude Code's shell mode), sees what it printed and carries on. The
// deck runs nothing itself. Merges and applies are not run this way: they keep the deck's own path, which reads CI
// and approvals first (gates).

// MaxRunLen is the longest command, in bytes, a hold runs in a chat: the longest tried (1,500 characters,
// 2026-12-09). A longer one is copied.
const MaxRunLen = 1500

// minRunVersion is the oldest Claude Code the deck's keys were tried on (2026-12-09: 2.1.333, 2.1.339 and 2.1.341,
// from an empty prompt, a typed draft, shell mode left on, and a shell command half typed).
var minRunVersion = [3]int{2, 1, 333}

// RunRefusal says, in a word for the key, why a hold cannot run cmd in chat s now, or "" when it can: the chat has a
// Terminal tab, Claude Code says it is idle at its prompt (not working, asking or running a command), it is a Claude
// Code the keys were tried on, and the command is one line of at most MaxRunLen bytes with nothing a terminal would
// read as a key (control characters, line separators, broken UTF-8).
func RunRefusal(s live.SessionSnap, cmd string) string {
	switch {
	case s.Tty == "":
		return "NO TAB"
	case s.Status != "idle":
		return "CHAT IS BUSY"
	case !versionAtLeast(s.Version, minRunVersion):
		return "UPDATE CLAUDE"
	case strings.TrimSpace(cmd) == "" || strings.IndexFunc(cmd, notTypable) >= 0 || !utf8.ValidString(cmd):
		return "BAD COMMAND"
	case len(cmd) > MaxRunLen:
		return "TOO LONG"
	}
	return ""
}

func notTypable(r rune) bool {
	return unicode.IsControl(r) || r == ' ' || r == ' ' || r == utf8.RuneError
}

// versionAtLeast compares a Claude Code version ("2.1.341") with min; a version that does not read is not.
func versionAtLeast(v string, min [3]int) bool {
	parts := strings.SplitN(v, ".", 3)
	if len(parts) != 3 {
		return false
	}
	for i, p := range parts {
		end := 0
		for end < len(p) && p[end] >= '0' && p[end] <= '9' {
			end++
		}
		n, err := strconv.Atoi(p[:end])
		if err != nil {
			return false
		}
		if n != min[i] {
			return n > min[i]
		}
	}
	return true
}

// openOffers is what a chat's last reply asks you to run that is still open, each command once, in its order.
func openOffers(s live.SessionSnap) []live.GateSnap {
	seen := map[string]bool{}
	var out []live.GateSnap
	for _, g := range s.Gates {
		if moot(g) || seen[g.Gate.Cmd] {
			continue
		}
		seen[g.Gate.Cmd] = true
		out = append(out, g)
	}
	return out
}

// runsInChat says whether a hold types an offer into its chat: any command but a merge or an apply.
func runsInChat(g live.GateSnap) bool {
	return g.Gate.Kind != gates.Merge && g.Gate.Kind != gates.Apply
}

// runAction is the hold that runs an offered command in its chat. The handler reads the chat again before it types.
func runAction(s live.SessionSnap, g live.GateSnap, name string) *Action {
	verb := firstNonEmpty(g.Offer.Verb, "RUN")
	return &Action{Kind: "runInChat", Text: g.Gate.Cmd, Session: s.ID, Tty: s.Tty, Label: "run in " + name + ": " + strings.ToLower(verb)}
}

// commandPress is what a press on a chat's key does when the chat waits on you only to run commands it left you. With
// one it can take now, a hold runs it in the chat (hold, with the word its hold face shows and an ident that names the
// command, so a new command under the finger cancels the hold). With more, a tap opens that chat's commands, each
// with its own hold, as a chat that asks to merge opens its PR's page. Both are nil for any other chat (a merge or an
// apply among its offers, a question, a permission) and while the chat cannot take the keys (busy, an old Claude
// Code, a long command): those keep their tap to the chat and the hold that sets a chat aside.
func commandPress(in Input, s live.SessionSnap, name string) (tap, hold *Action, word, ident string) {
	if !in.Cfg.GateOn("run") || s.Lane != model.LaneDecide || s.Signing || in.Mem.setAside(s) {
		return nil, nil, "", ""
	}
	cs := openOffers(s)
	if len(cs) == 0 {
		return nil, nil, "", ""
	}
	if verb, _, _ := strings.Cut(s.State, " +"); cs[0].Offer.Verb != verb { // the key shows something else (a permission)
		return nil, nil, "", ""
	}
	for _, g := range cs {
		if !runsInChat(g) {
			return nil, nil, "", ""
		}
	}
	if len(cs) > 1 {
		return &Action{Kind: "view", View: "commands", ID: s.ID, Label: "commands of " + name}, nil, "", ""
	}
	if RunRefusal(s, cs[0].Gate.Cmd) != "" {
		return nil, nil, "", ""
	}
	return nil, runAction(s, cs[0], name), "RUN IT", "chat:" + s.ID + ":run:" + cs[0].Gate.Cmd
}

// commandKeyHold is the hold of a key on the COMMANDS page. A merge or an apply holds as its PR or plan page does,
// through the deck's own checked path, when that page would offer the hold; any other command runs in its chat when
// the chat can take it now. A key with no hold copies the command on a long press as on a tap, and its message says
// to paste it.
func commandKeyHold(in Input, c command, name string) (hold *Action, ms int, word string) {
	switch c.g.Gate.Kind {
	case gates.Merge:
		if p, ok := in.Snap.PRs[c.g.Gate.Key()]; ok {
			if mk := mergeKey(in, p); mk.Hold != nil {
				return mk.Hold, mk.HoldMs, "MERGE"
			}
		}
		return nil, 0, ""
	case gates.Apply:
		if atlantisOn(in) {
			if ak := applyKey(in, c.g); ak.Hold != nil {
				return ak.Hold, ak.HoldMs, "APPLY"
			}
		}
		return nil, 0, ""
	}
	if !in.Cfg.GateOn("run") || RunRefusal(c.s, c.g.Gate.Cmd) != "" {
		return nil, 0, ""
	}
	return runAction(c.s, c.g, name), int(DoHold.Milliseconds()), "RUN IN CHAT"
}
