package layout

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/engine/gates"
	"github.com/topazoo/deckd/internal/engine/github"
	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/engine/model"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/render"
)

func keyOf(keys [N]Key, ident string) (Key, bool) {
	for _, k := range keys {
		if k.Ident == ident || strings.HasPrefix(k.Ident, ident+":") {
			return k, true
		}
	}
	return Key{}, false
}

// ready is a chat Claude Code says is idle at its prompt, on a Claude Code the deck's keys were tried on.
func ready(s live.SessionSnap) live.SessionSnap {
	s.Status, s.Version = "idle", "2.1.339"
	return s
}

// runOn is the test input with "run" in the settings' gates, and merge too.
func runOn(t *testing.T, s live.Snapshot) Input {
	x := inp(t, s, NewMemory())
	x.Cfg = testCfg(t, config.Config{Gates: []string{"merge", "run"}})
	return x
}

// A hold runs a command in its chat only while the chat can take the keys: a tab, idle at its prompt, a Claude Code
// the keys were tried on, and one line of at most MaxRunLen bytes with nothing a terminal reads as a key.
func TestRunRefusal(t *testing.T) {
	ok := ready(chat("aa01", "docs", "decide", "RUN", time.Minute))
	cases := []struct {
		mut  func(*live.SessionSnap)
		cmd  string
		want string
	}{
		{nil, "npm login", ""},
		{func(s *live.SessionSnap) { s.Version = "2.1.333" }, "npm login", ""},
		{func(s *live.SessionSnap) { s.Version = "2.2.0" }, "npm login", ""},
		{func(s *live.SessionSnap) { s.Version = "2.1.341-beta.1" }, "npm login", ""},
		{func(s *live.SessionSnap) { s.Version = "2.1.332" }, "npm login", "UPDATE CLAUDE"},
		{func(s *live.SessionSnap) { s.Version = "" }, "npm login", "UPDATE CLAUDE"},
		{func(s *live.SessionSnap) { s.Version = "next" }, "npm login", "UPDATE CLAUDE"},
		{func(s *live.SessionSnap) { s.Status = "busy" }, "npm login", "CHAT IS BUSY"},
		{func(s *live.SessionSnap) { s.Status = "waiting" }, "npm login", "CHAT IS ASKING"},
		{func(s *live.SessionSnap) { s.Status = "shell" }, "npm login", "CHAT IS BUSY"},
		// Only background shells still running after the turn: the prompt takes keys as when idle.
		{func(s *live.SessionSnap) { s.Status, s.AtPrompt = "shell", true }, "npm login", ""},
		{func(s *live.SessionSnap) { s.Status, s.BangRun = "shell", true }, "npm login", "COMMAND RUNNING"},
		{func(s *live.SessionSnap) { s.Status, s.AtPrompt = "shell", true; s.Tty = "" }, "npm login", "NO TAB"},
		{func(s *live.SessionSnap) { s.Status, s.AtPrompt = "shell", true; s.Version = "2.1.300" }, "npm login", "UPDATE CLAUDE"},
		{func(s *live.SessionSnap) { s.Status = "" }, "npm login", "CHAT IS BUSY"},
		{func(s *live.SessionSnap) { s.Tty = "" }, "npm login", "NO TAB"},
		{nil, "", "NO COMMAND"},
		{nil, "   ", "NO COMMAND"},
		{nil, "echo a\necho b", "SEVERAL LINES"},
		{nil, "echo a\rb", "SEVERAL LINES"},
		{nil, "echo a\tb", "ODD CHARACTERS"},
		{nil, "echo a\x1b[201~; echo b", "ODD CHARACTERS"},
		{nil, "echo a\x7f", "ODD CHARACTERS"},
		{nil, "echo a b", "ODD CHARACTERS"},
		{nil, "echo a\xffb", "ODD CHARACTERS"},
		{nil, "echo " + strings.Repeat("x", MaxRunLen-5), ""},
		{nil, "echo " + strings.Repeat("x", MaxRunLen-4), "TOO LONG"},
	}
	for _, c := range cases {
		s := ok
		if c.mut != nil {
			c.mut(&s)
		}
		if got := RunRefusal(s, c.cmd); got != c.want {
			t.Errorf("status %q version %q tty %q cmd %.30q: %q, want %q", s.Status, s.Version, s.Tty, c.cmd, got, c.want)
		}
	}
}

