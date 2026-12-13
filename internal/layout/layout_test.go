package layout

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/engine/ask"
	"github.com/topazoo/deckd/internal/engine/gates"
	"github.com/topazoo/deckd/internal/engine/github"
	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/engine/model"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/render"
)

var t0 = time.Date(2026, 12, 7, 15, 0, 0, 0, time.UTC)

func fresh() map[string]live.SourceSnap {
	m := map[string]live.SourceSnap{}
	for _, k := range []string{"sessions", "transcripts", "procs", "focus", "agents", "github", "sso", "usage"} {
		m[k] = live.SourceSnap{At: t0, OK: true}
	}
	return m
}

// chat is an open chat in a lane and state, in that state since ago before t0.
func chat(id, name, lane, state string, ago time.Duration) live.SessionSnap {
	return live.SessionSnap{ID: id, Name: name, NameSource: "user", Lane: lane, State: state, Tty: "ttys0" + id[len(id)-2:],
		Repo: "ledgerly-api", Cwd: "/Users/someone/repos/ledgerly-api", Since: t0.Add(-ago), Origin: "person"}
}

func snapOf(ss ...live.SessionSnap) live.Snapshot {
	return live.Snapshot{At: t0, Sources: fresh(), Sessions: ss, PRs: map[string]github.PR{}, SSO: t0.Add(8 * time.Hour)}
}

// testCfg is the settings as given, with every tool turned on unless they name their own: most tests check the full
// home. bareCfg is a deck with no tools.
func testCfg(t *testing.T, c config.Config) *config.Config {
	t.Helper()
	if c.Tools == nil {
		c.Tools = config.KnownTools
	}
	return bareCfg(t, c)
}

