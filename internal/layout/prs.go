package layout

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/engine/gates"
	"github.com/topazoo/deckd/internal/engine/github"
	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/render"
)

// prStatus is how MY PRS and a PR's page name a PR's state, the first that applies, with its colour and its place in
// the list: ready first, then what is broken, then what waits on someone else.
func prStatus(p github.PR) (word string, lane face.Lane, rank int) {
	switch {
	case p.State == "MERGED":
		return "MERGED", face.OK, 9
	case p.State == "CLOSED":
		return "CLOSED", face.Quiet, 9
	case p.Draft:
		return "DRAFT", face.Quiet, 8
	case p.Mergeable == "CONFLICTING":
		return "HAS CONFLICTS", face.Stall, 1
	case p.Checks == "fail":
		return "CHECKS FAIL", face.Stall, 1
	case unapplied(p) != "":
		return unapplied(p), face.Quiet, 2
	case p.Ready && p.Checks == "none":
		return "READY, NO CI", face.Decide, 0
	case p.Ready:
		return "READY", face.Decide, 0
	case p.Review == "CHANGES_REQUESTED":
		return "CHANGES ASKED", face.Quiet, 2
	case p.MergeState == "BEHIND":
		return "BEHIND MAIN", face.Quiet, 3
	case p.Checks == "pending":
		return "CHECKS RUNNING", face.Work, 4
	case p.Checks == "none" && !gates.NoCI(&p, p.ReadAt):
		return "NO CHECKS YET", face.Quiet, 5
	case p.Review == "REVIEW_REQUIRED":
		return "AWAITING REVIEW", face.Quiet, 6
	}
	return reason(gates.Preflight(gates.Gate{Kind: gates.Merge}, &p, p.ReadAt).Refusal, p), face.Quiet, 7
}

// unapplied is APPLY FIRST or APPLY FAILED for a PR whose Atlantis plan is not applied yet, else "".
func unapplied(p github.PR) string {
	if w := gates.Preflight(gates.Gate{Kind: gates.Merge}, &p, p.ReadAt).Refusal; w == "APPLY FIRST" || w == "APPLY FAILED" {
		return w
	}
	return ""
}

// plainWords are the gate check's refusals in plain words, as keys and passing words show them.
var plainWords = map[string]string{
	"MERGED": "ALREADY MERGED", "CLOSED": "PR IS CLOSED", "NOT YOURS": "NOT YOUR PR", "NO LOGIN": "NO GITHUB LOGIN",
	"NEW PUSH": "NEW COMMITS",
	"DRAFT":    "STILL A DRAFT", "CONFLICT": "HAS CONFLICTS", "CI FAILS": "CHECKS FAIL", "NO CHECKS": "NO CHECKS YET",
	"CI RUNNING": "CHECKS RUNNING", "BOT: FIX": "BOT WANTS CHANGES", "BOT: READ": "BOT LEFT COMMENTS",
	"BOT: OLD": "BOT NOT RE-RUN", "BEHIND": "BEHIND MAIN", "CHECKING": "GITHUB CHECKING", "STALE": "READING GITHUB",
	"NO PR DATA": "PR NOT READ YET", "NO PLAN": "NO PLAN YET", "PLAN FAILED": "PLAN FAILED", "PLANNING": "STILL PLANNING",
	"APPLYING": "APPLYING NOW", "APPLIED": "ALREADY APPLIED", "PLAN GONE": "PLAN DISCARDED", "BLOCKED": "GITHUB BLOCKS IT",
	"DIRTY": "HAS CONFLICTS", "UNAPPROVED": "NEEDS A REVIEW", "APPLY FIRST": "APPLY FIRST", "APPLY FAILED": "APPLY FAILED",
}

// Plain is a gate refusal in plain words ("BEHIND" -> "BEHIND MAIN"); any other word comes back as it is.
func Plain(word string) string {
	if w, ok := plainWords[word]; ok {
		return w
	}
	return word
}

// reason says in plain words why a merge or an apply cannot run yet, from the gate check's refusal.
func reason(refusal string, p github.PR) string {
	switch {
	case refusal == "":
		return ""
	case refusal == "UNAPPROVED" && p.Review == "CHANGES_REQUESTED":
		return "CHANGES ASKED"
	case strings.HasPrefix(refusal, "LOCKED BY "): // Atlantis's, already in words: LOCKED BY #1157
		return refusal
	}
	if w, ok := plainWords[refusal]; ok {
		return w
	}
	if w := "GITHUB: " + strings.ReplaceAll(refusal, "_", " "); render.Fits(w, 19) {
		return w
	}
	return "GITHUB BLOCKS IT"
}

func prName(p github.PR) string { return strings.ToUpper(ShortRepo(p.Repo)) + " #" + itoa(p.Number) }

// prNameFor is prName as a key with the fit test fits can show it: a long repo loses its last words.
func prNameFor(p github.PR, fits func(string) bool) string {
	return repoNumber(ShortRepo(p.Repo), itoa(p.Number), fits)
}

