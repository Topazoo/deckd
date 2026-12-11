// Package media draws the README's pictures of the deck from invented scenes, through the real layout, renderer and
// runtime, with a fixed clock. `go run ./cmd/deckd-media` writes them to docs/media. Run it again after changing a
// face: the package's test fails while a committed picture no longer matches what the code draws.
//
// Every name in a scene is invented. A scene is plain data (the settings, the chats, the pull requests, the apps), so
// a new picture is a new Scene in Stills or a new Clip in Clips.
package media

import (
	"strings"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/engine/gates"
	"github.com/topazoo/deckd/internal/engine/github"
	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/engine/model"
	"github.com/topazoo/deckd/internal/layout"
)

// T0 is the scenes' clock: every age on a key counts from it. Pictures are drawn in UTC, so they are the same on
// every machine.
var T0 = time.Date(2026, 3, 4, 10, 30, 0, 0, time.UTC)

// Login is the GitHub login the scenes' deck runs as: its pull requests are yours.
const Login = "octo"

// Scene is one picture: the settings, what the deck reads, and the page it shows.
type Scene struct {
	Name     string // the file's name, without .png
	Alt      string // what the picture shows, for the README
	Settings string // the settings file, as JSON
	Snap     live.Snapshot
	Apps     apps.State
	View     layout.View
}

// Input is what the layout draws the scene from.
func (s Scene) Input() (layout.Input, error) {
	cfg, err := config.Parse([]byte(s.Settings))
	if err != nil {
		return layout.Input{}, err
	}
	gates.SetMe(Login)
	return layout.Input{Snap: s.Snap, Now: T0, View: s.View, Mem: layout.NewMemory(), Cfg: cfg, Apps: s.Apps}, nil
}

// everything is the settings of a deck with the tools a busy developer turns on.
const everything = `{
  "browser": "Chrome",
  "ssoSession": "work",
  "aws": {"roles": ["dev-admin", "prod-read"]},
  "slack": {"team": "T0EXAMPLE1"},
  "tools": ["atlantis", "aws", "slack"],
  "gates": ["merge", "apply", "run", "deploy"]
}`

// chat is an open chat waiting in a lane and state, in that state since ago before T0.
func chat(id, name, repo, lane, state string, ago time.Duration) live.SessionSnap {
	return live.SessionSnap{ID: id, Pid: 4000 + len(id), Name: name, NameSource: "user", Lane: lane, State: state,
		Tty: "ttys0" + id[len(id)-2:], Status: "idle", Version: "2.1.341", Repo: repo, Cwd: "/Users/you/code/" + repo,
		Since: T0.Add(-ago), FirstSeen: T0.Add(-ago - time.Hour), Origin: "person", ReadAt: T0}
}

// pr is one of your pull requests, ready to merge unless a change says otherwise.
func pr(repo string, n int, title string, change ...func(*github.PR)) github.PR {
	key := repo + "#" + itoa(n)
	p := github.PR{Key: key, Repo: repo, Number: n, Title: title, State: "OPEN", Author: Login, Mergeable: "MERGEABLE",
		Checks: "pass", Review: "APPROVED", MergeState: "CLEAN", HeadOid: strings.Repeat("a1b2c3d4", 5), ReadAt: T0,
		URL: "https://github.com/" + repo + "/pull/" + itoa(n)}
	for _, c := range change {
		c(&p)
	}
	gates.SetMe(Login) // a pull request is ready only when it is yours
	p.Ready = gates.Ready(&p)
	return p
}

// offering is chat s with the command a reply left it, read as the engine reads it; p is the pull request it merges.
func offering(s live.SessionSnap, cmd string, p *github.PR) live.SessionSnap {
	g := gates.Parse(cmd)
	o := model.Offer{Kind: g.Kind, Cmd: cmd}
	if os := model.OffersIn("! " + cmd); len(os) > 0 {
		o = os[0]
	}
	gs := live.GateSnap{Gate: g, Offer: o, Heads: map[string]string{}}
	if p != nil {
		gs.PRs = []*github.PR{p}
		gs.Heads[p.Key] = p.HeadOid
		s.PRs = append(s.PRs, p.Key)
	}
	s.Gates = append(s.Gates, gs)
	return s
}

// linking is chat s whose reply linked a GitHub Actions run waiting for your approval of env.
func linking(s live.SessionSnap, repo string, id int64, env string) live.SessionSnap {
	link := "https://github.com/" + repo + "/actions/runs/" + itoa(int(id))
	o := model.RunLinksIn(link)[0]
	g, _ := gates.RunGate(o.Repo, o.Ref, o.Cmd)
	r := &github.WorkflowRun{Key: github.RunKey(repo, id), Repo: repo, ID: id, Name: "release", Status: "waiting",
		HeadSha: "f00dfeed", URL: link, ReadAt: T0, Waiting: []github.Waiting{{EnvID: 7, Env: env, CanApprove: true}}}
	s.Gates = append(s.Gates, live.GateSnap{Gate: g, Offer: o, Run: r, Check: gates.PreflightDeploy(r)})
	return s
}