// bareCfg is the settings exactly as given: a tool is on only if they turn it on.
func bareCfg(t *testing.T, c config.Config) *config.Config {
	t.Helper()
	b, _ := json.Marshal(c)
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := config.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func inp(t *testing.T, s live.Snapshot, m *Memory) Input {
	return Input{Snap: s, Now: t0, View: View{Name: "home"}, Mem: m, Cfg: testCfg(t, config.Config{})}
}

func pr(key string, mut ...func(*github.PR)) github.PR {
	repo, n, _ := strings.Cut(key, "#")
	num := 42
	fmt.Sscan(n, &num)
	p := github.PR{Key: key, Repo: repo, Number: num, Title: "feat(api): add the ledger export", State: "OPEN", Author: gates.Login(),
		Mergeable: "MERGEABLE", Checks: "pass", Review: "APPROVED", Bot: "approved", MergeState: "CLEAN", HeadOid: strings.Repeat("c", 40),
		ReadAt: t0, URL: "https://github.com/" + repo + "/pull/" + n}
	for _, f := range mut {
		f(&p)
	}
	p.Ready = gates.Ready(&p)
	return p
}

func withGate(s live.SessionSnap, cmd string, p *github.PR) live.SessionSnap {
	g := gates.Parse(cmd)
	offer := model.Offer{Kind: g.Kind, Cmd: cmd}
	if os := model.OffersIn("! " + cmd); len(os) > 0 {
		offer = os[0] // as the engine reads it from a reply
	}
	gs := live.GateSnap{Gate: g, Offer: offer, Heads: map[string]string{}}
	if p != nil {
		gs.PRs = []*github.PR{p}
		gs.Heads[p.Key] = p.HeadOid
		s.PRs = append(s.PRs, p.Key)
	} else {
		gs.PRs = []*github.PR{nil}
	}
	s.Gates = append(s.Gates, gs)
	return s
}

func idents(k [N]Key, from, to int) []string {
	var out []string
	for i := from; i < to; i++ {
		out = append(out, k[i].Ident)
	}
	return out
}

func TestEmptyHome(t *testing.T) {
	k := Layout(inp(t, snapOf(), NewMemory()))
	if k[0].Face.Name != "NO CHATS WAITING" || k[0].Tap != nil {
		t.Errorf("first key: %+v", k[0].Face)
	}
	if k[3].Face.Name != "ALL CHATS" || k[3].Face.State != "NONE OPEN" || k[4].Face.Name != "NEW CHAT" || k[14].Face.Name != "MORE" {
		t.Errorf("row keys: %q %q %q %q", k[3].Face.Name, k[3].Face.State, k[4].Face.Name, k[14].Face.Name)
	}
	for _, i := range []int{6, 7, 8} {
		if k[i].Face.Name != "0" || !k[i].Face.Dim || k[i].Tap != nil {
			t.Errorf("count %d should be a grey zero that does nothing: %+v", i, k[i].Face)
		}
	}
}

// The chat row holds the chats waiting on you, newest first, and only those: working and idle chats wait on ALL CHATS.
func TestChatRowIsWaitingChatsNewestFirst(t *testing.T) {
	m := NewMemory()
	s := snapOf(chat("aa01", "old wait", "turn", "YOUR TURN", 50*time.Minute), chat("aa02", "working", "work", "WORKING", time.Minute),
		chat("aa03", "new wait", "turn", "YOUR TURN", 2*time.Minute), chat("aa04", "idle", "quiet", "IDLE", time.Hour),
		chat("aa05", "question", "decide", "ANSWER?", 20*time.Minute))
	k := Layout(inp(t, s, m))
	if got := idents(k, 0, 3); strings.Join(got, " ") != "chat:aa05 chat:aa03 chat:aa01" {
		t.Fatalf("row %v: a blocked chat first, then newest first, no working or idle chat", got)
	}
	if k[0].Face.State != "QUESTION 20M" || k[1].Face.State != "YOUR TURN 2M" || k[0].Face.Lane != face.Decide {
		t.Fatalf("states %q %q lane %q", k[0].Face.State, k[1].Face.State, k[0].Face.Lane)
	}
	if k[0].Tap == nil || k[0].Tap.Kind != "raise" || k[0].Tap.Tty != "ttys001" && k[0].Tap.Tty != "ttys005" {
		t.Fatalf("a chat key brings its tab forward: %+v", k[0].Tap)
	}
	if k[3].Face.State != "1 WORKING" {
		t.Fatalf("ALL CHATS: %q", k[3].Face.State)
	}
}

// A chat keeps its key while it waits; a new one takes a free key; nothing moves under your finger.
func TestChatKeysAreStable(t *testing.T) {
	m := NewMemory()
	s := snapOf(chat("aa01", "one", "turn", "YOUR TURN", 10*time.Minute), chat("aa02", "two", "turn", "YOUR TURN", 5*time.Minute))
	k := Layout(inp(t, s, m))
	first := idents(k, 0, 3)
	// a newer chat arrives: the two keep their keys, the new one takes the free key
	s.Sessions = append(s.Sessions, chat("aa03", "three", "turn", "YOUR TURN", time.Minute))
	k = Layout(inp(t, s, m))
	if k[0].Ident != first[0] || k[1].Ident != first[1] || k[2].Ident != "chat:aa03" {
		t.Fatalf("before %v after %v", first, idents(k, 0, 3))
	}
	// one chat's turn is answered: its key empties, the others stay
	at := m.Chats["aa02"]
	s.Sessions[1].Lane, s.Sessions[1].State = "work", "WORKING"
	before := idents(k, 0, 3)
	k = Layout(inp(t, s, m))
	for i := 0; i < 3; i++ {
		if i == at && k[i].Face.Kind != face.Blank || i != at && k[i].Ident != before[i] {
			t.Fatalf("after one left: %v, before %v", idents(k, 0, 3), before)
		}
	}
}

// A grey chat (a peer's report that asked nothing) is not in the row. When the row is full, a newer waiting chat takes
// the key of the oldest wait, never a key just pressed, and a wait with no key shows on ALL CHATS.
func TestAFullRowReplacesTheOldestWait(t *testing.T) {
	m := NewMemory()
	upd := chat("aa01", "peer said", "quiet", "UPDATED", 3*time.Minute)
	upd.Origin = "agent"
	s := snapOf(upd, chat("aa02", "old", "turn", "YOUR TURN", 40*time.Minute), chat("aa03", "mid", "turn", "YOUR TURN", 20*time.Minute))
	k := Layout(inp(t, s, m))
	if strings.Contains(strings.Join(idents(k, 0, 3), " "), "chat:aa01") {
		t.Fatalf("a peer's report that asks nothing waits on ALL CHATS, not in the row: %v", idents(k, 0, 3))
	}
	s.Sessions = append(s.Sessions, chat("aa04", "new", "turn", "YOUR TURN", time.Minute))
	k = Layout(inp(t, s, m))
	if got := strings.Join(idents(k, 0, 3), " "); !strings.Contains(got, "chat:aa04") || strings.Contains(got, "chat:aa01") {
		t.Fatalf("three waits fill the row: %v", idents(k, 0, 3))
	}
	// another new wait: the oldest wait goes, unless its key was just pressed
	oldAt := m.Chats["aa02"]
	m.Press(m.chatAt[oldAt], t0)
	s.Sessions = append(s.Sessions, chat("aa05", "newer", "turn", "YOUR TURN", 30*time.Second))
	k = Layout(inp(t, s, m))
	if k[oldAt].Ident != "chat:aa02" {
		t.Fatalf("a key pressed %v ago changed chat: %v", time.Duration(0), idents(k, 0, 3))
	}
	if k[3].Face.State != "+1 WAITING" || k[3].Face.Lane != face.Turn {
		t.Fatalf("a wait with no key should show on ALL CHATS: %q", k[3].Face.State)
	}
	x := inp(t, s, m)
	x.Now = t0.Add(SpotGuard + time.Second)
	k = Layout(x)
	if k[oldAt].Ident != "chat:aa05" {
		t.Fatalf("after the guard the oldest wait gives its key to the newest: %v", idents(k, 0, 3))
	}
}

// A chat you looked at leaves the row, unless it is blocked on you; and a chat that waited, worked, and waits again is
// new, even in the same state word.
func TestSeenChatsLeaveTheRowButBlockedOnesStay(t *testing.T) {
	m := NewMemory()
	s := snapOf(chat("aa01", "turn", "turn", "YOUR TURN", 10*time.Minute), chat("aa02", "question", "decide", "ANSWER?", 10*time.Minute))
	Layout(inp(t, s, m))
	for _, c := range s.Sessions {
		m.MarkSeen(c, t0)
	}
	k := Layout(inp(t, s, m))
	if got := strings.Join(idents(k, 0, 3), " "); got != "chat:aa02  " {
		t.Fatalf("after seeing both: %q (the question still blocks the chat)", got)
	}
	s.Sessions[0].Since = t0.Add(time.Minute) // it worked and finished again
	x := inp(t, s, m)
	x.Now = t0.Add(2 * time.Minute)
	k = Layout(x)
	if !strings.Contains(strings.Join(idents(k, 0, 3), " "), "chat:aa01") {
		t.Fatalf("a new wait in the same state word is not seen: %v", idents(k, 0, 3))
	}
}

// A chat whose tab sits in front for SeenFront counts as seen.
func TestAChatInFrontIsSeen(t *testing.T) {
	m := NewMemory()
	c := chat("aa01", "turn", "turn", "YOUR TURN", 10*time.Minute)
	c.Focused = true
	s := snapOf(c)
	Layout(inp(t, s, m))
	x := inp(t, s, m)
	x.Now = t0.Add(SeenFront + time.Second)
	if k := Layout(x); k[0].Ident == "chat:aa01" {
		t.Fatal("a chat in front for longer than SeenFront still waits in the row")
	}
}

// Loop fires and auto-continues that end without asking anything stay off the row.
func TestQuietUpdatesStayOffTheRow(t *testing.T) {
	for _, origin := range []string{"scheduled", "auto"} {
		c := chat("aa01", "loop", "quiet", "UPDATED", time.Minute)
		c.Origin = origin
		if k := Layout(inp(t, snapOf(c), NewMemory())); k[0].Ident == "chat:aa01" {
			t.Errorf("%s update took a chat key", origin)
		}
	}
}

func TestChatStateWords(t *testing.T) {
	p := pr("ledgerly/api#640")
	merge640 := withGate(chat("aa01", "x", "decide", "MERGE", 14*time.Minute), "gh pr merge 640 --repo ledgerly/api --squash", &p)
	limit := chat("aa01", "x", "stall", "LIMIT", time.Hour)
	limit.Limit = &model.Limit{At: t0.Add(-time.Hour), ResetsAt: time.Date(2026, 12, 7, 18, 0, 0, 0, time.Local)}
	cases := []struct {
		s    live.SessionSnap
		want string
	}{
		{chat("aa01", "x", "decide", "APPROVE?", 3*time.Minute), "PERMISSION 3M"},
		{chat("aa01", "x", "decide", "PLAN OK?", 3*time.Minute), "PLAN OK? 3M"},
		{chat("aa01", "x", "decide", "MERGE +1", 14*time.Minute), "MERGE? 14M"},
		{chat("aa01", "x", "decide", "SIGN IN", 2*time.Minute), "SIGN IN? 2M"},
		{chat("aa01", "x", "decide", "SIGN", 2*time.Minute), "SIGN COMMIT"},
		{chat("aa01", "x", "turn", "YOUR TURN", 70*time.Minute), "YOUR TURN 1H"},
		{chat("aa01", "x", "quiet", "UPDATED", 4*time.Minute), "IDLE 4M"},
		{merge640, "MERGE #640? 14M"},
		{chat("aa01", "x", "turn", "RESUME", 70*time.Minute), "CAN RESUME 1H"},
		{chat("aa01", "x", "work", "STEP 3/7", 9*time.Minute), "STEP 3 OF 7"},
		{chat("aa01", "x", "work", "WORKING", 30*time.Second), "WORKING"},
		{chat("aa01", "x", "quiet", "QUIET", 50*time.Hour), "IDLE 2D"},
		{limit, "LIMIT TILL " + clock(limit.Limit.ResetsAt)},
	}
	for _, c := range cases {
		if got := chatState(c.s, t0); got != c.want {
			t.Errorf("%s %s: %q, want %q", c.s.Lane, c.s.State, got, c.want)
		}
	}
}

// Every list page has BACK and its title; a long list shows 12 and NEXT, and NEXT on the last part goes to the first.
func TestListPaging(t *testing.T) {
	var ss []live.SessionSnap
	for i := 0; i < 30; i++ {
		ss = append(ss, chat(fmt.Sprintf("a%03d", i), fmt.Sprintf("chat %d", i), "work", "WORKING", time.Duration(i)*time.Minute))
	}
	x := inp(t, snapOf(ss...), NewMemory())
	x.View = View{Name: "chats"}
	k := Layout(x)
	if k[0].Tap == nil || k[0].Tap.Kind != "back" || !k[1].Face.Title || k[1].Face.Name != "ALL CHATS" {
		t.Fatalf("page head: %+v %+v", k[0], k[1].Face)
	}
	if k[14].Face.Name != "CLOSED CHATS" && k[14].Face.Name != "NO CLOSED CHATS" {
		t.Fatalf("CLOSED CHATS keeps the corner: %+v", k[14].Face)
	}
	if k[13].Face.Name != "NEXT" || k[13].Tap.Kind != "page" || k[13].Tap.Page != 1 || k[13].Face.State != "19 MORE" {
		t.Fatalf("NEXT: %+v %+v", k[13].Face, k[13].Tap)
	}
	seen := map[string]bool{}
	for p := 0; p < 3; p++ {
		x.View.Page = p
		k = Layout(x)
		for i := 2; i < 13; i++ {
			if strings.HasPrefix(k[i].Ident, "chat:") {
				if seen[k[i].Ident] {
					t.Fatalf("%s twice", k[i].Ident)
				}
				seen[k[i].Ident] = true
			}
		}
	}
	if len(seen) != 30 {
		t.Fatalf("pages showed %d of 30 chats", len(seen))
	}
	if k[13].Face.Name != "FIRST PAGE" || k[13].Tap.Page != 0 {
		t.Fatalf("last part's NEXT: %+v", k[13].Face)
	}
}

func merges(t *testing.T) *config.Config {
	return testCfg(t, config.Config{Gates: []string{"merge", "apply"}})
}

// A PR page's merge key holds to merge only while GitHub says every check passes; otherwise it says why, in words.
func TestPRPageMergeKey(t *testing.T) {
	ready := pr("ledgerly/api#42")
	cases := []struct {
		name  string
		p     github.PR
		cfg   func(*testing.T) *config.Config
		stale bool
		want  string
		hold  bool
	}{
		{"ready", ready, merges, false, "HOLD 1 SECOND TO MERGE", true},
		{"gates off", ready, func(t *testing.T) *config.Config { return testCfg(t, config.Config{}) }, false, "MERGING IS OFF", false},
		{"checks fail", pr("ledgerly/api#42", func(p *github.PR) { p.Checks = "fail" }), merges, false, "CAN'T MERGE YET/CHECKS FAIL", false},
		{"behind", pr("ledgerly/api#42", func(p *github.PR) { p.MergeState = "BEHIND" }), merges, false, "CAN'T MERGE YET/BEHIND MAIN", false},
		{"bot comments", pr("ledgerly/api#42", func(p *github.PR) { p.Bot = "comment" }), merges, false, "CAN'T MERGE YET/BOT LEFT COMMENTS", false},
		{"stale github", ready, merges, true, "CAN'T MERGE YET/GITHUB 5M OLD", false},
	}
	for _, c := range cases {
		s := snapOf(chat("aa01", "api", "turn", "YOUR TURN", time.Minute))
		s.Sessions[0].PRs = []string{c.p.Key}
		s.PRs[c.p.Key] = c.p
		if c.stale {
			s.Sources["github"] = live.SourceSnap{At: t0.Add(-5 * time.Minute), OK: true, Stale: true}
		}
		x := inp(t, s, NewMemory())
		x.Cfg = c.cfg(t)
		x.View = View{Name: "pr", ID: c.p.Key}
		k := Layout(x)[12]
		got := k.Face.Name
		if got == "" {
			got = strings.Join(k.Face.Lines, " ")
		}
		if k.Face.Kind == face.Flat && k.Face.State != "" && got != "MERGING IS OFF" {
			got += "/" + k.Face.State
		}
		if got != c.want || (k.Hold != nil) != c.hold {
			t.Errorf("%s: %q hold %v, want %q hold %v", c.name, got, k.Hold != nil, c.want, c.hold)
		}
		if c.hold {
			if k.Hold.Kind != "gate" || k.Hold.Gate.Method != "squash" || k.Hold.Heads[c.p.Key] != c.p.HeadOid || k.HoldMs != int(GateHold.Milliseconds()) {
				t.Errorf("%s: hold %+v gate %+v ms %d", c.name, k.Hold, k.Hold.Gate, k.HoldMs)
			}
			if k.Face.State != "SQUASH" {
				t.Errorf("%s: state %q", c.name, k.Face.State)
			}
		}
	}
}

// The red count on home names exactly the PRs the PRs page shows as HAS CONFLICTS or CHECKS FAIL, right after the
// ready ones: a draft with failing checks shows as DRAFT there, so home does not count it (it once said "2 OTHER
// FAILING" over a page with one).
func TestFailingCountMatchesThePRsPage(t *testing.T) {
	ps := []github.PR{pr("o/a#1"),
		pr("o/b#2", func(p *github.PR) { p.Checks = "fail" }),
		pr("o/c#3", func(p *github.PR) { p.Mergeable = "CONFLICTING" }),
		pr("o/d#4", func(p *github.PR) { p.Draft, p.Checks = true, "fail" }),
		pr("o/e#5", func(p *github.PR) { p.Draft, p.Mergeable = true, "CONFLICTING" })}
	s := snapOf(chat("aa01", "x", "work", "WORKING", time.Minute))
	for _, p := range ps {
		s.PRs[p.Key] = p
		s.Sessions[0].PRs = append(s.Sessions[0].PRs, p.Key)
	}
	home := Layout(inp(t, s, NewMemory()))
	if home[8].Face.State != "2 OTHER FAILING" {
		t.Fatalf("home's PRS key says %q, want 2 OTHER FAILING", home[8].Face.State)
	}
	x := inp(t, s, NewMemory())
	x.View = View{Name: "prs"}
	k := Layout(x)
	w := []string{k[2].Face.State, k[3].Face.State, k[4].Face.State, k[5].Face.State, k[6].Face.State}
	failing := map[string]bool{w[1]: true, w[2]: true}
	if w[0] != "READY" || !failing["CHECKS FAIL"] || !failing["HAS CONFLICTS"] || w[3] != "DRAFT" || w[4] != "DRAFT" {
		t.Fatalf("PRs page reads %q: want READY, the two failing ones, then the drafts", w)
	}
}

// A PR in a repo with a long name keeps its number and the repo's first words on the PRs page and on its own page,
// and every word on the key is drawn (a PR in a long-named repo lost words on the deck, log 2026-12-09).
func TestALongRepoNameFitsThePRKeys(t *testing.T) {
	p := pr("acme/quarterly-ledger-reconciliation-engine#32")
	s := snapOf(chat("aa01", "x", "work", "WORKING", time.Minute))
	s.PRs[p.Key] = p
	s.Sessions[0].PRs = []string{p.Key}
	x := inp(t, s, NewMemory())
	x.View = View{Name: "prs"}
	list := Layout(x)[2]
	x.View = View{Name: "pr", ID: p.Key}
	title := Layout(x)[1]
	for _, k := range []Key{list, title} {
		if !strings.HasPrefix(k.Face.Name, "QUARTERLY") || !strings.HasSuffix(k.Face.Name, " #32") {
			t.Errorf("named %q, want the repo's first words and #32", k.Face.Name)
		}
		if _, over := render.Draw(k.Face); len(over) > 0 {
			t.Errorf("%q draws with words left out: %+v", k.Face.Name, over)
		}
	}
}

// A chat named with an emoji is named by its words: no font draws the emoji, and leaving it in put a gap before them.
func TestAChatNameLosesItsEmoji(t *testing.T) {
	if got := DisplayName(chat("aa01", "\U0001F4AC release notes", "work", "WORKING", time.Minute)); got != "release notes" && got != "RELEASE NOTES" {
		t.Fatalf("named %q", got)
	}
}

// A merge line a chat offered keeps its own method on the PR page.
func TestPRPageUsesTheChatsOwnMergeLine(t *testing.T) {
	p := pr("ledgerly/api#42")
	s := snapOf(withGate(chat("aa01", "api", "decide", "MERGE", time.Minute), "gh pr merge 42 --repo ledgerly/api --rebase --delete-branch", &p))
	s.PRs[p.Key] = p
	x := inp(t, s, NewMemory())
	x.Cfg = merges(t)
	x.View = View{Name: "pr", ID: p.Key}
	k := Layout(x)[12]
	if k.Hold == nil || k.Hold.Gate.Method != "rebase" || !k.Hold.Gate.DeleteBranch {
		t.Fatalf("merge key: %+v", k.Hold)
	}
}

func TestPRCountsAndList(t *testing.T) {
	ps := []github.PR{pr("o/a#1"), pr("o/b#2", func(p *github.PR) { p.Checks = "fail" }), pr("o/c#3", func(p *github.PR) { p.Checks = "pending" }),
		pr("o/d#4", func(p *github.PR) { p.Author = "someone-else" })}
	c := chat("aa01", "x", "work", "WORKING", time.Minute)
	s := snapOf(c)
	for _, p := range ps {
		s.PRs[p.Key] = p
		s.Sessions[0].PRs = append(s.Sessions[0].PRs, p.Key)
	}
	k := Layout(inp(t, s, NewMemory()))
	if k[8].Face.Name != "1" || k[8].Face.Lines[0] != "PR TO MERGE" || k[8].Face.State != "1 OTHER FAILING" || k[8].Face.StateLane != face.Stall || k[8].Tap == nil {
		t.Fatalf("PRS key: %+v", k[8].Face)
	}
	x := inp(t, s, NewMemory())
	x.View = View{Name: "prs"}
	k = Layout(x)
	if k[1].Face.State != "1 TO MERGE · 3 OPEN" || k[2].Face.Name != "A #1" || k[2].Face.State != "READY" || k[3].Face.State != "CHECKS FAIL" || k[4].Face.State != "CHECKS RUNNING" {
		t.Fatalf("MY PRS: %q | %q %q | %q | %q", k[1].Face.State, k[2].Face.Name, k[2].Face.State, k[3].Face.State, k[4].Face.State)
	}
}

func TestAWSKey(t *testing.T) {
	cfg := testCfg(t, config.Config{SSOSession: "work", AWSPortal: "https://example.awsapps.com/start"})
	s := snapOf()
	x := inp(t, s, NewMemory())
	x.Cfg = cfg
	if k := Layout(x)[5]; k.Face.State != "SIGNED IN" || k.Tap == nil || k.Tap.Kind != "view" || k.Tap.View != "aws" {
		t.Fatalf("signed in: %+v %+v", k.Face, k.Tap)
	}
	s.SSO = t0.Add(-time.Minute)
	x.Snap = s
	if k := Layout(x)[5]; k.Face.Name != "SIGN IN TO AWS" || k.Face.Lane != face.Stall || k.Tap == nil || k.Tap.Kind != "sso" || k.Hold != nil {
		t.Fatalf("expired: %+v %+v", k.Face, k.Tap)
	}
}

func TestUsageKey(t *testing.T) {
	five := 40
	s := snapOf()
	s.Usage = &live.Usage{Pct: 33, ResetsAt: time.Date(2026, 12, 14, 9, 0, 0, 0, time.Local), Five: &five, FiveResetsAt: t0.Add(2 * time.Hour)}
	k := Layout(inp(t, s, NewMemory()))[9]
	b := k.Face.Bars
	if k.Face.Name != "CLAUDE USED" || len(b) != 2 || b[0] != (face.Bar{Label: "5H LIMIT", Pct: 40}) || b[1] != (face.Bar{Label: "WEEK LIMIT", Pct: 33}) ||
		k.Face.State != "" || k.Tap == nil || k.Tap.Kind != "url" {
		t.Fatalf("both limits, each in its place, no line while neither is near: %+v", k.Face)
	}
	five = 82
	k = Layout(inp(t, s, NewMemory()))[9]
	if b := k.Face.Bars; !b[0].Warn || b[1].Warn || k.Face.State != "5H RESETS "+clock(t0.Add(2*time.Hour)) || k.Face.Lane != face.Quiet {
		t.Fatalf("near the 5-hour limit: amber row, when it resets, no fill: %+v", k.Face)
	}
	s.Usage = &live.Usage{Pct: 100, ResetsAt: time.Date(2026, 12, 8, 15, 0, 0, 0, time.Local)}
	k = Layout(inp(t, s, NewMemory()))[9]
	if len(k.Face.Bars) != 1 || !k.Face.Bars[0].Warn || k.Face.State != "WEEK BACK TUE 3PM" || k.Face.Lane == face.Notice || k.Face.Lane == face.Stall {
		t.Fatalf("at the limit: %+v", k.Face)
	}
}

// A used-up limit with extra usage on says EXTRA USAGE ON in amber in place of its row, once, and the bottom line still
// says when the limit comes back. A gateway's spend limit is a BUDGET row first, with the dollars left. Each fits.
func TestUsageKeyWithExtraUsageAndABudget(t *testing.T) {
	week := time.Date(2026, 12, 8, 15, 0, 0, 0, time.Local)
	five, used, over, limit := 40, 314.12, 520.0, 500.0
	extraRow := face.Bar{Label: "EXTRA USAGE", Pct: 100, Warn: true, Reading: "ON"}
	s := snapOf()
	check := func(what string, u *live.Usage, rows []face.Bar, state string) {
		t.Helper()
		s.Usage = u
		k := Layout(inp(t, s, NewMemory()))[9]
		if !slices.Equal(k.Face.Bars, rows) || k.Face.State != state || k.Face.Lane != face.Quiet {
			t.Errorf("%s: rows %+v, line %q", what, k.Face.Bars, k.Face.State)
		}
		if _, of := render.Draw(k.Face); len(of) > 0 {
			t.Errorf("%s: words that do not fit: %+v", what, of)
		}
	}
	check("week used up, extra usage on", &live.Usage{Pct: 100, ResetsAt: week, Extra: true},
		[]face.Bar{extraRow}, "WEEK BACK TUE 3PM")
	check("week used up, 5-hour not", &live.Usage{Pct: 100, ResetsAt: week, Five: &five, FiveResetsAt: t0.Add(2 * time.Hour), Extra: true},
		[]face.Bar{{Label: "5H LIMIT", Pct: 40}, extraRow}, "WEEK BACK TUE 3PM")
	full := 100
	check("both used up: one row", &live.Usage{Pct: 100, ResetsAt: week, Five: &full, FiveResetsAt: t0.Add(2 * time.Hour), Extra: true},
		[]face.Bar{extraRow}, "WEEK BACK TUE 3PM")
	check("week used up, extra usage off", &live.Usage{Pct: 100, ResetsAt: week},
		[]face.Bar{{Label: "WEEK LIMIT", Pct: 100, Warn: true}}, "WEEK BACK TUE 3PM")
	thirty := 30
	check("a budget, with the nearer limit", &live.Usage{Pct: 41, ResetsAt: week, Five: &thirty, FiveResetsAt: t0.Add(2 * time.Hour),
		Spend: &live.Spend{Pct: 63, UsedUSD: &used, LimitUSD: &limit}},
		[]face.Bar{{Label: "BUDGET", Pct: 63, Reading: "$185 LEFT"}, {Label: "WEEK LIMIT", Pct: 41}}, "")
	check("a budget alone, gone over", &live.Usage{NoWeek: true, Spend: &live.Spend{Pct: 104, UsedUSD: &over, LimitUSD: &limit, ResetsAt: week}},
		[]face.Bar{{Label: "BUDGET", Pct: 104, Warn: true, Reading: "$20 OVER"}}, "BUDGET RESETS TUE")
	check("a budget before its dollars come", &live.Usage{NoWeek: true, Spend: &live.Spend{Pct: 12}},
		[]face.Bar{{Label: "BUDGET", Pct: 12}}, "")
}

// A command a chat left is handed over: the line with "! " in front goes to the clipboard and the chat comes forward.
func TestCommandsAreHandedToTheirChat(t *testing.T) {
	s := snapOf(withGate(chat("aa01", "deploys", "decide", "RUN", time.Minute), "gh workflow run deploy-dev.yml --repo ledgerly/api -f ref=main", nil))
	k := Layout(inp(t, s, NewMemory()))
	if k[6].Face.Name != "1" || k[6].Tap == nil || k[6].Tap.View != "commands" {
		t.Fatalf("COMMANDS key: %+v", k[6].Face)
	}
	x := inp(t, s, NewMemory())
	x.View = View{Name: "commands"}
	c := Layout(x)[2]
	if c.Tap == nil || c.Tap.Kind != "handoff" || c.Tap.Text != "! gh workflow run deploy-dev.yml --repo ledgerly/api -f ref=main" || c.Tap.Tty != "ttys001" {
		t.Fatalf("command key: %+v %+v", c.Face, c.Tap)
	}
	if c.Face.Name != "RUN DEPLOY DEV" {
		t.Fatalf("name %q", c.Face.Name)
	}
}

func TestAwayDisarmsEveryHold(t *testing.T) {
	p := pr("ledgerly/api#42")
	s := snapOf(withGate(chat("aa01", "api", "decide", "MERGE", time.Minute), "gh pr merge 42 --repo ledgerly/api --squash", &p))
	s.PRs[p.Key] = p
	for _, v := range []View{{Name: "home"}, {Name: "pr", ID: p.Key}, {Name: "more"}} {
		x := inp(t, s, NewMemory())
		x.Cfg, x.View, x.Away = merges(t), v, true
		for i, k := range Layout(x) {
			if k.Hold != nil || !k.Face.Away {
				t.Errorf("%s key %d: hold %+v away %v", v.Name, i, k.Hold, k.Face.Away)
			}
		}
	}
}

var tapKinds = map[string]bool{"view": true, "back": true, "home": true, "page": true, "flash": true, "say": true, "clipstart": true,
	"raise": true, "app": true, "url": true, "file": true, "copy": true, "handoff": true, "newchat": true, "resume": true, "sso": true, "refresh": true}
var holdKinds = map[string]bool{"later": true, "leave": true, "gate": true, "awake": true, "awakeStop": true, "run": true, "runInChat": true,
	"autoApprove": true, "autoApproveStop": true, "approveRun": true, "profileBack": true}

// Random snapshots on every page: layout never panics, every key draws without text that does not fit, a tap only
// goes, opens or copies, and a hold is one of the three that change something, with its time.
func TestLayoutHoldsUpOnRandomSnapshots(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	lanes := []string{"decide", "stall", "turn", "work", "quiet", ""}
	states := map[string][]string{"decide": {"APPROVE?", "ANSWER?", "PLAN OK?", "MERGE", "RUN +2", "SIGN IN", "SIGN"}, "stall": {"LIMIT", "API ERROR"},
		"turn": {"YOUR TURN", "RESUME"}, "work": {"WORKING", "STEP 2/9", "BACKGROUND"}, "quiet": {"IDLE", "UPDATED", "QUIET"}, "": {""}}
	names := []string{"docs refresh", "image upload single file", "a", "investigate-support-case-for-the-invoice-parser-portal", "ABC-7763", "ü ñ 中文"}
	views := []string{"home", "chats", "closed", "prs", "pr", "plans", "plan", "commands", "newchat", "docs", "sites", "artifacts", "more", "nope"}
	cfg := testCfg(t, config.Config{Gates: []string{"merge", "apply", "deploy"}, SSOSession: "work", AWSPortal: "https://example.awsapps.com/start",
		Docs:    []config.Link{{Name: "Getting started", URL: "https://docs.example.com/docs/getting-started"}, {Name: "Error codes and what they mean", URL: "https://docs.example.com/docs/errors"}},
		Folders: []config.Folder{{Name: "All repos", Dir: "/tmp"}}, Apps: []string{"1Password", "Granola"},
		Launchers: []config.Launcher{{Name: "Support ticket", Match: `https://cases\.example\.com/c/\d+`, Dir: "/tmp", Prompt: "/investigate {link}"}}})
	m := NewMemory()
	frames := 2000
	if raceDetector {
		// Layout runs on one goroutine, so the race detector finds nothing here, and it made this test pass Go's
		// 10-minute limit on CI's Mac. CI runs all 2000 frames in a step without it.
		frames = 200
	}
	for i := 0; i < frames; i++ {
		var ss []live.SessionSnap
		for j := 0; j < r.Intn(14); j++ {
			lane := lanes[r.Intn(len(lanes))]
			s := chat(fmt.Sprintf("id%02d", r.Intn(18)), names[r.Intn(len(names))], lane, states[lane][r.Intn(len(states[lane]))], time.Duration(r.Intn(400000))*time.Second)
			s.Origin = []string{"person", "agent", "scheduled", "notify", "auto"}[r.Intn(5)]
			if r.Intn(4) == 0 {
				s.Tty = ""
			}
			if r.Intn(5) == 0 {
				s.Signing = true
			}
			if r.Intn(3) == 0 {
				p := pr(fmt.Sprintf("Org/r%d#%d", r.Intn(4), r.Intn(900)+1), func(p *github.PR) {
					p.Checks = []string{"pass", "fail", "pending", "none"}[r.Intn(4)]
					p.Review = []string{"APPROVED", "CHANGES_REQUESTED", "REVIEW_REQUIRED", ""}[r.Intn(4)]
					p.MergeState = []string{"CLEAN", "BEHIND", "BLOCKED", "UNKNOWN", "DIRTY"}[r.Intn(5)]
					p.Title = strings.Repeat("word ", r.Intn(25))
					p.Failing = []string{"lint", "unit tests and integration tests"}[:r.Intn(3)]
				})
				cmd := []string{fmt.Sprintf("gh pr merge %d --repo %s --squash", p.Number, p.Repo), fmt.Sprintf("gh pr comment %d --repo %s --body 'atlantis apply -p prod'", p.Number, p.Repo),
					"gh workflow run deploy.yml --repo Org/r1", "bash scripts/publish.sh --release"}[r.Intn(4)]
				s = withGate(s, cmd, &p)
			}
			if r.Intn(5) == 0 { // a reply that linked a run: waiting on you, on someone else, or yours to start on GitHub
				run := waitingFor([]string{"production", "pypi", "public registry", "customer-facing-production-eu-west"}[r.Intn(4)])
				run.Waiting[0].CanApprove = r.Intn(2) == 0
				run.Waiting[0].Bypass = !run.Waiting[0].CanApprove && r.Intn(2) == 0
				run.ReadAt = t0.Add(-time.Duration(r.Intn(600)) * time.Second)
				s = withRun(s, run)
			}
			if r.Intn(4) == 0 {
				s.Links = append(s.Links, live.LinkSnap{URL: fmt.Sprintf("https://sites.example.com/x/%d/index.html", r.Intn(30)), Kind: []string{"site", "artifact"}[r.Intn(2)], At: t0})
			}
			if lane == "stall" && r.Intn(2) == 0 {
				s.Limit = &model.Limit{At: t0, ResetsAt: t0.Add(time.Duration(r.Intn(200)) * time.Hour)}
			}
			s.Focused = r.Intn(8) == 0
			ss = append(ss, s)
		}
		snap := snapOf(ss...)
		for _, s := range ss {
			for _, g := range s.Gates {
				for _, p := range g.PRs {
					if p != nil {
						snap.PRs[p.Key] = *p
					}
				}
			}
		}
		if r.Intn(3) == 0 {
			snap.SSO = t0.Add(-time.Hour)
			snap.SSOUnsure = r.Intn(2) == 0
		}
		if r.Intn(2) == 0 {
			pct := r.Intn(101)
			snap.Usage = &live.Usage{Pct: pct, ResetsAt: t0.Add(time.Duration(r.Intn(300)) * time.Hour)}
		}
		for j := 0; j < r.Intn(20); j++ {
			snap.Closed = append(snap.Closed, live.ClosedSnap{ID: fmt.Sprintf("c%04d", j), Title: names[r.Intn(len(names))], Cwd: "/tmp", At: t0.Add(-time.Duration(r.Intn(1000)) * time.Minute)})
		}
		x := Input{Snap: snap, Now: t0.Add(time.Duration(r.Intn(100000)) * time.Second), Mem: m, Cfg: cfg, Away: r.Intn(10) == 0}
		if r.Intn(3) == 0 { // KEEP AWAKE running, ending at any minute of the next day
			x.AwakeUntil = x.Now.Add(time.Duration(1+r.Intn(24*60)) * time.Minute)
		}
		x.View = View{Name: views[r.Intn(len(views))], Page: r.Intn(3)}
		if x.View.Name == "pr" && len(snap.PRs) > 0 {
			for k := range snap.PRs {
				x.View.ID = k
			}
		}
		if x.View.Name == "plan" {
			for _, p := range plansOf(x) {
				x.View.ID = p.g.Gate.Cmd
			}
		}
		for idx, k := range Layout(x) {
			if (k.Hold != nil) != (k.HoldMs > 0) {
				t.Fatalf("frame %d key %d: hold %+v holdMs %d", i, idx, k.Hold, k.HoldMs)
			}
			if k.Hold != nil && (!holdKinds[k.Hold.Kind] || (k.Hold.Kind == "gate" && k.HoldMs != int(GateHold.Milliseconds()))) {
				t.Fatalf("frame %d key %d: hold %+v %d ms", i, idx, k.Hold, k.HoldMs)
			}
			if k.Tap != nil && !tapKinds[k.Tap.Kind] {
				t.Fatalf("frame %d key %d (%s): a tap of kind %q", i, idx, x.View.Name, k.Tap.Kind)
			}
			if k.Face.Away {
				continue
			}
			if _, over := render.Draw(k.Face); len(over) > 0 {
				t.Fatalf("frame %d key %d on %s: %+v does not draw: %+v", i, idx, x.View.Name, k.Face, over)
			}
		}
	}
}

// An extension adds a tile with one function and the grid names it.
func TestExtensionTile(t *testing.T) {
	RegisterTile("test-weather", TileFunc(func(in Input, n int) []Key {
		return []Key{{Face: face.Key{Kind: face.Flat, Name: "SUNNY"}, Ident: "weather"}}
	}))
	cfg := testCfg(t, config.Config{Grid: [][]string{
		{"chats", "chats", "chats", "allchats", "newchat"},
		{"aws", "commands", "plans", "prs", "usage"},
		{"docs", "sites", "artifacts", "test-weather", "more"},
	}})
	x := inp(t, snapOf(), NewMemory())
	x.Cfg = cfg
	if k := Layout(x)[13]; k.Face.Name != "SUNNY" {
		t.Fatalf("extension tile: %+v", k.Face)
	}
	if p := CheckGrid([][]string{{"chats", "nope"}}); len(p) == 0 {
		t.Fatal("CheckGrid took an unknown tile and a short grid")
	}
}

// A chat keeps every word of its own name when the key has room; only a name too long for the key is shortened, and
// two chats that would read the same are told apart.
func TestNamesStayWholeWhenTheyFit(t *testing.T) {
	cases := []struct{ name, title, want string }{
		{"review bot loop", "", "review bot loop"},
		{"bank linking audit", "", "bank linking audit"},
		{"", "support ticket 4471", "support ticket 4471"},
		{"", "Investigate why the invoice upload for the test account fails on the second retry", ""},
	}
	for _, c := range cases {
		s := chat("cc01", "", "decide", "ANSWER?", time.Minute)
		s.Name, s.NameSource, s.Title = c.name, "user", c.title
		if c.name == "" {
			s.NameSource = ""
		}
		got := DisplayName(s)
		if c.want != "" && got != c.want {
			t.Errorf("%q: want %q, got %q", c.name+c.title, c.want, got)
		}
		if c.want == "" && (got == "" || len(got) >= len(c.title)) {
			t.Errorf("a title too long for the key came back whole or empty: %q", got)
		}
		if !render.ChatNameFits(got) {
			t.Errorf("%q does not fit its key", got)
		}
	}
	a, b := chat("cc01", "", "decide", "ANSWER?", time.Minute), chat("cc02", "", "decide", "ANSWER?", 2*time.Minute)
	a.Name, a.NameSource, a.CaseSlug = "invoice parser", "user", "acme-4471"
	b.Name, b.NameSource, b.CaseSlug = "invoice parser", "user", "zeta-5120"
	names := distinctNames([]live.SessionSnap{a, b})
	if names["cc01"] == names["cc02"] {
		t.Errorf("two chats with one name read the same: %q", names["cc01"])
	}
}

// An infra PR whose plan is not applied is not counted as ready to merge, says APPLY FIRST, and its page leads to
// the plan the chat offered.
func TestAnUnappliedPlanIsNotReadyToMerge(t *testing.T) {
	infra := pr("o/platform#512")
	infra.Atlantis = &github.Atlantis{Projects: []github.AtlantisProject{{Dir: "prod-platform", Plan: "1 to add, 0 to change, 0 to destroy", Changes: true}}}
	infra.Ready = gates.Ready(&infra)
	if infra.Ready {
		t.Fatal("an unapplied plan counted as ready to merge")
	}
	c := withGate(chat("cc01", "platform prod role", "decide", "APPLY", time.Minute), "gh pr comment 512 --repo o/platform --body 'atlantis apply -p prod-platform'", &infra)
	s := snapOf(c)
	s.PRs[infra.Key] = infra
	home := Layout(inp(t, s, NewMemory()))
	for _, k := range home {
		if k.Ident == "prs" && k.Face.Name != "0" {
			t.Errorf("home counts the unapplied PR as one to merge: %q", k.Face.Name)
		}
	}
	in := inp(t, s, NewMemory())
	in.Cfg = testCfg(t, config.Config{Gates: []string{"merge", "apply"}})
	in.View = View{Name: "prs"}
	list := Layout(in)
	if list[2].Face.State != "APPLY FIRST" || list[2].Face.Lane != face.Quiet {
		t.Errorf("PR list: want APPLY FIRST first and grey (amber is for the ready ones), got %q lane %v", list[2].Face.State, list[2].Face.Lane)
	}
	in.View = View{Name: "pr", ID: infra.Key}
	page := Layout(in)
	if page[12].Hold != nil {
		t.Errorf("the merge key holds on an unapplied plan: %+v", page[12].Face)
	}
	if page[12].Face.State != "APPLY FIRST" {
		t.Errorf("merge key: want APPLY FIRST, got %q", page[12].Face.State)
	}
	if page[11].Tap == nil || page[11].Tap.View != "plan" || page[11].Face.Name != "PLAN TO APPLY" {
		t.Errorf("no way from the PR to its plan: %+v", page[11])
	}
}

// The AWS key never says EXPIRED in red when it could not ask AWS (offline, say).
func TestAWSKeyWhenItCannotCheck(t *testing.T) {
	s := snapOf()
	s.SSO, s.SSOUnsure = t0.Add(-time.Hour), true
	in := inp(t, s, NewMemory())
	in.Cfg = testCfg(t, config.Config{SSOSession: "work"})
	for _, k := range Layout(in) {
		if strings.HasPrefix(k.Ident, "aws") {
			if k.Face.State != "CAN'T CHECK" || k.Face.Lane == face.Stall {
				t.Fatalf("unsure sign-in drawn as %q lane %v", k.Face.State, k.Face.Lane)
			}
			return
		}
	}
	t.Fatal("no AWS key on home")
}

// A restarted deck draws before its first read of the sessions: the chat keys and seen marks the memory file
// brought back must survive that empty first frame (observed 2026-12-07: DOCS REFRESH moved from the second chat
// key to the first across a restart while it waited the whole time).
func TestARestartKeepsTheChatKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "spots.json")
	m := NewMemory()
	a, b := chat("0b8e5d9e-0000-4000-8000-000000000001", "docs refresh", "turn", "WAITING", 3*time.Hour), chat("0b8e5d9e-0000-4000-8000-000000000002", "ledger review", "turn", "WAITING", 2*time.Minute)
	Layout(inp(t, snapOf(a, b), m))
	before := m.Chats[a.ID]
	if err := m.Save(path); err != nil {
		t.Fatal(err)
	}
	m2 := Load(path)
	empty := snapOf()
	empty.Sources = map[string]live.SourceSnap{} // nothing read yet
	Layout(inp(t, empty, m2))
	b.Lane, b.State = "work", "WORKING" // the other chat went back to work while the deck restarted
	k := Layout(inp(t, snapOf(a, b), m2))
	if got, ok := m2.Chats[a.ID]; !ok || got != before {
		t.Fatalf("docs refresh moved from key %d to %d (present %v)", before, got, ok)
	}
	if k[before].Face.Name != DisplayName(a) {
		t.Fatalf("key %d shows %q", before, k[before].Face.Name)
	}
}