// prsPage lists your open PRs: ready first, then broken, then waiting on others; newest push first within each.
func prsPage(in Input) [N]Key {
	prs := myPRs(in)
	type row struct {
		p    github.PR
		word string
		lane face.Lane
		rank int
	}
	rows := make([]row, 0, len(prs))
	for _, p := range prs {
		w, l, r := prStatus(p)
		if unapplied(p) != "" && len(plansFor(in, p.Key)) > 0 {
			// A chat offered the apply: the next step is yours, so it sits with the ready ones, but grey. Amber here
			// means ready to merge, as many as the title counts (three amber keys under "2 TO MERGE" read as a miscount); the
			// apply itself is lit on PLANS TO APPLY and on this PR's page.
			l, r = face.Quiet, 0
		}
		rows = append(rows, row{p, w, l, r})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.rank != b.rank {
			return a.rank < b.rank
		}
		if (a.lane == face.Decide) != (b.lane == face.Decide) {
			return a.lane == face.Decide // the amber ones together, as many as the title's TO MERGE
		}
		if !a.p.PushedAt.Equal(b.p.PushedAt) {
			return a.p.PushedAt.After(b.p.PushedAt)
		}
		return a.p.Key < b.p.Key
	})
	items := make([]Key, 0, len(rows))
	for _, r := range rows {
		items = append(items, Key{Face: face.Key{Kind: face.Tile, Icon: "git-pull-request", Name: prNameFor(r.p, render.TileNameFits), State: r.word, Lane: r.lane, Mark: face.MarkPage},
			Tap: &Action{Kind: "view", View: "pr", ID: r.p.Key, Label: "PR " + r.p.Key}, Ident: "prs:" + r.p.Key})
	}
	state := fmt.Sprintf("%d OPEN", len(rows))
	ready := 0
	for _, r := range rows {
		if r.p.Ready {
			ready++
		}
	}
	if s := fmt.Sprintf("%d TO MERGE · %d OPEN", ready, len(rows)); ready > 0 && render.Fits(s, 17) {
		state = s // the home key's number, so the page answers the key that opened it
	}
	if stale, mins := githubStale(in); stale {
		state = fmt.Sprintf("GITHUB %dM OLD", mins)
	}
	if len(items) == 0 {
		items = []Key{flatKey("check-circle", "NO OPEN PRS", "FROM YOUR CHATS", face.OK, "prs:none")}
	}
	return listPage(in, "MY PRS", state, items, nil)
}

// planCounts reads Atlantis's plan summary: "1 to add, 0 to change, 0 to destroy".
var planCounts = regexp.MustCompile(`(\d+) to add, (\d+) to change, (\d+) to destroy`)

// conventional is a conventional-commit prefix: "feat(banking): ".
var conventional = regexp.MustCompile(`^[a-z]+(\([^)]*\))?!?:\s+`)

// fitTitle is a PR title as a flat key can hold it: without its conventional prefix, with later words dropped when
// even three small lines do not hold it.
func fitTitle(t string) string {
	t = strings.TrimSpace(conventional.ReplaceAllString(strings.TrimSpace(t), ""))
	words := strings.Fields(t)
	for n := len(words); n > 0; n-- {
		s := strings.Join(words[:n], " ")
		if n < len(words) {
			s += "…"
		}
		// No quotes: boxes mark the buttons, so a bare title does not read as one, and quotes made it read like a
		// prompt or something said.
		if render.FlatFits(s) {
			return s
		}
	}
	return ""
}

// chatOf is the open chat that names a PR, the most recent first.
func chatOf(in Input, key string) (live.SessionSnap, bool) {
	var best live.SessionSnap
	found := false
	for _, s := range in.Snap.Sessions {
		names := false
		for _, k := range s.PRs {
			names = names || k == key
		}
		for _, g := range s.Gates {
			for _, k := range g.Gate.Keys() {
				names = names || k == key
			}
		}
		if names && (!found || s.Since.After(best.Since)) {
			best, found = s, true
		}
	}
	return best, found
}

// itsChatKey brings forward the chat a PR or plan came from.
func itsChatKey(in Input, key, what string) Key {
	s, ok := chatOf(in, key)
	if !ok || s.Tty == "" {
		return flatKey("chat-circle", "NO CHAT OPEN", "FOR THIS "+what, face.Quiet, "chatof:none:"+key)
	}
	k := tabKey(in, s, DisplayName(s))
	// Grey on a PR or plan page, whatever the chat is doing: the page's one lit key is its merge or apply. The bubble
	// still says what the chat is doing (an idle bubble for a chat that waits on you misled).
	k.Face.Icon = bubbleFor(k.Face.Lane)
	k.Face.State, k.Face.Lane = "OPEN CHAT", face.Quiet
	k.Ident = "chatof:" + key + ":" + s.ID
	return k
}

