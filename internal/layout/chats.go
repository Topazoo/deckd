package layout

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/topazoo/deckd/internal/engine/gates"
	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/engine/model"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/render"
	"github.com/topazoo/deckd/internal/render/label"
)

// chatKey is one chat: its name, what it waits on or is doing and for how long, and a press that brings its tab
// forward (or the signing prompt it waits on).
func chatKey(in Input, s live.SessionSnap, name string) Key {
	k := tabKey(in, s, name)
	if !s.Signing {
		if tap, ok := offerPage(in, s); ok {
			k.Face.Mark, k.Tap = face.MarkPage, tap
		}
	}
	tap, hold, word, ident := commandPress(in, s, name)
	if tap != nil { // several commands: its commands page, where each has its hold
		k.Face.Mark, k.Tap = face.MarkPage, tap
	}
	if hold != nil { // one command it can take now: the hold runs it in the chat
		k.Hold, k.HoldMs, k.Face.HoldWord, k.Ident = hold, int(DoHold.Milliseconds()), word, ident
		return k
	}
	if no := commandNoHold(in, s); no != nil { // one command it cannot take now (CHAT IS BUSY): a hold says so
		k.NoHold = no
		return k
	}
	if model.NeedsYou(s.Lane) && !in.Mem.setAside(s) {
		// A hold sets it aside until it changes: the way to clear a chat that waits but that you are done with, now that
		// a look no longer clears one (stillAsks).
		k.Hold, k.HoldMs = &Action{Kind: "later", Session: s.ID, Label: "set aside " + name}, int(DoHold.Milliseconds())
		k.Face.HoldWord = "SET ASIDE" // a chat's face does not say what its hold does: the hold face does
	}
	return k
}

// tabKey is a chat whose press always goes to the chat itself: its Terminal tab, or the signing prompt while a commit
// waits to be signed. OPEN CHAT on a PR or plan page is one (it must not lead back to the page it is on).
func tabKey(in Input, s live.SessionSnap, name string) Key {
	seen := in.Mem.seen(s)
	f := face.Key{Kind: face.Chat, Name: name, State: chatState(s, in.Now), Lane: chatLane(s, seen)}
	if in.Cfg != nil && in.Cfg.Console && in.View.Name != "home" && in.View.Name != "" && !s.Since.IsZero() {
		f.Age = Age(max(0, in.Now.Sub(s.Since)))
		f.State = strings.TrimSuffix(f.State, " "+strings.ToUpper(f.Age))
	}
	if in.Mem.setAside(s) {
		f.Lane = face.Quiet
	}
	k := Key{Ident: "chat:" + s.ID}
	switch {
	case s.Signing:
		f.Mark = face.MarkOut
		k.Tap = &Action{Kind: "app", Text: "1Password", Session: s.ID, Label: "signing prompt for " + name}
	case s.Tty != "":
		f.Mark = face.MarkOut
		k.Tap = &Action{Kind: "raise", Tty: s.Tty, Session: s.ID, Label: "raise " + name}
	}
	k.Face = f
	return k
}

// bubbleFor is the chat bubble a lane draws (render's chat key): lines while it waits on you, dots while it works.
func bubbleFor(l face.Lane) string {
	switch l {
	case face.Turn, face.Decide:
		return "chat-circle-text"
	case face.Work:
		return "chat-circle-dots"
	}
	return "chat-circle"
}

// offerPage is where a chat that asks to merge or apply leads: that PR's page or that plan's page, which hold both
// the hold that does it and OPEN CHAT, so the choice between pressing the deck and answering the chat is made on
// one page (shown only the chat, readers could not tell which to do). ok is false for any other chat, and for a PR
// the deck cannot show (not yours, or not read yet): that chat goes to its tab as before.
func offerPage(in Input, s live.SessionSnap) (*Action, bool) {
	if s.Lane != model.LaneDecide {
		return nil, false
	}
	verb, _, _ := strings.Cut(s.State, " +")
	for _, g := range s.Gates {
		if moot(g) {
			continue
		}
		if g.Offer.Verb != verb { // the key shows the first offer still open; a question or permission goes to the chat
			return nil, false
		}
		switch g.Gate.Kind {
		case gates.Merge:
			if p, ok := in.Snap.PRs[g.Gate.Key()]; ok && gates.Mine(p.Author) {
				return &Action{Kind: "view", View: "pr", ID: p.Key, Label: "PR " + p.Key}, true
			}
		case gates.Apply:
			if atlantisOn(in) {
				return &Action{Kind: "view", View: "plan", ID: g.Gate.Cmd, Label: "plan " + g.Gate.Key()}, true
			}
		case gates.Batch: // a chain of merges and applies: this chat's commands, where the chain holds after its checks
			return &Action{Kind: "view", View: "commands", ID: s.ID, Label: "commands of " + DisplayName(s)}, true
		}
		return nil, false
	}
	return nil, false
}