// A chat that waits only for you to run the one command it left you runs it on a hold of its key, there on home. The
// tap still brings the chat forward; the hold face says what the hold does; the key's ident names the command, so a
// new command under the finger cancels the hold.
func TestAChatStalledOnACommandRunsItOnAHold(t *testing.T) {
	const cmd = "gh workflow run deploy.yml -R acme/widgets"
	s := ready(withGate(chat("aa01", "docs refresh", "decide", "RUN", time.Minute), cmd, nil))
	k, found := keyOf(Layout(runOn(t, snapOf(s))), "chat:aa01")
	if !found || k.Hold == nil || k.Hold.Kind != "runInChat" || k.Hold.Text != cmd || k.Hold.Session != "aa01" || k.Hold.Tty != "ttys001" {
		t.Fatalf("found %v, hold %+v", found, k.Hold)
	}
	if k.Face.HoldWord != "RUN IT" || k.HoldMs != int(DoHold.Milliseconds()) || k.Tap == nil || k.Tap.Kind != "raise" || k.Ident != "chat:aa01:run:"+cmd {
		t.Fatalf("face %+v, tap %+v, ident %q", k.Face, k.Tap, k.Ident)
	}
	// While the chat cannot take the keys, its key has no hold and held says why: RUN? over a hold that set the chat
	// aside read as a hold that does not work. A chat with no tab has no key on home.
	for _, c := range []struct {
		mut func(*live.SessionSnap)
		why string
	}{
		{func(s *live.SessionSnap) { s.Status = "busy" }, "CHAT IS BUSY"},
		{func(s *live.SessionSnap) { s.Status = "waiting" }, "CHAT IS ASKING"},
		{func(s *live.SessionSnap) { s.Status, s.BangRun = "shell", true }, "COMMAND RUNNING"},
		{func(s *live.SessionSnap) { s.Version = "2.1.300" }, "UPDATE CLAUDE"},
		{func(s *live.SessionSnap) { s.Tty = "" }, ""},
	} {
		x := s
		c.mut(&x)
		k, found := keyOf(Layout(runOn(t, snapOf(x))), "chat:aa01")
		switch {
		case c.why == "" && found:
			t.Errorf("no tab: a key %+v", k.Face)
		case c.why != "" && (k.Hold != nil || k.NoHold == nil || *k.NoHold != Refusal{Word: "CAN'T RUN", Why: c.why}):
			t.Errorf("status %q version %q: hold %+v no hold %+v, want %s", x.Status, x.Version, k.Hold, k.NoHold, c.why)
		}
	}
	// A chat that asks to merge keeps its own path: its tap opens the PR's page, where the hold merges with checks.
	p := pr("acme/widgets#11")
	m := ready(withGate(chat("bb02", "release", "decide", "MERGE", time.Minute), "gh pr merge 11 -R acme/widgets --squash", &p))
	snap := snapOf(m)
	snap.PRs[p.Key] = p
	if k, _ := keyOf(Layout(runOn(t, snap)), "chat:bb02"); k.Hold == nil || k.Hold.Kind != "later" || k.Tap == nil || k.Tap.View != "pr" {
		t.Fatalf("merge chat: tap %+v hold %+v", k.Tap, k.Hold)
	}
}