// mergeGate is the merge a PR page's hold runs: the merge line a chat offered for this PR, which keeps its own method
// and pinned head, or else a plain merge of the head the page shows, by the configured method.
func mergeGate(in Input, p github.PR) gates.Gate {
	for _, s := range in.Snap.Sessions {
		for _, g := range s.Gates {
			if g.Gate.Kind == gates.Merge && g.Gate.Key() == p.Key {
				return g.Gate
			}
		}
	}
	method := "squash"
	if in.Cfg != nil && in.Cfg.MergeMethod != "" {
		method = in.Cfg.MergeMethod
	}
	return gates.Gate{Kind: gates.Merge, Number: p.Number, Repo: p.Repo, Method: method,
		Cmd: fmt.Sprintf("gh pr merge %d --repo %s --%s", p.Number, p.Repo, method)}
}

// prPage is one PR: what it is, where it came from, its checks, review and branch, and the merge on a hold.
func prPage(in Input) [N]Key {
	p, ok := in.Snap.PRs[in.View.ID]
	if !ok || !gates.Mine(p.Author) {
		return listPage(in, "PR", "NOT FOUND", []Key{flatKey("", "THIS PR IS NOT IN ANY OPEN CHAT", "", face.Quiet, "pr:gone")}, nil)
	}
	word, _, _ := prStatus(p)
	var k [N]Key
	for i := range k {
		k[i] = blank()
	}
	k[0], k[1] = backKey(), titleKey(prNameFor(p, render.FlatFits), word)
	k[2] = Key{Face: face.Key{Kind: face.Flat, Name: fitTitle(p.Title)}, Ident: "pr:title:" + p.Key}
	if config.WebURL(p.URL) {
		k[3] = urlKey("github-logo", "OPEN ON GITHUB", "", p.URL, "pr:open:"+p.Key)
		k[5] = checksKey(p)
		if github.Bot != "" {
			k[8] = botKey(p)
		}
	}
	k[4] = itsChatKey(in, p.Key, "PR")
	k[6] = reviewKey(p)
	k[7] = branchKey(p)
	k[11] = planLinkKey(in, p)
	k[12] = mergeKey(in, p)
	return k
}

// plansFor are the applies the chats offered for one PR.
func plansFor(in Input, key string) []plan {
	var out []plan
	for _, x := range plansOf(in) {
		if x.g.Gate.Key() == key {
			out = append(out, x)
		}
	}
	return out
}

// planLinkKey sits beside the merge key of a PR a chat offered an apply for: Atlantis applies before the merge, so
// the way on is the plan page. Blank when no chat offered one.
func planLinkKey(in Input, p github.PR) Key {
	ps := plansFor(in, p.Key)
	switch len(ps) {
	case 0:
		return blank()
	case 1:
		g := ps[0].g.Gate
		return Key{Face: face.Key{Kind: face.Tile, Icon: "stack", Name: "PLAN TO APPLY", State: fitWords(19, planProject(g)), Lane: face.Decide, Mark: face.MarkPage},
			Tap: &Action{Kind: "view", View: "plan", ID: g.Cmd, Label: "plan " + g.Key()}, Ident: "pr:plan:" + g.Cmd}
	}
	return Key{Face: face.Key{Kind: face.Tile, Icon: "stack", Name: "PLANS TO APPLY", State: fmt.Sprintf("%d OFFERED", len(ps)), Lane: face.Decide, Mark: face.MarkPage},
		Tap: &Action{Kind: "view", View: "plans", Label: "plans to apply"}, Ident: "pr:plans:" + p.Key}
}

func checksKey(p github.PR) Key {
	k := Key{Ident: "pr:checks:" + p.Key, Tap: &Action{Kind: "url", URL: p.URL + "/checks", Label: "checks of " + p.Key}}
	f := face.Key{Kind: face.Tile, Name: "CHECKS", Mark: face.MarkOut}
	switch p.Checks {
	case "pass":
		f.Icon, f.State, f.Lane = "check-circle", "ALL PASS", face.OK
	case "fail":
		f.Icon, f.Lane = "x-circle", face.Stall
		f.State = fmt.Sprintf("%d FAILING", max(1, len(p.Failing)))
		if len(p.Failing) == 1 && render.Fits(p.Failing[0]+" FAILS", 19) {
			f.State = p.Failing[0] + " FAILS"
		}
	case "pending":
		f.Icon, f.State, f.Lane = "circle-notch", "RUNNING", face.Work
		if p.Pending > 0 {
			f.State = fmt.Sprintf("%d RUNNING", p.Pending)
		}
	default:
		return flatKey("circle-notch", "CHECKS", "NONE RAN", face.Quiet, "pr:checks:"+p.Key)
	}
	k.Face = f
	return k
}

func reviewKey(p github.PR) Key {
	switch p.Review {
	case "APPROVED":
		return flatKey("users", "REVIEW", "APPROVED", face.OK, "pr:review:"+p.Key)
	case "CHANGES_REQUESTED":
		return flatKey("users", "REVIEW", "CHANGES ASKED", face.Stall, "pr:review:"+p.Key)
	case "REVIEW_REQUIRED":
		return flatKey("users", "REVIEW", "NEEDED", face.Quiet, "pr:review:"+p.Key)
	}
	return flatKey("users", "REVIEW", "NOT REQUIRED", face.Quiet, "pr:review:"+p.Key)
}