// chatState is the line under a chat's name: what it waits on, or what it is doing, and for how long ("WAITING 1H",
// "WORKING 9M", "QUESTION 3M", "MERGE? 14M", "IDLE 2D"). The time goes when the line would not fit.
func chatState(s live.SessionSnap, now time.Time) string {
	word, named, timed := "", "", true
	switch s.Lane {
	case model.LaneDecide:
		switch s.State {
		case "APPROVE?":
			word = "PERMISSION"
		case "ANSWER?":
			word = "QUESTION"
		case "PLAN OK?":
			word = "PLAN OK?"
		case "SIGN":
			word, timed = "SIGN COMMIT", false
		default: // an offered command, by its verb: "MERGE", "RUN +1"
			v, _, _ := strings.Cut(s.State, " +")
			word = strings.TrimSuffix(v, "?") + "?"
			if what := offerObject(s, v); what != "" {
				named = strings.TrimSuffix(v, "?") + " " + what + "?"
			}
		}
	case model.LaneStall:
		if s.State == "LIMIT" {
			word, timed = "HIT LIMIT", false
			if s.Limit != nil && !s.Limit.ResetsAt.IsZero() {
				if sameDay(s.Limit.ResetsAt, now) {
					word = "LIMIT TILL " + clock(s.Limit.ResetsAt)
				} else {
					word = "LIMIT TILL " + strings.ToUpper(s.Limit.ResetsAt.Local().Format("Mon"))
				}
			}
		} else {
			word = s.State // API ERROR
		}
	case model.LaneTurn:
		// Not WAITING, the engine's word, which left readers asking "waiting for what?": YOUR TURN says who
		// moves next.
		word = "YOUR TURN"
		if s.State == "RESUME" {
			word = "CAN RESUME"
		}
	case model.LaneWork:
		word = "WORKING"
		var n, m int
		if _, err := fmt.Sscanf(s.State, "STEP %d/%d", &n, &m); err == nil && m > 0 {
			word, timed = fmt.Sprintf("STEP %d OF %d", n, m), false
		}
	default:
		// One word for every grey chat: nothing asked of you. UPDATED beside IDLE read as one state in two words, or
		// as something waiting.
		word = "IDLE"
	}
	age := ""
	if timed && !s.Since.IsZero() {
		if a := strings.ToUpper(Age(now.Sub(s.Since))); a != "NOW" {
			age = " " + a
		}
	}
	// The thing asked about, with the time, when it fits: "MERGE #640? 14M", else the shorter forms.
	for _, line := range []string{named + age, named, word + age} {
		if line != "" && line != age && render.Fits(line, 22) {
			return line
		}
	}
	return word
}

// offerObject names what an offered command acts on, for the chat key: "#640" for a merge. Applies are not named
// here: "APPLY PROD PLATFORM?" does not fit, and the plan's page, one press away, names it.
func offerObject(s live.SessionSnap, verb string) string {
	for _, g := range s.Gates {
		if moot(g) || g.Offer.Verb != verb {
			continue
		}
		if g.Gate.Kind == gates.Merge && g.Gate.Number > 0 {
			return fmt.Sprintf("#%d", g.Gate.Number)
		}
		if g.Gate.Kind == gates.Deploy && g.Run != nil { // APPROVE PRODUCTION? when it fits
			if ws := g.Run.Yours(); len(ws) > 0 {
				return strings.ToUpper(ws[0].Env)
			}
		}
		return ""
	}
	return ""
}