// A chat that left several commands opens its own COMMANDS page on a tap, as a chat that asks to merge opens its PR's
// page: each command there runs on its own hold, and OPEN CHAT goes to the chat. Other chats' commands are not on it.
func TestAChatWithSeveralCommandsOpensItsCommands(t *testing.T) {
	a := ready(withGate(withGate(chat("aa01", "docs refresh", "decide", "RUN +1", time.Minute), "npm login", nil),
		"gh workflow run deploy.yml -R acme/widgets", nil))
	b := ready(withGate(chat("bb02", "infra", "decide", "RUN", 2*time.Minute), "make plan", nil))
	x := runOn(t, snapOf(a, b))
	k, _ := keyOf(Layout(x), "chat:aa01")
	if k.Tap == nil || k.Tap.Kind != "view" || k.Tap.View != "commands" || k.Tap.ID != "aa01" || k.Hold == nil || k.Hold.Kind != "later" {
		t.Fatalf("tap %+v hold %+v", k.Tap, k.Hold)
	}
	x.View = View{Name: "commands", ID: "aa01"}
	keys := Layout(x)
	var cmds []string
	for _, k := range keys {
		if strings.HasPrefix(k.Ident, "cmd:") {
			cmds = append(cmds, k.Ident)
			if k.Hold == nil || k.Hold.Kind != "runInChat" || k.Face.HoldWord != "RUN IN CHAT" {
				t.Errorf("%s: hold %+v word %q", k.Ident, k.Hold, k.Face.HoldWord)
			}
		}
	}
	if len(cmds) != 2 || strings.Contains(strings.Join(cmds, " "), "bb02") {
		t.Fatalf("commands on aa01's page: %q", cmds)
	}
	if last := keys[N-1]; last.Face.State != "OPEN CHAT" || last.Tap == nil || last.Tap.Kind != "raise" || last.Tap.Tty != "ttys001" {
		t.Fatalf("OPEN CHAT: %+v tap %+v", last.Face, last.Tap)
	}
}

// On COMMANDS a hold runs each command: in its chat for a command the chat can take now, through the PR page's own
// checked merge for a merge. A command that cannot run now has no hold, and its key says why when held (six
// holds on a merge that could not run each copied the command and went to its chat).
func TestCommandsPageHolds(t *testing.T) {
	p := pr("acme/widgets#11")
	a := ready(withGate(chat("aa01", "docs refresh", "decide", "RUN", time.Minute), "npm login", nil))
	b := withGate(chat("bb02", "infra", "decide", "RUN", 2*time.Minute), "make plan", nil)
	b.Status, b.Version = "busy", "2.1.339"
	c := ready(withGate(chat("cc03", "release", "decide", "MERGE", 3*time.Minute), "gh pr merge 11 -R acme/widgets --squash", &p))
	snap := snapOf(a, b, c)
	snap.PRs[p.Key] = p
	x := runOn(t, snap)
	x.View = View{Name: "commands"}
	keys := Layout(x)
	if keys[1].Face.State != "TAP: COPY. HOLD: RUN" {
		t.Errorf("title: %+v", keys[1].Face)
	}
	if k, _ := keyOf(keys, "cmd:aa01"); k.Hold == nil || k.Hold.Kind != "runInChat" || k.Hold.Text != "npm login" {
		t.Errorf("aa01: hold %+v", k.Hold)
	}
	if k, _ := keyOf(keys, "cmd:bb02"); k.Hold != nil || k.HoldMs != 0 || k.Tap == nil || k.Tap.Kind != "handoff" ||
		k.NoHold == nil || *k.NoHold != (Refusal{Word: "CAN'T RUN", Why: "CHAT IS BUSY"}) {
		t.Errorf("bb02 (busy): hold %+v tap %+v no hold %+v", k.Hold, k.Tap, k.NoHold)
	}
	if k, _ := keyOf(keys, "cmd:aa01"); k.NoHold != nil {
		t.Errorf("aa01 runs, yet says %+v", k.NoHold)
	}
	// a merge goes into its chat after the deck's checks, with the merge's own longer hold
	if k, _ := keyOf(keys, "cmd:cc03"); k.Hold == nil || k.Hold.Kind != "gateInChat" || k.Hold.Session != "cc03" ||
		k.HoldMs != int(GateHold.Milliseconds()) || k.Face.HoldWord != "MERGE IN CHAT" {
		t.Errorf("cc03 (merge): hold %+v %d ms word %q", k.Hold, k.HoldMs, k.Face.HoldWord)
	}
}