// A chat that finishes in the front tab while nobody is at the Mac has not been seen: it stays on the home row until
// someone is back and it has sat in front for SeenFront.
func TestAChatThatFinishesWhileAwayIsNotSeen(t *testing.T) {
	m := NewMemory()
	now := time.Date(2026, 12, 7, 23, 0, 0, 0, time.Local)
	c := chat("0b8e5d9e-0000-4000-8000-0000000000aa", "docs refresh", "work", "WORKING", time.Minute)
	c.Focused = true
	at := func(d time.Duration, idle time.Duration, s live.SessionSnap) {
		x := inp(t, snapOf(s), m)
		x.Now, x.IdleFor = now.Add(d), idle
		Layout(x)
	}
	at(0, 0, c) // you are there and the chat is working in front
	at(5*time.Second, 0, c)
	c.Lane, c.State, c.Since = "turn", "WAITING", now.Add(10*time.Minute)
	at(10*time.Minute, 9*time.Minute, c) // it finished while you were away (idle 9 minutes)
	at(10*time.Minute+5*time.Second, 9*time.Minute, c)
	if m.seen(c) {
		t.Fatal("marked seen while nobody was at the Mac")
	}
	if _, ok := m.Chats[c.ID]; !ok {
		t.Fatal("not on the home row while it waits unseen")
	}
	at(10*time.Minute+6*time.Second, 0, c) // you are back: the count starts
	at(10*time.Minute+9*time.Second, 0, c) // 3 s in front with you there
	if !m.seen(c) {
		t.Fatal("not seen after sitting in front while you were there")
	}
}