// botKey is the review bot's verdict since the last push; a press opens the PR, where its comments are.
func botKey(p github.PR) Key {
	f := face.Key{Kind: face.Tile, Icon: "robot", Name: "REVIEW BOT", Mark: face.MarkOut, Lane: face.Quiet}
	switch p.Bot {
	case "approved":
		f.State, f.Lane = "APPROVED", face.OK
	case "changes":
		f.State, f.Lane = "WANTS CHANGES", face.Stall
	case "comment":
		f.State, f.Lane = "LEFT COMMENTS", face.Stall
	case "stale":
		f.State = "NOT RE-RUN YET"
	default:
		f.State = "NO REVIEW YET"
	}
	return Key{Face: f, Tap: &Action{Kind: "url", URL: p.URL, Label: "review bot on " + p.Key}, Ident: "pr:bot:" + p.Key}
}

func branchKey(p github.PR) Key {
	id := "pr:branch:" + p.Key
	switch {
	case p.Mergeable == "CONFLICTING":
		return flatKey("git-branch", "BRANCH", "HAS CONFLICTS", face.Stall, id)
	case p.MergeState == "BEHIND":
		return flatKey("git-branch", "BRANCH", "BEHIND "+strings.ToUpper(firstNonEmpty(p.Base, "MAIN")), face.Quiet, id)
	case p.MergeState == "UNKNOWN" || p.Mergeable == "UNKNOWN":
		return flatKey("git-branch", "BRANCH", "GITHUB CHECKING", face.Quiet, id)
	}
	return flatKey("git-branch", "BRANCH", "UP TO DATE", face.OK, id)
}

// mergeState is the merge key's last line: how it merges, and NO CI when no checks ran, said on the key that merges.
func mergeState(g gates.Gate, p github.PR) string {
	m := strings.ToUpper(g.Method)
	switch {
	case !gates.NoCI(&p, p.ReadAt):
		return m
	case m == "":
		return "NO CI"
	}
	return m + ", NO CI"
}

// mergeKey is the PR page's one key that changes something: HOLD TO MERGE while every check passes, or why not yet.
func mergeKey(in Input, p github.PR) Key {
	s, o, ok := chatOffer(in, func(g live.GateSnap) bool { return g.Gate.Kind == gates.Merge && g.Gate.Key() == p.Key })
	return mergeKeyFrom(in, p, s, o, ok)
}

// mergeKeyFrom is mergeKey for the merge chat s asked for (its offer o) when asked, the PR page's chat or a COMMANDS
// key's. With running in chats on, the hold types the merge into that chat after the deck's checks, so the chat sees it
// done; while the chat is busy the key says so and waits (inChat).
func mergeKeyFrom(in Input, p github.PR, s live.SessionSnap, o live.GateSnap, asked bool) Key {
	id := "pr:merge:" + p.Key
	g := mergeGate(in, p)
	if asked {
		g = o.Gate
	}
	if !GateOn(in.Cfg, g) {
		return flatKey("git-merge", "MERGING IS OFF", "TURN ON IN SETTINGS", face.Quiet, id)
	}
	if stale, mins := githubStale(in); stale {
		return flatKey("git-merge", "CAN'T MERGE YET", fmt.Sprintf("GITHUB %dM OLD", mins), face.Quiet, id)
	}
	if p.State == "MERGED" {
		return flatKey("check-circle", "MERGED", "", face.OK, id)
	}
	if r := gates.Preflight(g, &p, p.ReadAt).Refusal; r != "" {
		return Key{Face: face.Key{Kind: face.Flat, Name: "CAN'T MERGE YET", Lines: nil, State: reason(r, p), Lane: face.Quiet, Icon: "git-merge"}, Ident: id}
	}
	k := Key{
		Face: face.Key{Kind: face.Tile, Icon: "git-merge", Lines: []string{"HOLD 1 SECOND", "TO MERGE"}, State: mergeState(g, p),
			Lane: face.Decide, Subject: prName(p)},
		Tap:    &Action{Kind: "say", Lines: []string{"HOLD FOR", "1 SECOND", "TO MERGE"}},
		Hold:   &Action{Kind: "gate", Gate: &g, Heads: map[string]string{p.Key: p.HeadOid}, Label: "merge " + p.Key},
		HoldMs: int(GateHold.Milliseconds()),
		Ident:  id + ":" + p.HeadOid,
	}
	if asked {
		switch hold, why := inChat(in, s, o, g, gateLine(g, &p), k.Hold.Heads, "merge "+p.Key); {
		case why == "CHAT IS BUSY":
			return Key{Face: face.Key{Kind: face.Flat, Name: "CAN'T MERGE YET", State: why, Lane: face.Quiet, Icon: "git-merge"}, Ident: id}
		case hold != nil:
			k.Hold, k.Face.HoldWord = hold, "MERGE IN CHAT"
			k.Face.Lines = []string{"HOLD 1 SECOND", "TO MERGE IN CHAT"}
			k.Ident += ":chat:" + s.ID
		}
	}
	return k
}