// A merge a chat asked for runs in that chat, after the deck's checks, so the chat sees it done: the hold
// types the command the deck checked, pinned to the head the key showed, into that chat. While the chat is busy the
// key waits and says so. A chat the deck cannot type into (no tab, an older Claude Code) has its merge run by the
// deck, as does a PR no chat asks to merge, and every merge while running in chats is off.
func TestAMergeAChatAskedForRunsInThatChat(t *testing.T) {
	p := pr("acme/widgets#11")
	cmd := "gh pr merge 11 -R acme/widgets --squash"
	idle := ready(withGate(chat("cc03", "release", "decide", "MERGE", time.Minute), cmd, &p))
	in := func(s live.SessionSnap, run bool) Input {
		snap := snapOf(s)
		snap.PRs[p.Key] = p
		x := runOn(t, snap)
		if !run {
			x.Cfg = merges(t)
		}
		return x
	}
	k := mergeKey(in(idle, true), p)
	if k.Hold == nil || k.Hold.Kind != "gateInChat" || k.Hold.Session != "cc03" || k.Hold.Text != cmd || k.Hold.Gate == nil ||
		k.Hold.Gate.Key() != p.Key || k.Hold.Heads[p.Key] != p.HeadOid || k.Face.HoldWord != "MERGE IN CHAT" ||
		strings.Join(k.Face.Lines, " ") != "HOLD 1 SECOND TO MERGE IN CHAT" {
		t.Fatalf("idle chat: %+v hold %+v", k.Face, k.Hold)
	}
	if _, over := render.Draw(k.Face); len(over) > 0 {
		t.Errorf("the merge key draws with words left out: %+v", over)
	}
	if got, want := gateLine(*k.Hold.Gate, &p), "gh pr merge 11 --repo acme/widgets --squash --match-head-commit "+p.HeadOid; got != want {
		t.Errorf("typed line: %q, want %q", got, want)
	}

	busy := idle
	busy.Status = "busy"
	if k := mergeKey(in(busy, true), p); k.Hold != nil || k.Face.Name != "CAN'T MERGE YET" || k.Face.State != "CHAT IS BUSY" {
		t.Errorf("busy chat: %+v hold %+v", k.Face, k.Hold)
	}
	// Asking you something or running a command typed into it, the chat makes the merge wait too, saying which.
	for _, c := range []struct {
		mut func(*live.SessionSnap)
		why string
	}{
		{func(s *live.SessionSnap) { s.Status = "waiting" }, "CHAT IS ASKING"},
		{func(s *live.SessionSnap) { s.Status, s.BangRun = "shell", true }, "COMMAND RUNNING"},
	} {
		w := idle
		c.mut(&w)
		if k := mergeKey(in(w, true), p); k.Hold != nil || k.Face.Name != "CAN'T MERGE YET" || k.Face.State != c.why {
			t.Errorf("%s: %+v hold %+v", c.why, k.Face, k.Hold)
		}
	}
	// With only background shells running after its turn, the chat is at its prompt: the merge goes in.
	bg := idle
	bg.Status, bg.AtPrompt = "shell", true
	if k := mergeKey(in(bg, true), p); k.Hold == nil || k.Hold.Kind != "gateInChat" || k.Face.HoldWord != "MERGE IN CHAT" {
		t.Errorf("chat with background shells: %+v hold %+v", k.Face, k.Hold)
	}
	x := in(busy, true)
	x.View = View{Name: "commands"}
	if k, _ := keyOf(Layout(x), "cmd:cc03"); k.Hold != nil || k.NoHold == nil || *k.NoHold != (Refusal{Word: "CAN'T MERGE", Why: "CHAT IS BUSY"}) {
		t.Errorf("busy chat on COMMANDS: hold %+v no hold %+v", k.Hold, k.NoHold)
	}

	noTab, old := idle, idle
	noTab.Tty = ""
	old.Version = "2.1.300"
	for name, x := range map[string]Input{"no tab": in(noTab, true), "an older Claude Code": in(old, true), "running in chats off": in(idle, false)} {
		if k := mergeKey(x, p); k.Hold == nil || k.Hold.Kind != "gate" || k.Face.HoldWord != "" || strings.Join(k.Face.Lines, " ") != "HOLD 1 SECOND TO MERGE" {
			t.Errorf("%s: the deck should merge it itself: %+v hold %+v", name, k.Face, k.Hold)
		}
	}
	alone := runOn(t, snapOf(ready(chat("dd04", "other", "decide", "RUN", time.Minute))))
	alone.Snap.PRs[p.Key] = p
	if k := mergeKey(alone, p); k.Hold == nil || k.Hold.Kind != "gate" {
		t.Errorf("a PR no chat asks to merge: hold %+v", k.Hold)
	}
}

// withChain is s offering cmd, a chain of merges or applies, on the PRs ps, as the engine reads one.
func withChain(s live.SessionSnap, cmd string, ps ...*github.PR) live.SessionSnap {
	s = withGate(s, cmd, nil)
	g := &s.Gates[len(s.Gates)-1]
	g.PRs = nil
	for _, p := range ps {
		g.PRs = append(g.PRs, p)
		g.Heads[p.Key] = p.HeadOid
		s.PRs = append(s.PRs, p.Key)
	}
	return s
}