// A look does not clear a chat that is still stopped on you: a reply that asks you something, an
// offered command and an API error keep their keys and colours after you have seen them; a finished report that asks
// nothing leaves the row; a hold sets a chat aside until it changes.
func TestAChatStillStalledAfterALookStaysFlagged(t *testing.T) {
	asks := chat("aa01", "asks", "turn", "YOUR TURN", 10*time.Minute)
	asks.Ask = &ask.Result{}
	report := chat("aa02", "report", "turn", "YOUR TURN", 9*time.Minute)
	broken := chat("aa03", "broken", "stall", "API ERROR", 8*time.Minute)
	p := pr("ledgerly/api#42")
	offer := withGate(chat("aa04", "offer", "decide", "MERGE", 7*time.Minute), "gh pr merge 42 --repo ledgerly/api --squash", &p)
	s := snapOf(asks, report, broken, offer)
	m := NewMemory()
	Layout(inp(t, s, m))
	for _, c := range s.Sessions {
		m.MarkSeen(c, t0)
	}
	k := Layout(inp(t, s, m))
	row := strings.Join(idents(k, 0, 3), " ")
	for _, want := range []string{"chat:aa01", "chat:aa03", "chat:aa04"} {
		if !strings.Contains(row, want) && !strings.Contains(k[3].Face.State, "WAITING") {
			t.Fatalf("seen but still stalled, %s is neither in the row nor counted: row %q, ALL CHATS %q", want, row, k[3].Face.State)
		}
	}
	if strings.Contains(row, "chat:aa02") {
		t.Fatalf("a seen report stays in the row: %q", row)
	}
	all := inp(t, s, m)
	all.View = View{Name: "chats"}
	lanes := map[string]face.Lane{}
	for _, key := range Layout(all) {
		lanes[key.Ident] = key.Face.Lane
	}
	if lanes["chat:aa01"] != face.Turn || lanes["chat:aa03"] != face.Stall || lanes["chat:aa04"] != face.Decide || lanes["chat:aa02"] != face.Quiet {
		t.Fatalf("lanes after a look: %v", lanes)
	}

	// The hold sets the asking chat aside: grey, out of the row, and without a hold of its own.
	m.SetAside("aa01", asks, t0)
	k = Layout(inp(t, s, m))
	if strings.Contains(strings.Join(idents(k, 0, 3), " "), "chat:aa01") {
		t.Fatalf("a chat set aside stays in the row: %v", idents(k, 0, 3))
	}
	for _, key := range Layout(all) {
		if key.Ident == "chat:aa01" && (key.Face.Lane != face.Quiet || key.Hold != nil) {
			t.Fatalf("set aside: lane %v hold %+v", key.Face.Lane, key.Hold)
		}
	}
	// It comes back when it changes: it worked and asks again.
	s.Sessions[0].Since = t0.Add(time.Minute)
	x := inp(t, s, m)
	x.Now = t0.Add(2 * time.Minute)
	if !strings.Contains(strings.Join(idents(Layout(x), 0, 3), " "), "chat:aa01") {
		t.Fatalf("a chat set aside does not come back when it asks again")
	}
}