// chatOffer is the first chat whose last reply still asks for an offer match accepts, and that offer.
func chatOffer(in Input, match func(live.GateSnap) bool) (live.SessionSnap, live.GateSnap, bool) {
	for _, s := range in.Snap.Sessions {
		for _, g := range s.Gates {
			if !moot(g) && match(g) {
				return s, g, true
			}
		}
	}
	return live.SessionSnap{}, live.GateSnap{}, false
}

// plansPage lists the Atlantis applies chats offered whose PRs are still open, newest first.
func plansPage(in Input) [N]Key {
	ps := plansOf(in)
	items := make([]Key, 0, len(ps))
	for _, pl := range ps {
		c := displayCheck(pl.g)
		state, lane := "READY", face.Decide
		if c.Refusal != "" {
			state, lane = reason(c.Refusal, prOf(pl.g)), face.Quiet
			if c.Refusal == "PLAN FAILED" || strings.HasPrefix(c.Refusal, "LOCKED BY") {
				lane = face.Stall
			}
		}
		items = append(items, Key{Face: face.Key{Kind: face.Tile, Icon: "stack", Name: planWhere(pl.g.Gate), State: state, Lane: lane, Mark: face.MarkPage},
			Tap: &Action{Kind: "view", View: "plan", ID: pl.g.Gate.Cmd, Label: "plan " + pl.g.Gate.Key()}, Ident: "plans:" + pl.g.Gate.Cmd})
	}
	if len(items) == 0 {
		items = []Key{flatKey("check-circle", "NO PLANS", "WAITING TO APPLY", face.OK, "plans:none")}
	}
	return listPage(in, "PLANS TO APPLY", fmt.Sprintf("%d OPEN", len(ps)), items, nil)
}

func prOf(g live.GateSnap) github.PR {
	if len(g.PRs) > 0 && g.PRs[0] != nil {
		return *g.PRs[0]
	}
	return github.PR{}
}

// planPage is one apply: what it changes, its PR, its chat, and the apply on a hold.
func planPage(in Input) [N]Key {
	var pl *plan
	for _, x := range plansOf(in) {
		if x.g.Gate.Cmd == in.View.ID {
			x := x
			pl = &x
		}
	}
	if pl == nil {
		return listPage(in, "PLAN", "NOT FOUND", []Key{flatKey("", "THIS PLAN IS NO LONGER OFFERED", "", face.Quiet, "plan:gone")}, nil)
	}
	g, p := pl.g.Gate, prOf(pl.g)
	var k [N]Key
	for i := range k {
		k[i] = blank()
	}
	k[0], k[1] = backKey(), titleKey("APPLY", fitWords(19, planWhere(g), planProject(g)))
	k[2] = Key{Face: face.Key{Kind: face.Flat, Name: fitTitle(p.Title)}, Ident: "plan:title:" + g.Cmd}
	if config.WebURL(p.URL) {
		k[3] = urlKey("github-logo", "OPEN ON GITHUB", prNameFor(p, stateFits), p.URL, "plan:open:"+g.Cmd)
	}
	k[4] = itsChatKey(in, g.Key(), "PLAN")
	k[5] = planKey(p, g)
	k[6] = reviewKey(p)
	k[12] = applyKey(in, pl.g, pl.s)
	return k
}

// planKey says what the plan would change, as Atlantis reported it, with all three counts so a zero destroy shows
// too, and opens the plan itself when Atlantis's plan comment was read. Before a prod apply, readers wanted
// the change and destroy counts and a way to read the plan from the page that applies it.
func planKey(p github.PR, g gates.Gate) Key {
	id := "plan:changes:" + g.Cmd
	var f face.Key
	switch ap, ok := planProjectOf(p, g); {
	case p.Atlantis == nil:
		f = face.Key{Kind: face.Flat, Icon: "stack", Name: "PLAN", State: "NOT READ YET", Lane: face.Quiet}
	case !ok:
		f = face.Key{Kind: face.Flat, Icon: "stack", Name: "PLAN", State: "NO PLAN YET", Lane: face.Quiet}
	case ap.Plan == "failed" && p.Atlantis.LockWord() != "":
		f = face.Key{Kind: face.Flat, Icon: "lock-key", Name: "PLAN", State: p.Atlantis.LockWord(), Lane: face.Stall}
	case ap.Plan == "failed":
		f = face.Key{Kind: face.Flat, Icon: "x-circle", Name: "PLAN", State: "FAILED", Lane: face.Stall}
	case ap.Plan == "planning":
		f = face.Key{Kind: face.Flat, Icon: "circle-notch", Name: "PLAN", State: "RUNNING", Lane: face.Work}
	case !ap.Changes:
		f = face.Key{Kind: face.Flat, Icon: "check-circle", Name: "PLAN", State: "NO CHANGES", Lane: face.OK}
	default:
		f = face.Key{Kind: face.Flat, Icon: "stack", Name: "PLAN", State: "HAS CHANGES", Lane: face.Quiet}
		if m := planCounts.FindStringSubmatch(ap.Plan); m != nil {
			f = face.Key{Kind: face.Flat, Lines: []string{m[1] + " TO ADD", m[2] + " TO CHANGE"}, State: m[3] + " TO DESTROY", Lane: face.Quiet}
			if m[3] != "0" {
				f.Lane = face.Notice // a destroy: red, worth seeing before the hold
			}
		}
	}
	k := Key{Face: f, Ident: id}
	if p.Atlantis != nil && config.WebURL(p.Atlantis.PlanURL) {
		k.Face.Kind, k.Face.Mark = face.Tile, face.MarkOut
		if k.Face.Lines != nil {
			k.Face.Icon = "stack"
		}
		k.Tap = &Action{Kind: "url", URL: p.Atlantis.PlanURL, Label: "the plan for " + prName(p)}
	}
	if u := lockerURL(p); u != "" { // the PR holding the lock, where it can be applied or let go
		k.Face.Kind, k.Face.Mark = face.Tile, face.MarkOut
		k.Tap = &Action{Kind: "url", URL: u, Label: "the PR holding the lock"}
	}
	return k
}