// A chain of merges a chat left (one line, two PRs) goes into that chat only after the deck checks every step, as the
// lines the deck checked, each pinned to the head it read; it used to go in as the chat wrote it. A step that cannot
// merge names its PR when held. The deck does not run a chain itself, and a chat's key on home opens that chat's
// commands, where the chain holds, in place of typing it from home.
func TestAChainAChatAskedForIsCheckedThenTyped(t *testing.T) {
	p11, p12 := pr("acme/widgets#11"), pr("acme/widgets#12")
	cmd := "gh pr merge 11 -R acme/widgets --squash && gh pr merge 12 -R acme/widgets --squash"
	idle := ready(withChain(chat("cc03", "release", "decide", "MERGE", time.Minute), cmd, &p11, &p12))
	if g := idle.Gates[0]; g.Gate.Kind != gates.Batch || g.Offer.Verb != "MERGE" {
		t.Fatalf("the chain reads as %s, offer %+v", g.Gate.Kind, g.Offer)
	}
	in := func(s live.SessionSnap, view string, ps ...github.PR) Input {
		snap := snapOf(s)
		for _, p := range ps {
			snap.PRs[p.Key] = p
		}
		x := runOn(t, snap)
		x.View = View{Name: view}
		return x
	}
	held := func(k Key) face.Key { // as the deck draws a held key that says why it cannot hold (noHoldFace)
		f := k.Face
		f.Flash, f.Subject = k.NoHold.Word, k.NoHold.Why
		return f
	}

	k, _ := keyOf(Layout(in(idle, "commands", p11, p12)), "cmd:cc03")
	if k.Hold == nil || k.Hold.Kind != "gateInChat" || k.Hold.Session != "cc03" || k.Hold.Text != cmd || k.Hold.Gate == nil ||
		k.Hold.Gate.Kind != gates.Batch || k.Hold.Heads[p11.Key] != p11.HeadOid || k.Hold.Heads[p12.Key] != p12.HeadOid ||
		k.HoldMs != int(GateHold.Milliseconds()) || k.Face.HoldWord != "MERGE IN CHAT" || k.NoHold != nil {
		t.Fatalf("idle chat: hold %+v %d ms word %q no hold %+v", k.Hold, k.HoldMs, k.Face.HoldWord, k.NoHold)
	}
	pin := " --match-head-commit " + p11.HeadOid
	want := "gh pr merge 11 --repo acme/widgets --squash" + pin + " && gh pr merge 12 --repo acme/widgets --squash" + pin
	if got := chainLine(*k.Hold.Gate, map[string]github.PR{p11.Key: p11, p12.Key: p12}); got != want {
		t.Errorf("typed line: %q, want %q", got, want)
	}

	review := p12
	review.Review, review.MergeState = "REVIEW_REQUIRED", "BLOCKED"
	busy, noTab, old := idle, idle, idle
	busy.Status = "busy"
	noTab.Tty = ""
	old.Version = "2.1.300"
	cases := []struct {
		name string
		x    Input
		want Refusal
	}{
		{"a step needs a review", in(idle, "commands", p11, review), Refusal{Word: "CAN'T MERGE", Why: "#12 NEEDS A REVIEW"}},
		{"a step's PR not read yet", in(idle, "commands", p11), Refusal{Word: "CAN'T MERGE", Why: "PR NOT READ YET"}},
		{"the chat is busy", in(busy, "commands", p11, p12), Refusal{Word: "CAN'T MERGE", Why: "CHAT IS BUSY"}},
		{"no tab", in(noTab, "commands", p11, p12), Refusal{Word: "CAN'T MERGE", Why: "NO TAB"}},
		{"an older Claude Code", in(old, "commands", p11, p12), Refusal{Word: "CAN'T MERGE", Why: "UPDATE CLAUDE"}},
	}
	for _, c := range cases {
		k, _ := keyOf(Layout(c.x), "cmd:cc03")
		if k.Hold != nil || k.NoHold == nil || *k.NoHold != c.want {
			t.Errorf("%s: hold %+v no hold %+v, want %+v", c.name, k.Hold, k.NoHold, c.want)
			continue
		}
		if _, over := render.Draw(held(k)); len(over) > 0 {
			t.Errorf("%s: the held key draws with words left out: %+v", c.name, over)
		}
	}

	off := in(idle, "commands", p11, p12)
	off.Cfg = merges(t)
	if k, _ := keyOf(Layout(off), "cmd:cc03"); k.Hold != nil || k.NoHold != nil || k.Tap == nil {
		t.Errorf("running in chats off: hold %+v no hold %+v tap %+v (a long press copies)", k.Hold, k.NoHold, k.Tap)
	}

	home := Layout(in(idle, "home", p11, p12))
	k, ok := keyOf(home, "s:cc03")
	if !ok {
		for _, h := range home {
			if h.Tap != nil && h.Tap.Session == "cc03" || strings.Contains(h.Ident, "cc03") {
				k, ok = h, true
			}
		}
	}
	if !ok || k.Tap == nil || k.Tap.Kind != "view" || k.Tap.View != "commands" || k.Tap.ID != "cc03" ||
		(k.Hold != nil && k.Hold.Kind == "runInChat") {
		t.Errorf("home: the chat's key should open its commands and never type the chain: ok %v tap %+v hold %+v", ok, k.Tap, k.Hold)
	}
}