// chatLane is a chat's colour: amber while it waits on you and you have not looked (a blocked chat stays amber until
// answered), red while stopped, blue while working, plain otherwise.
func chatLane(s live.SessionSnap, seen bool) face.Lane {
	switch s.Lane {
	case model.LaneDecide:
		return face.Decide // every decide state still asks: a look does not answer it
	case model.LaneStall:
		return face.Stall
	case model.LaneTurn:
		if !seen || stillAsks(s) {
			return face.Turn
		}
	case model.LaneWork:
		return face.Work
	}
	return face.Quiet
}

// laneRank orders chats on ALL CHATS after the home row: what asks you first, then working, then the rest.
func laneRank(s live.SessionSnap) int {
	switch {
	case s.Lane == model.LaneDecide:
		return 0
	case s.Lane == model.LaneStall:
		return 1
	case s.Lane == model.LaneTurn:
		return 2
	case s.Lane == model.LaneWork:
		return 3
	case s.State == "UPDATED":
		return 4
	}
	return 5
}

// chatsPage lists every open chat: the home row first, in its order, so the two pages agree; then the rest, what asks
// you first, newest first within each. CLOSED CHATS keeps the corner.
func chatsPage(in Input) [N]Key {
	ss := append([]live.SessionSnap(nil), in.Snap.Sessions...)
	place := func(s live.SessionSnap) int {
		if p, ok := in.Mem.Chats[s.ID]; ok {
			return p
		}
		return N
	}
	sort.SliceStable(ss, func(i, j int) bool {
		a, b := ss[i], ss[j]
		if pa, pb := place(a), place(b); pa != pb {
			return pa < pb
		}
		if ra, rb := laneRank(a), laneRank(b); ra != rb {
			return ra < rb
		}
		if !a.Since.Equal(b.Since) {
			return a.Since.After(b.Since)
		}
		return a.ID < b.ID
	})
	names := distinctNames(ss)
	items := make([]Key, 0, len(ss))
	for _, s := range ss {
		items = append(items, chatKey(in, s, names[s.ID]))
	}
	closed := Key{Face: face.Key{Kind: face.Tile, Icon: "clock-counter-clockwise", Name: "CLOSED CHATS", Mark: face.MarkPage, Lane: face.Quiet},
		Tap: &Action{Kind: "view", View: "closed", Label: "closed chats"}, Ident: "closed"}
	if len(in.Snap.Closed) == 0 {
		closed = flatKey("", "NO CLOSED CHATS", "LAST 14 DAYS", face.Quiet, "closed:none")
	}
	return listPage(in, "ALL CHATS", fmt.Sprintf("%d OPEN", len(ss)), items, &closed)
}

// closedPage lists chats that have ended, newest first; a press reopens one in a new Terminal window.
func closedPage(in Input) [N]Key {
	items := make([]Key, 0, len(in.Snap.Closed))
	for _, c := range in.Snap.Closed {
		name := closedName(c)
		// The history icon of the CLOSED CHATS key, not a bubble: a closed chat looked like an idle open one.
		f := face.Key{Kind: face.Chat, Icon: "clock-counter-clockwise", Name: name, State: "CLOSED " + strings.ToUpper(Age(in.Now.Sub(c.At))), Lane: face.Quiet}
		k := Key{Face: f, Ident: "closed:" + c.ID}
		if c.Cwd != "" {
			k.Face.Mark = face.MarkOut
			k.Tap = &Action{Kind: "resume", ID: c.ID, Path: c.Cwd, Label: "reopen " + name}
		}
		items = append(items, k)
	}
	return listPage(in, "CLOSED CHATS", "TAP TO REOPEN", items, nil)
}

// closedName is an ended chat's name as the open ones are named: its title in at most two short lines, else its repo.
func closedName(c live.ClosedSnap) string {
	it := label.Item{Title: c.Title, Repo: c.Repo}
	if len(c.ID) >= 4 {
		it.ShortID = c.ID[:4]
	}
	if w := wholeName(it); w != "" {
		return w
	}
	if l := label.Of(it); len(l.Lines) > 0 && !nameless(it) {
		return strings.Join(l.Lines, " ")
	}
	return repoName(c.Repo)
}