// lockerURL is the page of the one PR whose lock stopped p's plan; "" when none did, or several.
func lockerURL(p github.PR) string {
	if p.Atlantis == nil || len(p.Atlantis.LockedBy) != 1 {
		return ""
	}
	i := strings.LastIndex(p.URL, "/pull/")
	if i < 0 {
		return ""
	}
	u := p.URL[:i] + "/pull/" + strconv.Itoa(p.Atlantis.LockedBy[0])
	if !config.WebURL(u) {
		return ""
	}
	return u
}

// planProjectOf is the project of the PR's Atlantis plan that the apply names.
func planProjectOf(p github.PR, g gates.Gate) (github.AtlantisProject, bool) {
	if p.Atlantis == nil {
		return github.AtlantisProject{}, false
	}
	for _, ap := range p.Atlantis.Projects {
		if (g.Project != "" && ap.Dir != g.Project) || (g.Dir != "" && ap.Dir != g.Dir) || (g.Workspace != "" && ap.Workspace != g.Workspace) {
			continue
		}
		return ap, true
	}
	return github.AtlantisProject{}, false
}

// applyKey is the plan page's one key that changes something: HOLD TO APPLY, or why not yet.
func applyKey(in Input, g live.GateSnap, s live.SessionSnap) Key {
	id := "plan:apply:" + g.Gate.Cmd
	if !GateOn(in.Cfg, g.Gate) {
		return flatKey("stack", "APPLYING IS OFF", "TURN ON IN SETTINGS", face.Quiet, id)
	}
	if stale, mins := githubStale(in); stale {
		return flatKey("stack", "CAN'T APPLY YET", fmt.Sprintf("GITHUB %dM OLD", mins), face.Quiet, id)
	}
	if c := displayCheck(g); c.Refusal != "" {
		return flatKey("stack", "CAN'T APPLY YET", reason(c.Refusal, prOf(g)), face.Quiet, id)
	}
	gate := g.Gate
	k := Key{
		Face: face.Key{Kind: face.Tile, Icon: "stack", Lines: []string{"HOLD 1 SECOND", "TO APPLY"}, State: fitWords(19, planProject(gate), planWhere(gate)), Lane: face.Decide,
			Subject: fitWords(19, planWhere(gate), planProject(gate))},
		Tap:    &Action{Kind: "say", Lines: []string{"HOLD FOR", "1 SECOND", "TO APPLY"}},
		Hold:   &Action{Kind: "gate", Gate: &gate, Heads: g.Heads, Label: "apply " + planWhere(gate)},
		HoldMs: int(GateHold.Milliseconds()),
		Ident:  id,
	}
	// Every apply is one a chat asked for (plansOf): with running in chats on, it is typed into that chat, as a merge is.
	p := prOf(g)
	switch hold, why := inChat(in, s, g, gate, gateLine(gate, &p), g.Heads, "apply "+planWhere(gate)); {
	case why == "CHAT IS BUSY":
		return flatKey("stack", "CAN'T APPLY YET", why, face.Quiet, id)
	case hold != nil:
		k.Hold, k.Face.HoldWord = hold, "APPLY IN CHAT"
		k.Face.Lines = []string{"HOLD 1 SECOND", "TO APPLY IN CHAT"}
		k.Ident += ":chat:" + s.ID
	}
	return k
}