// A chain's key names every PR it merges as one phrase, since the hold merges them all (the offer names only its
// first): with the repo while the key has room, by number when it does not, and by count past three.
func TestAChainKeyNamesEveryPR(t *testing.T) {
	cases := map[string]string{
		"gh pr merge 11 -R acme/widgets --squash && gh pr merge 12 -R acme/widgets --squash": "WIDGETS #11 AND #12",
		"gh pr merge 11 -R acme/widgets --squash && gh pr merge 3 -R acme/gadgets --squash":  "#11 AND #3",
		"gh pr merge 1157 -R acme/quarterly-ledger-reconciliation-service --squash && " +
			"gh pr merge 1158 -R acme/quarterly-ledger-reconciliation-service --squash": "#1157 AND #1158",
		"gh pr merge 1 -R acme/a --squash && gh pr merge 2 -R acme/a --squash && gh pr merge 3 -R acme/a --squash && " +
			"gh pr merge 4 -R acme/a --squash": "4 PRS",
	}
	for cmd, want := range cases {
		g := gates.Parse(cmd)
		if g.Kind != gates.Batch {
			t.Fatalf("%q reads as %s", cmd, g.Kind)
		}
		gs := live.GateSnap{Gate: g, Offer: model.Offer{Kind: "merge", Verb: "MERGE", Cmd: cmd}}
		if got := strings.ToUpper(commandObject(gs)); got != want { // the commands page draws it in capitals
			t.Errorf("%q: %q, want %q", cmd, got, want)
		}
		f := face.Key{Kind: face.Tile, Icon: "copy", Name: "MERGE " + commandObject(gs), State: "RELEASE NOTES", Lane: face.Decide, Mark: face.MarkOut}
		if _, over := render.Draw(f); len(over) > 0 {
			t.Errorf("%q: the key draws with words left out: %+v", cmd, over)
		}
	}
}

// An apply a chat asked for goes into that chat the same way, and waits while the chat is busy.
func TestAnApplyAChatAskedForRunsInThatChat(t *testing.T) {
	p := pr("acme/infra#7", func(p *github.PR) {
		p.Atlantis = &github.Atlantis{Projects: []github.AtlantisProject{{Dir: "prod", Workspace: "default", Plan: "planned", Changes: true}}}
	})
	cmd := `gh pr comment 7 -R acme/infra --body "atlantis apply -d prod"`
	s := ready(withGate(chat("bb02", "infra", "decide", "APPLY", time.Minute), cmd, &p))
	x := inp(t, snapOf(s), NewMemory())
	x.Snap.PRs[p.Key] = p
	x.Cfg = testCfg(t, config.Config{Gates: []string{"merge", "apply", "run"}})
	g := x.Snap.Sessions[0].Gates[0]
	g.Check = gates.Preflight(g.Gate, &p, p.ReadAt)
	k := applyKey(x, g, s)
	if k.Hold == nil || k.Hold.Kind != "gateInChat" || k.Hold.Session != "bb02" || k.Hold.Text != cmd || k.Face.HoldWord != "APPLY IN CHAT" {
		t.Fatalf("idle chat: %+v hold %+v", k.Face, k.Hold)
	}
	if _, over := render.Draw(k.Face); len(over) > 0 {
		t.Errorf("the apply key draws with words left out: %+v", over)
	}
	if got, want := gateLine(*k.Hold.Gate, &p), `gh pr comment 7 --repo acme/infra --body 'atlantis apply -d prod'`; got != want {
		t.Errorf("typed line: %q, want %q", got, want)
	}
	s.Status = "busy"
	if k := applyKey(x, g, s); k.Hold != nil || k.Face.State != "CHAT IS BUSY" {
		t.Errorf("busy chat: %+v hold %+v", k.Face, k.Hold)
	}
}