// A chat key that waits on you holds to set it aside; one that is working has no hold.
func TestAWaitingChatKeyHoldsToSetItAside(t *testing.T) {
	s := snapOf(chat("aa01", "waits", "turn", "YOUR TURN", time.Minute), chat("aa02", "works", "work", "WORKING", time.Minute))
	x := inp(t, s, NewMemory())
	x.View = View{Name: "chats"}
	for _, k := range Layout(x) {
		switch k.Ident {
		case "chat:aa01":
			if k.Hold == nil || k.Hold.Kind != "later" || k.Hold.Session != "aa01" || k.HoldMs != int(DoHold.Milliseconds()) {
				t.Fatalf("waiting chat: hold %+v %d", k.Hold, k.HoldMs)
			}
			if k.Face.HoldWord != "SET ASIDE" { // its face does not say what the hold does: the hold face must
				t.Fatalf("waiting chat: hold word %q, want SET ASIDE", k.Face.HoldWord)
			}
		case "chat:aa02":
			if k.Hold != nil {
				t.Fatalf("working chat has a hold: %+v", k.Hold)
			}
		}
	}
}

// MORE ends with the way off deckd's profile: a hold, with a tap that says so.
func TestMoreHasAWayBackToThePreviousProfile(t *testing.T) {
	x := inp(t, snapOf(), NewMemory())
	x.View = View{Name: "more"}
	var found *Key
	for p := 0; p < 4 && found == nil; p++ {
		x.View.Page = p
		for _, k := range Layout(x) {
			if k.Ident == "more:profile:back" {
				k := k
				found = &k
			}
		}
	}
	if found == nil {
		t.Fatal("no PREVIOUS PROFILE key on MORE")
	}
	if found.Face.Name != "PREVIOUS PROFILE" || found.Hold == nil || found.Hold.Kind != "profileBack" || found.HoldMs != int(DoHold.Milliseconds()) ||
		found.Tap == nil || found.Tap.Kind != "say" {
		t.Fatalf("PREVIOUS PROFILE: %+v", found)
	}
}