func snapOf(prs []github.PR, ss ...live.SessionSnap) live.Snapshot {
	fresh := map[string]live.SourceSnap{}
	for _, k := range []string{"sessions", "transcripts", "procs", "focus", "agents", "github", "sso", "usage"} {
		fresh[k] = live.SourceSnap{At: T0, OK: true}
	}
	m := map[string]github.PR{}
	for _, p := range prs {
		m[p.Key] = p
	}
	five := 31
	return live.Snapshot{At: T0, Sources: fresh, Sessions: ss, PRs: m, SSO: T0.Add(7 * time.Hour),
		Usage: &live.Usage{Pct: 42, Five: &five, ResetsAt: T0.Add(50 * time.Hour), FiveResetsAt: T0.Add(2 * time.Hour), At: T0}}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

// busyDay is the deck of a developer with five chats open: one asks to approve a release, one to merge its pull
// request, one waits for your next prompt, two work or sit idle.
func busyDay() (live.Snapshot, apps.State) {
	export := pr("acme/ledger", 640, "feat(export): CSV export of the ledger")
	search := pr("acme/search", 88, "fix(index): rebuild on schema change", func(p *github.PR) { p.Checks = "pending"; p.Review = "" })
	release := linking(chat("s1", "release 4.2", "widgets", "decide", "APPROVE", time.Minute), "acme/widgets", 9100200300, "prod")
	merge := offering(chat("s2", "ledger export", "ledger", "decide", "MERGE", 14*time.Minute),
		"gh pr merge 640 --repo acme/ledger --squash", &export)
	docs := chat("s3", "docs refresh", "docs", "turn", "YOUR TURN", 2*time.Minute)
	work := chat("s4", "search index", "search", "work", "WORKING", 6*time.Minute)
	work.Status = "busy"
	work.PRs = []string{search.Key}
	idle := chat("s5", "billing api", "billing", "quiet", "IDLE", 3*time.Hour)
	st := apps.State{
		Slack:  apps.Slack{Running: true, Badge: "3"},
		MacMic: apps.MacMic{Volume: 70, Known: true},
		AWS: apps.AWS{At: T0, Roles: []apps.Role{{Profile: "dev-admin", OK: true, At: T0},
			{Profile: "prod-read", OK: true, At: T0}}},
	}
	for i, t := range []string{"Pull request 640", "Ledger export design", "Release checklist", "Search dashboards"} {
		st.Browser.Tabs = append(st.Browser.Tabs, apps.Tab{App: "Google Chrome", Window: "1", ID: itoa(i + 1), Title: t,
			URL: "https://example.com/" + itoa(i+1)})
	}
	st.Browser.Browsers = []apps.BrowserRead{{App: "Google Chrome", Running: true, At: T0}}
	return snapOf([]github.PR{export, search}, release, merge, docs, work, idle), st
}

// Stills are the README's still pictures.
func Stills() []Scene {
	snap, st := busyDay()
	return []Scene{
		{Name: "home", Alt: "The home screen: three chats waiting on you, the commands they left, pull requests, AWS, Claude usage and the desk's apps",
			Settings: everything, Snap: snap, Apps: st, View: layout.View{Name: "home"}},
		{Name: "commands", Alt: "COMMANDS: an approval a release waits for, and a merge a chat asked for",
			Settings: everything, Snap: snap, Apps: st, View: layout.View{Name: "commands"}},
		{Name: "pr", Alt: "A pull request's page: its checks, its review, and the key that merges it on a hold",
			Settings: everything, Snap: snap, Apps: st, View: layout.View{Name: "pr", ID: "acme/ledger#640"}},
		{Name: "starter", Alt: "Home with no tools turned on: chats, commands, pull requests, Claude usage, the mic and the camera",
			Settings: `{}`, Snap: snap, Apps: st, View: layout.View{Name: "home"}},
		{Name: "chats", Alt: "ALL CHATS: a chat in each state, from a question waiting on you to one that sits idle",
			Settings: everything, Snap: everyState(snap), Apps: st, View: layout.View{Name: "chats"}},
		{Name: "call", Alt: "A Zoom call's page: mic, camera, sharing the screen, the hand, leaving on a hold, and the call's window",
			Settings: everything, Snap: snap, Apps: inCall(st), View: layout.View{Name: "call"}},
	}
}

// everyState adds to a day's chats one that asks you a question and one an API error stopped, so ALL CHATS has a chat
// in every state.
func everyState(snap live.Snapshot) live.Snapshot {
	snap.Sessions = append(append([]live.SessionSnap(nil), snap.Sessions...),
		chat("s6", "auth refactor", "auth", "decide", "ANSWER?", 3*time.Minute),
		chat("s7", "data migration", "warehouse", "stall", "API ERROR", 9*time.Minute))
	return snap
}

// inCall is the desk in a Zoom call of twelve minutes, mic and camera on.
func inCall(st apps.State) apps.State {
	st.Call = apps.Call{App: "zoom", Mic: "on", Cam: "on", Hand: "down", Share: "off", Leave: true, Since: T0.Add(-12 * time.Minute)}
	return st
}

// Clips are the README's animations.
func Clips() []Clip {
	snap, st := busyDay()
	home := Scene{Settings: everything, Snap: snap, Apps: st, View: layout.View{Name: "home"}}
	answered := func(id string) func(s *Scene) { // the chat's command is done: it asks nothing now
		return func(s *Scene) {
			s.Snap.Sessions = append([]live.SessionSnap(nil), s.Snap.Sessions...)
			for i, c := range s.Snap.Sessions {
				if c.ID == id {
					c.Gates = nil
					c.Lane, c.State, c.Since = "turn", "YOUR TURN", T0.Add(8*time.Second)
					s.Snap.Sessions[i] = c
				}
			}
		}
	}
	merged := func(s *Scene) { // GitHub says the pull request merged, and the chat that asked is done
		answered("s2")(s)
		prs := map[string]github.PR{}
		for k, p := range s.Snap.PRs {
			if k == "acme/ledger#640" {
				p.State, p.Ready = "MERGED", false
			}
			prs[k] = p
		}
		s.Snap.PRs = prs
	}
	review := home // the chat asks to merge a pull request nobody has approved yet
	review.Snap.Sessions = append([]live.SessionSnap(nil), home.Snap.Sessions...)
	waiting := pr("acme/ledger", 640, "feat(export): CSV export of the ledger", func(p *github.PR) { p.Review = "REVIEW_REQUIRED" })
	review.Snap.PRs = map[string]github.PR{waiting.Key: waiting}
	review.Snap.Sessions[1] = offering(chat("s2", "ledger export", "ledger", "decide", "MERGE", 14*time.Minute),
		"gh pr merge 640 --repo acme/ledger --squash", &waiting)
	review.Snap.Sessions = review.Snap.Sessions[1:2]
	return []Clip{
		{Name: "approve", Alt: "Approving a release a chat linked to: COMMANDS, a hold on the approval, APPROVED IN THE CHAT",
			Scene: home,
			Steps: []Step{
				{Wait: 1500 * time.Millisecond, Down: 7}, // COMMANDS
				{Wait: 150 * time.Millisecond, Up: 7},
				{Wait: 2 * time.Second, Down: 3}, // the approval, once it has shown 1.5 s
				{Wait: 1500 * time.Millisecond, Up: 3},
				{Wait: 1500 * time.Millisecond, Change: answered("s1")},
				{Wait: 3 * time.Second}, // the words go, and the merge moves up into their place
			},
			Result: func(a layout.Action, hold bool) layout.Outcome {
				if hold {
					return layout.Outcome{OK: true, Word: "APPROVED", Lines: []string{"APPROVED", "IN THE CHAT"}}
				}
				return layout.Outcome{OK: true}
			},
		},
		{Name: "merge", Alt: "Merging a pull request: PRS TO MERGE, the pull request, a hold on its merge key, MERGED IN THE CHAT, back to the list",
			Scene: home,
			Steps: []Step{
				{Wait: 1500 * time.Millisecond, Down: 9}, // PRS TO MERGE
				{Wait: 150 * time.Millisecond, Up: 9},
				{Wait: 1500 * time.Millisecond, Down: 3}, // the pull request
				{Wait: 150 * time.Millisecond, Up: 3},
				{Wait: 2 * time.Second, Down: 13}, // HOLD 1 SECOND TO MERGE IN CHAT
				{Wait: 1500 * time.Millisecond, Up: 13, Change: merged},
				{Wait: 4 * time.Second},
			},
			Result: func(a layout.Action, hold bool) layout.Outcome {
				if hold {
					return layout.Outcome{OK: true, Word: "MERGED", Lines: []string{"MERGED", "IN THE CHAT"}}
				}
				return layout.Outcome{OK: true}
			},
		},
		{Name: "refused", Alt: "A hold the deck refuses: the merge waits for a review, so the key says why and nothing runs",
			Scene: review,
			Steps: []Step{
				{Wait: 1500 * time.Millisecond, Down: 7}, // COMMANDS
				{Wait: 150 * time.Millisecond, Up: 7},
				{Wait: 2 * time.Second, Down: 3}, // the merge
				{Wait: 1500 * time.Millisecond, Up: 3},
				{Wait: 3 * time.Second},
			},
		},
		picturesClip(),
	}
}