// The line typed into a chat reads back, in a real shell, as the very words the deck checked: quotes, spaces, a
// dollar sign, a semicolon and the like stay words, never shell syntax.
func TestShellLineReadsBackAsTheSameWords(t *testing.T) {
	words := []string{"pr", "merge", "11", "--repo", "acme/widgets", "--subject", "fix: it's done; $HOME `id` *", "--body", "",
		"=x", "~", "a\\b", "100%", "x,y@z+1"}
	line := ShellLine(append([]string{"printf", "[%s]\\n"}, words...))
	for _, sh := range []string{"/bin/sh", "/bin/zsh", "/bin/bash"} {
		if _, err := os.Stat(sh); err != nil {
			continue
		}
		out, err := exec.Command(sh, "-c", line).Output() // #nosec G204 -- a test of the deck's own quoting
		if err != nil {
			t.Fatalf("%s: %v", sh, err)
		}
		want := ""
		for _, w := range words {
			want += "[" + w + "]\n"
		}
		if string(out) != want {
			t.Errorf("%s read %q back as\n%s\nwant\n%s", sh, line, out, want)
		}
	}
	if got := ShellLine([]string{"gh", "pr", "merge", "11", "--repo", "acme/widgets", "--squash"}); got != "gh pr merge 11 --repo acme/widgets --squash" {
		t.Errorf("plain words are left bare: %q", got)
	}
}

// A command key that cannot hold says why: a merge of a PR the deck will not merge (a release bot's, one that needs a
// review, one not read yet) and a command over several lines, which is copied, never typed.
func TestCommandKeysThatCannotHoldSayWhy(t *testing.T) {
	bots := pr("acme/widgets#12", func(p *github.PR) { p.Author, p.Review, p.MergeState = "release-bot", "REVIEW_REQUIRED", "BLOCKED" })
	review := pr("acme/widgets#13", func(p *github.PR) { p.Review, p.MergeState = "REVIEW_REQUIRED", "BLOCKED" })
	a := ready(withGate(chat("aa01", "release", "decide", "MERGE", time.Minute), "gh pr merge 12 -R acme/widgets --squash", &bots))
	b := ready(withGate(chat("bb02", "review", "decide", "MERGE", time.Minute), "gh pr merge 13 -R acme/widgets --squash", &review))
	unread := pr("acme/widgets#14")
	c := ready(withGate(chat("cc03", "unread", "decide", "MERGE", time.Minute), "gh pr merge 14 -R acme/widgets --squash", &unread))
	d := ready(withGate(chat("dd04", "heredoc", "decide", "RUN", time.Minute), "cat > notes.txt <<'EOF'\nhello\nEOF", nil))
	snap := snapOf(a, b, c, d)
	snap.PRs[bots.Key], snap.PRs[review.Key] = bots, review // 14 is not read yet
	x := runOn(t, snap)
	x.View = View{Name: "commands"}
	keys := Layout(x)
	for id, want := range map[string]Refusal{
		"cmd:aa01": {Word: "CAN'T MERGE", Why: "NOT YOUR PR"},
		"cmd:bb02": {Word: "CAN'T MERGE", Why: "NEEDS A REVIEW"},
		"cmd:cc03": {Word: "CAN'T MERGE", Why: "PR NOT READ YET"},
		"cmd:dd04": {Word: "CAN'T RUN", Why: "SEVERAL LINES"},
	} {
		k, found := keyOf(keys, id)
		if !found || k.Hold != nil || k.NoHold == nil || *k.NoHold != want || k.Tap == nil || k.Tap.Kind != "handoff" {
			t.Errorf("%s: found %v, hold %+v, no hold %+v (want %+v), tap %+v", id, found, k.Hold, k.NoHold, want, k.Tap)
		}
	}
}