// commandsPage lists the commands chats left for you to run, newest first; opened from a chat's key, only that chat's,
// with a key to the chat. A tap copies the command with "! " in front and brings its chat forward, to paste it
// yourself. A hold runs it: any command but a merge or an apply is typed into its chat, which runs it in its own shell
// and sees the result; a merge or an apply holds as its PR or plan page does, with the same checks, and a chain of them
// is checked step by step before it goes into its chat (chainKeyHold).
func commandsPage(in Input) [N]Key {
	cs := commandsOf(in)
	if in.View.ID != "" {
		var mine []command
		for _, c := range cs {
			if c.s.ID == in.View.ID {
				mine = append(mine, c)
			}
		}
		cs = mine
	}
	names := map[string]string{}
	var ss []live.SessionSnap
	for _, c := range cs {
		if _, ok := names[c.s.ID]; !ok {
			names[c.s.ID] = ""
			ss = append(ss, c.s)
		}
	}
	for id, n := range distinctNames(ss) {
		names[id] = n
	}
	items := make([]Key, 0, len(cs))
	for _, c := range cs {
		if c.g.Gate.Kind == gates.Deploy { // a run that waits for your approval: a tap opens it, a hold approves it
			items = append(items, approveKeys(in, c, names[c.s.ID])...)
			continue
		}
		verb := firstNonEmpty(c.g.Offer.Verb, "RUN") // MERGE, APPLY, APPROVE, RUN, RELEASE, SIGN IN
		f := face.Key{Kind: face.Tile, Icon: "copy", Name: verb + " " + strings.ToUpper(commandObject(c.g)), State: strings.ToUpper(names[c.s.ID]), Lane: face.Decide, Mark: face.MarkOut}
		if !render.Fits(f.State, 19) { // its first words, so three chats' commands still say whose they are
			f.State = firstNonEmpty(leadingWords(f.State, 19), "FROM A CHAT")
		}
		k := Key{Face: f, Ident: "cmd:" + c.s.ID + ":" + c.g.Gate.Cmd}
		if c.s.Tty != "" {
			k.Tap = &Action{Kind: "handoff", Text: "! " + c.g.Gate.Cmd, Tty: c.s.Tty, Session: c.s.ID, Label: "hand off: " + verb}
		} else {
			k.Tap = &Action{Kind: "copy", Text: c.g.Gate.Cmd, Label: "copy: " + verb}
			k.Face.State = "COPIES IT"
		}
		k.Hold, k.HoldMs, k.Face.HoldWord, k.NoHold = commandKeyHold(in, c, names[c.s.ID])
		items = append(items, k)
	}
	var fixed *Key
	state := "TAP: COPY, GO TO CHAT"
	if in.Cfg.GateOn("run") {
		state = "TAP: COPY. HOLD: RUN"
	}
	if in.View.ID != "" {
		for _, s := range in.Snap.Sessions {
			if s.ID == in.View.ID && s.Tty != "" {
				k := tabKey(in, s, DisplayName(s))
				k.Face.Icon = bubbleFor(k.Face.Lane)
				k.Face.State, k.Face.Lane = "OPEN CHAT", face.Quiet
				k.Ident = "cmdchat:" + s.ID
				fixed = &k
			}
		}
	}
	if len(items) == 0 {
		items = []Key{flatKey("check-circle", "NO COMMANDS", "WAITING ON YOU", face.OK, "cmd:none")}
	}
	return listPage(in, "COMMANDS", state, items, fixed)
}

// commandObject is what a command acts on, in a word or two: the PR it merges or approves (every PR of a chain), the
// plan it applies, the workflow it runs, the release it creates, the script it runs, or for any other command its
// first words.
func commandObject(g live.GateSnap) string {
	o := g.Offer
	ref := strings.TrimSpace(o.Ref)
	switch {
	case g.Gate.Kind == gates.Batch: // the offer names its first PR only, and the hold runs them all
		return chainObject(g)
	case o.Kind == "merge" && ref != "": // named as on MY PRS: "PHP SDK #10"
		return strings.TrimSpace(ShortRepo(firstNonEmpty(g.Gate.Repo, o.Repo)) + " #" + ref)
	case o.Kind == "apply":
		return firstNonEmpty(planWhere(g.Gate), "PLAN")
	case o.Kind == "sso": // the profile names an account and a role, too long for a key; the chat has the rest
		return "AWS"
	case o.Kind == "command":
		return commandWords(g.Gate.Cmd)
	case o.Kind == "approve" && ref != "": // only gh pr review reads as an approval: say it is a PR ("#77 of what?")
		return strings.TrimSpace(ShortRepo(o.Repo) + " PR #" + ref)
	case ref != "":
		ref = lastSeg(ref)
		for _, ext := range []string{".yml", ".yaml", ".sh"} {
			ref = strings.TrimSuffix(ref, ext)
		}
		return strings.NewReplacer("-", " ", "_", " ").Replace(ref)
	}
	f := strings.Fields(g.Gate.Cmd)
	if len(f) > 1 {
		return f[0] + " " + f[1]
	}
	return firstNonEmpty(g.Gate.Cmd, "command")
}

