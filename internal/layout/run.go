package layout

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/topazoo/deckd/internal/engine/gates"
	"github.com/topazoo/deckd/internal/engine/github"
	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/engine/model"
)

// Running a command in its chat, on with "run" in the settings' gates. A hold types the "! " line a chat left you into that chat's Terminal tab, as you
// would, so the chat runs it in its own shell (Claude Code's shell mode), sees what it printed and carries on. The
// deck runs nothing itself. A merge or an apply a chat asked for goes into that chat too, but only after the deck's
// own checks (CI, approvals, the head you saw; gates), and as the command the deck checked, pinned to that head: a
// merge the deck ran itself left the chat that asked for it unaware (note 88). See inChat.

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
	return firstNonEmpty(chatRefusal(s), commandRefusal(cmd))
}

// chatRefusal is why chat s cannot take typed keys now, whatever the command.
func chatRefusal(s live.SessionSnap) string {
	switch {
	case s.Tty == "":
		return "NO TAB"
	case s.Status != "idle":
		return "CHAT IS BUSY"
	case !versionAtLeast(s.Version, minRunVersion):
		return "UPDATE CLAUDE"
	}
	return ""
}

// commandRefusal is why cmd cannot be typed as one line: a heredoc or a command split over lines is copied instead.
func commandRefusal(cmd string) string {
	switch {
	case strings.TrimSpace(cmd) == "":
		return "NO COMMAND"
	case strings.ContainsAny(cmd, "\n\r"):
		return "SEVERAL LINES"
	case strings.IndexFunc(cmd, notTypable) >= 0 || !utf8.ValidString(cmd):
		return "ODD CHARACTERS"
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

// runsInChat says whether a hold types an offer into its chat as the chat wrote it: any command but a merge or an
// apply, which go in as the deck checked them (inChat).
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

// commandNoHold is why a chat's key cannot run the one command the chat left you, while its face asks to run it (or it
// is working again with the command still open): held, the key says CHAT IS BUSY or UPDATE CLAUDE, where it would set
// the chat aside or go to its tab. RUN? over a hold that set the chat aside, or went to its tab, read as a hold that
// does not work (note 87). Nil while running in chats is off, for a chat with several commands (a tap opens them) or
// a merge or an apply among them (its PR or plan page holds those), and while nothing stops the command.
func commandNoHold(in Input, s live.SessionSnap) *Refusal {
	if !in.Cfg.GateOn("run") || s.Signing || in.Mem.setAside(s) {
		return nil
	}
	cs := openOffers(s)
	if len(cs) != 1 || !runsInChat(cs[0]) {
		return nil
	}
	switch verb, _, _ := strings.Cut(s.State, " +"); {
	case s.Lane == model.LaneDecide && verb == cs[0].Offer.Verb: // its face asks to run it
	case s.Lane == model.LaneWork: // working again, the command still open
	default:
		return nil // its face asks something else: a question, a permission
	}
	if why := RunRefusal(s, cs[0].Gate.Cmd); why != "" {
		return &Refusal{Word: "CAN'T RUN", Why: why}
	}
	return nil
}

// commandKeyHold is the hold of a key on the COMMANDS page. A merge or an apply holds as its PR or plan page does,
// with the same checks, when that page would offer the hold, and goes into this key's chat (inChat); any other command
// runs in its chat when the chat can take it now. Where there is a hold to try and it cannot be offered, no says why
// (CAN'T MERGE, then NEEDS A REVIEW), and a hold shows that in place of the tap. With its kind of hold off in the
// settings there is nothing to try: a long press copies, as a tap does.
func commandKeyHold(in Input, c command, name string) (hold *Action, ms int, word string, no *Refusal) {
	switch c.g.Gate.Kind {
	case gates.Merge:
		if !in.Cfg.GateOn("merge") {
			return nil, 0, "", nil
		}
		p, ok := in.Snap.PRs[c.g.Gate.Key()]
		if !ok {
			return nil, 0, "", &Refusal{Word: "CAN'T MERGE", Why: "PR NOT READ YET"}
		}
		mk := mergeKeyFrom(in, p, c.s, c.g, true)
		if mk.Hold == nil {
			return nil, 0, "", &Refusal{Word: "CAN'T MERGE", Why: firstNonEmpty(mk.Face.State, mk.Face.Name)} // NEEDS A REVIEW
		}
		return mk.Hold, mk.HoldMs, firstNonEmpty(mk.Face.HoldWord, "MERGE"), nil
	case gates.Apply:
		if !in.Cfg.GateOn("apply") || !atlantisOn(in) {
			return nil, 0, "", nil
		}
		ak := applyKey(in, c.g, c.s)
		if ak.Hold == nil {
			return nil, 0, "", &Refusal{Word: "CAN'T APPLY", Why: firstNonEmpty(ak.Face.State, ak.Face.Name)}
		}
		return ak.Hold, ak.HoldMs, firstNonEmpty(ak.Face.HoldWord, "APPLY"), nil
	}
	if !in.Cfg.GateOn("run") {
		return nil, 0, "", nil // no hold to try: the page says TAP: COPY
	}
	if why := RunRefusal(c.s, c.g.Gate.Cmd); why != "" {
		return nil, 0, "", &Refusal{Word: "CAN'T RUN", Why: why}
	}
	return runAction(c.s, c.g, name), int(DoHold.Milliseconds()), "RUN IN CHAT", nil
}

// inChat says where a merge or an apply chat s asked for (its offer o) runs, once the deck's checks pass: hold types
// it into that chat (actions' gateInChat), so the chat runs it in its own shell and sees it done; wait is why it must
// wait now (CHAT IS BUSY). Both are empty, and the deck runs it itself as before, while running in chats is off and
// for a chat the deck cannot type into at all: no Terminal tab, a Claude Code older than the keys were tried on, or a
// command that does not go as one typed line.
func inChat(in Input, s live.SessionSnap, o live.GateSnap, g gates.Gate, p *github.PR, heads map[string]string, label string) (hold *Action, wait string) {
	if !in.Cfg.GateOn("run") || s.ID == "" {
		return nil, ""
	}
	switch why := RunRefusal(s, gateLine(g, p)); why {
	case "":
		return &Action{Kind: "gateInChat", Gate: &g, Heads: heads, Session: s.ID, Tty: s.Tty, Text: o.Gate.Cmd, Label: label + " in its chat"}, ""
	case "CHAT IS BUSY":
		return nil, why
	}
	return nil, ""
}

// gateLine is the line a hold types into the chat that asked for a merge or an apply: gh with the arguments the deck's
// own run would use, pinned to the head p shows ("" when they cannot be built). gateInChat builds it again from a
// fresh read before it types.
func gateLine(g gates.Gate, p *github.PR) string {
	a := gates.Argv(g, p)
	if a == nil {
		return ""
	}
	return ShellLine(append([]string{"gh"}, a...))
}

// ShellLine is argv as one line a shell reads back into the same words: a word with anything but ASCII letters,
// digits and - _ . / : @ + , goes in single quotes, and a single quote inside one ends the quotes, adds an escaped
// quote and starts them again.
func ShellLine(argv []string) string {
	words := make([]string, len(argv))
	for i, a := range argv {
		if a != "" && strings.IndexFunc(a, unsafeInShell) < 0 {
			words[i] = a
			continue
		}
		words[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
	}
	return strings.Join(words, " ")
}

func unsafeInShell(r rune) bool {
	switch {
	case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		return false
	}
	return !strings.ContainsRune("-_./:@+,", r)
}