// A chat that left a command but is working again (a Stop hook's follow-up, a task report) cannot take the keys: its
// key has no hold, and held it says CHAT IS BUSY where it went to the chat or set it aside. Idle again, its
// hold runs the command.
func TestABusyChatWithACommandSaysWhyAHoldCannotRunIt(t *testing.T) {
	s := withGate(chat("aa01", "deck work", "decide", "RUN", time.Minute), "echo deckd-run-test", nil)
	s.Status, s.Version = "busy", "2.1.339"
	k, _ := keyOf(Layout(runOn(t, snapOf(s))), "chat:aa01")
	if k.Hold != nil || k.NoHold == nil || *k.NoHold != (Refusal{Word: "CAN'T RUN", Why: "CHAT IS BUSY"}) || k.Tap == nil || k.Tap.Kind != "raise" {
		t.Fatalf("busy: hold %+v no hold %+v tap %+v", k.Hold, k.NoHold, k.Tap)
	}
	s.Status = "idle"
	if k, _ := keyOf(Layout(runOn(t, snapOf(s))), "chat:aa01"); k.Hold == nil || k.Hold.Kind != "runInChat" || k.NoHold != nil {
		t.Fatalf("idle: hold %+v no hold %+v", k.Hold, k.NoHold)
	}
	// Working on, with the command still open (a key kept on home a moment after a press).
	w := withGate(chat("bb02", "deck work", "work", "WORKING", time.Minute), "echo deckd-run-test", nil)
	w.Status, w.Version = "busy", "2.1.339"
	if no := commandNoHold(runOn(t, snapOf(w)), w); no == nil || no.Why != "CHAT IS BUSY" {
		t.Fatalf("working: %+v", no)
	}
	// Nothing to say: running off, no command, a question on its face, two commands (a tap opens them), a merge.
	off := inp(t, snapOf(s), NewMemory())
	plain := chat("cc03", "other", "work", "WORKING", time.Minute)
	plain.Status = "busy"
	asks := withGate(chat("dd04", "asks", "decide", "ANSWER?", time.Minute), "npm login", nil)
	asks.Status = "busy"
	two := withGate(withGate(chat("ee05", "two", "decide", "RUN +1", time.Minute), "npm login", nil), "make plan", nil)
	two.Status = "busy"
	p := pr("acme/widgets#11")
	merge := withGate(chat("ff06", "merge", "decide", "MERGE", time.Minute), "gh pr merge 11 -R acme/widgets --squash", &p)
	merge.Status = "busy"
	for name, c := range map[string]struct {
		in Input
		s  live.SessionSnap
	}{"off": {off, w}, "no command": {runOn(t, snapOf(plain)), plain}, "question": {runOn(t, snapOf(asks)), asks},
		"two commands": {runOn(t, snapOf(two)), two}, "merge": {runOn(t, snapOf(merge)), merge}} {
		if no := commandNoHold(c.in, c.s); no != nil {
			t.Errorf("%s: %+v", name, no)
		}
	}
}

// Running in a chat is off until the settings' gates name "run", as every hold that changes something is: then a chat's
// hold sets it aside, COMMANDS keys copy on a long press, and the title says so.
func TestRunningInChatsIsOffUntilTheSettingsTurnItOn(t *testing.T) {
	s := ready(withGate(chat("aa01", "docs refresh", "decide", "RUN", time.Minute), "npm login", nil))
	x := inp(t, snapOf(s), NewMemory())
	if k, _ := keyOf(Layout(x), "chat:aa01"); k.Hold == nil || k.Hold.Kind != "later" {
		t.Fatalf("home: hold %+v", k.Hold)
	}
	x.View = View{Name: "commands"}
	keys := Layout(x)
	if k, _ := keyOf(keys, "cmd:aa01"); k.Hold != nil || k.NoHold != nil || keys[1].Face.State != "TAP: COPY, GO TO CHAT" {
		t.Fatalf("commands: hold %+v, no hold %+v, title %q", k.Hold, k.NoHold, keys[1].Face.State)
	}
}