// chainObject names every PR of a chain as one phrase, WIDGETS #11 AND #12, with the repo while they share one and the
// key's name has room for it, and a count past three or when the numbers alone do not fit (4 PRS).
func chainObject(g live.GateSnap) string {
	verb := firstNonEmpty(g.Offer.Verb, "RUN")
	repo, nums := "", make([]string, 0, len(g.Gate.Steps))
	for i, s := range g.Gate.Steps {
		if i == 0 {
			repo = s.Repo
		} else if s.Repo != repo {
			repo = ""
		}
		nums = append(nums, "#"+strconv.Itoa(s.Number))
	}
	count := strconv.Itoa(len(nums)) + " PRS"
	if len(nums) < 2 || len(nums) > 3 {
		return count
	}
	obj := strings.Join(nums[:len(nums)-1], ", ") + " AND " + nums[len(nums)-1]
	if r := ShortRepo(repo); r != "" && render.TileNameFits(verb+" "+r+" "+obj) {
		return r + " " + obj
	}
	if render.TileNameFits(verb + " " + obj) {
		return obj
	}
	return count
}

// leadingWords is as many of s's first words as fit one line at px, or "" when not even the first does.
func leadingWords(s string, px float64) string {
	words := strings.Fields(s)
	for n := len(words); n > 0; n-- {
		if t := strings.Join(words[:n], " "); render.Fits(t, px) {
			return t
		}
	}
	return ""
}

// runsAFile are the programs whose first argument is the thing they run: a key names the script, not "BASH".
var runsAFile = map[string]bool{"bash": true, "sh": true, "zsh": true, "fish": true, "python": true, "python3": true,
	"node": true, "ruby": true, "perl": true, "deno": true, "bun": true, "tsx": true}

// shellWords start a shell construct, not a program: a loop or a test has no name short enough for a key.
var shellWords = map[string]bool{"for": true, "while": true, "until": true, "if": true, "case": true, "{": true, "[": true, "[[": true}

// commandWords names a command a chat left, in a few words for its key: the script a shell or language runs
// ("PUBLISH PR GUIDES"), the file that open opens ("OPEN GALLERY"), or the program and its first plain words, up to
// 16 letters ("NPM LOGIN", "GH RUN RERUN"). COMMAND when nothing short says it (a shell loop). The key's tap copies
// the whole command, so the name only has to tell one command from another.
func commandWords(cmd string) string {
	f := strings.Fields(strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(cmd), "("), ")"))
	if len(f) >= 3 && f[0] == "cd" && (f[2] == "&&" || f[2] == ";") { // cd somewhere && the command
		f = f[3:]
	}
	for len(f) > 0 && isAssignment(f[0]) { // NAME=value before the program
		f = f[1:]
	}
	if len(f) == 0 || shellWords[f[0]] {
		return "COMMAND"
	}
	prog := f[0]
	if isFileArg(prog) {
		return fileWords(prog)
	}
	name := lastSeg(prog)
	if runsAFile[name] || name == "open" {
		for _, a := range f[1:] {
			if strings.HasPrefix(a, "-") {
				continue
			}
			if isFileArg(a) {
				if name == "open" {
					return "OPEN " + fileWords(a)
				}
				return fileWords(a)
			}
			break
		}
	}
	out := strings.ToUpper(name)
	for i, a := range f[1:] {
		w := strings.ToUpper(strings.ReplaceAll(a, "-", " "))
		if i == 2 || !plainWord(a) || len(out)+1+len(w) > 16 {
			break
		}
		out += " " + w
	}
	return out
}

// isAssignment says whether a word sets a variable for the command: NAME=value.
func isAssignment(w string) bool {
	name, _, ok := strings.Cut(w, "=")
	if !ok || name == "" {
		return false
	}
	for i, c := range name {
		if !(c == '_' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || i > 0 && c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

// isFileArg says whether a word names a file: a path, or a name with an extension (deploy.sh).
func isFileArg(w string) bool {
	if strings.ContainsRune(w, '/') || strings.HasPrefix(w, "~") || strings.HasPrefix(w, ".") {
		return true
	}
	_, ext, ok := strings.Cut(w, ".")
	return ok && ext != "" && plainWord(ext)
}

// fileWords is a file's name as words, without its folder or extension: "publish_pr_guides.sh" is PUBLISH PR GUIDES.
func fileWords(p string) string {
	b := lastSeg(p)
	if i := strings.LastIndex(b, "."); i > 0 {
		b = b[:i]
	}
	return strings.ToUpper(strings.Join(strings.Fields(strings.NewReplacer("-", " ", "_", " ", ".", " ").Replace(b)), " "))
}

// plainWord says whether a word is a plain subcommand: lower-case letters, digits and hyphens, starting with a letter.
func plainWord(w string) bool {
	if w == "" || w[0] < 'a' || w[0] > 'z' {
		return false
	}
	for _, c := range w {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}

// NotDone words a hold whose merge or apply did not go ahead: NOT MERGED or NOT APPLIED, with the reason to go under
// it (BEHIND MAIN). ok is false when the word is not a refusal: CHECK PR (the merge may have gone through).
func NotDone(g *gates.Gate, word string) (head, why string, ok bool) {
	if g == nil || word == "" || word == "CHECK PR" {
		return "", "", false
	}
	why, head = word, "NOT MERGED"
	if why == "FAILED" {
		why = "SEE DECK LOG" // the receipt keeps what gh said
	}
	if g.Kind == gates.Apply {
		head = "NOT APPLIED"
	}
	return head, why, true
}
