package live

import (
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/topazoo/deckd/internal/engine/ask"
	"github.com/topazoo/deckd/internal/engine/gates"
	"github.com/topazoo/deckd/internal/engine/github"
	"github.com/topazoo/deckd/internal/engine/model"
)

// gatesOf parses the offered lines of a finished turn. A run a reply linked to is a deploy gate, which the deck reads
// from GitHub. Offers of other kinds (workflow runs, releases, SSO) come back raw: the deck checks nothing of them, and
// a hold types them into their chat as the chat wrote them.
func gatesOf(s *Session) []gates.Gate {
	var out []gates.Gate
	for _, o := range s.Model.Offers {
		switch o.Kind {
		case "merge", "apply":
			out = append(out, gates.Parse(o.Cmd))
		case "deployment":
			if g, ok := gates.RunGate(o.Repo, o.Ref, o.Cmd); ok {
				out = append(out, g)
			}
		default:
			out = append(out, gates.Gate{Kind: gates.Raw, Cmd: o.Cmd, Why: o.Kind})
		}
	}
	return out
}

// Snapshot is the deck's picture at one moment: plain values, safe to hand to layout and to write as JSON.
type Snapshot struct {
	At       time.Time             `json:"at"`
	Sources  map[string]SourceSnap `json:"sources"`
	Sessions []SessionSnap         `json:"sessions"`
	PRs      map[string]github.PR  `json:"prs"`
	Focus    Focus                 `json:"focus"`
	Signing  []Signing             `json:"signing"`
	SSO      time.Time             `json:"sso"`
	// SSOUnsure: the cached sign-in ended and AWS could not be asked whether it still works (offline, say).
	SSOUnsure bool         `json:"ssoUnsure,omitempty"`
	Usage     *Usage       `json:"usage"`
	Closed    []ClosedSnap `json:"closed"` // ended chats, newest first
}

// SourceSnap is a source's freshness.
type SourceSnap struct {
	At    time.Time `json:"at"`
	OK    bool      `json:"ok"`
	Error string    `json:"error,omitempty"`
	Stale bool      `json:"stale"`
}

// staleAfter: when each source's data stops being trusted on a key.
var staleAfter = map[string]time.Duration{
	"sessions": 30 * time.Second, "transcripts": 0, "procs": 6 * time.Second, "focus": 8 * time.Second,
	"agents": 3 * time.Minute, "github": 3 * time.Minute, "sso": 0, "usage": 15 * time.Minute,
}

// GateSnap is one offered command with its PR state and checks.
type GateSnap struct {
	Offer model.Offer         `json:"offer"`
	Gate  gates.Gate          `json:"gate"`
	PRs   []*github.PR        `json:"prs"` // one per key; nil when not read yet
	Check gates.Check         `json:"check"`
	Steps []gates.Check       `json:"steps,omitempty"`
	Heads map[string]string   `json:"heads,omitempty"` // the heads this picture showed, for gates.Run's Seen
	Run   *github.WorkflowRun `json:"run,omitempty"`   // a deploy gate's run, as GitHub last said; nil when not read yet
}

// LinkSnap is a link a session touched.
type LinkSnap struct {
	URL   string    `json:"url"`
	Kind  string    `json:"kind"`
	At    time.Time `json:"at"`
	Title string    `json:"title,omitempty"`
}

// FileSnap is a file a session wrote for you.
type FileSnap struct {
	Path string    `json:"path"`
	At   time.Time `json:"at"`
}

// SessionSnap is one session in the picture.
type SessionSnap struct {
	ID         string          `json:"id"`
	Pid        int             `json:"pid"`
	Tty        string          `json:"tty"`
	Name       string          `json:"name"`
	NameSource string          `json:"nameSource"`
	Kind       string          `json:"kind"`
	Status     string          `json:"status"`
	Version    string          `json:"version"` // the Claude Code it runs ("2.1.341"), from its registry entry
	Repo       string          `json:"repo"`
	Cwd        string          `json:"cwd"`
	Title      string          `json:"title"`
	FirstSeen  time.Time       `json:"firstSeen"`
	Lane       string          `json:"lane"`
	State      string          `json:"state"`
	Since      time.Time       `json:"since"`
	WaitMin    *float64        `json:"waitMin"`
	Background bool            `json:"background"`
	AtPrompt   bool            `json:"atPrompt"`    // waits at its prompt: keys typed into its tab go in (model's AtPrompt)
	BangRun    bool            `json:"bangRunning"` // a bang typed in it has not printed its output yet
	Question   *model.Question `json:"question"`
	Limit      *model.Limit    `json:"limit"`
	Error      *model.APIError `json:"error"`
	Todo       *model.Todo     `json:"todo"`
	Gates      []GateSnap      `json:"gates"`
	Planning   bool            `json:"planning"`
	PRs        []string        `json:"prs"`
	Jira       []string        `json:"jira"`
	Links      []LinkSnap      `json:"links"`
	Files      []FileSnap      `json:"files"`
	Threads    []model.Thread  `json:"threads"`
	CaseSlug   string          `json:"caseSlug"`
	Recap      *model.Recap    `json:"recap"`
	Ask        *ask.Result     `json:"ask"`
	LastText   string          `json:"lastText"`
	Activity   string          `json:"activity"`
	Context    int             `json:"contextTokens"`
	Model      string          `json:"model"`
	Focused    bool            `json:"focused"`
	Signing    bool            `json:"signing"` // a 1Password prompt this session's git is waiting on
	Origin     string          `json:"origin"`  // who started the latest turn: person, agent, scheduled, notify or auto
	ReadAt     time.Time       `json:"readAt"`
	Transcript bool            `json:"transcript"`
	LastBang   *model.Bang     `json:"lastBang"`
}

// SSOUntil is when the cached AWS sign-in ends (zero: none), without the copy Snapshot makes: the apps poller asks
// every second, to read the AWS roles again after a sign-in.
func (h *Hub) SSOUntil() time.Time {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.desk.SSOExpires
}

// Snapshot returns the current picture.
func (h *Hub) Snapshot() Snapshot {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.cfg.Now()
	snap := Snapshot{At: now, Sources: map[string]SourceSnap{}, PRs: make(map[string]github.PR, len(h.prs)),
		Focus: h.focus, Signing: append([]Signing(nil), h.desk.Signing...), SSO: h.desk.SSOExpires, SSOUnsure: h.desk.SSOUnsure}
	if h.usage != nil {
		u := *h.usage
		snap.Usage = &u
	}
	for k, s := range h.sources {
		st := staleAfter[k] > 0 && (s.At.IsZero() || now.Sub(s.At) > staleAfter[k])
		snap.Sources[k] = SourceSnap{At: s.At, OK: s.OK, Error: s.Error, Stale: st}
	}
	for k, v := range h.prs {
		snap.PRs[k] = v
	}
	for _, c := range h.closed {
		if _, live := h.sessions[c.ID]; !live {
			snap.Closed = append(snap.Closed, c)
		}
	}
	signingOf := map[string]bool{}
	for _, sg := range h.desk.Signing {
		if sg.Session != "" {
			signingOf[sg.Session] = true
		}
	}
	for _, id := range h.ids() {
		s := h.sessions[id]
		snap.Sessions = append(snap.Sessions, h.sessionSnap(s, now, signingOf[id]))
	}
	return snap
}

func (h *Hub) sessionSnap(s *Session, now time.Time, signing bool) SessionSnap {
	m := s.Model
	status := s.Reg.Status
	if status == "" && s.Agent != nil {
		status = firstOf(s.Agent.Status, s.Agent.State)
	}
	gs := h.gateSnaps(s, now)
	v := viewWithout(m, mootCmds(gs), status, now)
	if v.Lane == model.LaneTurn && now.Sub(m.EndedAt) < h.cfg.TurnDebounce {
		// The turn has not stayed finished for TurnDebounce yet: the key keeps its working look a moment longer.
		v = model.View{Lane: model.LaneWork, State: "WORKING", Since: m.EndedAt, Background: v.Background}
	}
	cwd := firstOf(s.Reg.Cwd, m.Cwd)
	out := SessionSnap{ID: s.ID(), Pid: s.Reg.Pid, Tty: s.Tty, Name: s.Reg.Name, NameSource: s.Reg.NameSource, Kind: s.Reg.Kind,
		Status: status, Version: s.Reg.Version, Repo: filepath.Base(cwd), Cwd: cwd, Title: m.Title, FirstSeen: s.FirstSeen, Lane: v.Lane,
		State: v.State, Since: v.Since, Background: v.Background || s.Reg.Kind == "background", Question: m.Question,
		AtPrompt: m.AtPrompt(status, now), BangRun: m.BangRunning(),
		Limit: m.Limit, Error: m.Error, Todo: m.Todo, Planning: m.Planning, CaseSlug: m.CaseSlug, Recap: m.Recap,
		Activity: m.Activity, Context: m.ContextTokens, Model: m.Model, Signing: signing, ReadAt: s.ReadAt,
		Transcript: s.Path != "", LastBang: m.LastBang, Origin: m.LastOrigin.String()}
	if cwd == "" {
		out.Repo = ""
	}
	if r := []rune(m.LastText); len(r) > 1200 {
		out.LastText = string(r[len(r)-1200:])
	} else {
		out.LastText = m.LastText
	}
	if signing {
		out.Lane, out.State, out.Since = model.LaneDecide, "SIGN", now
	}
	if (v.Lane == model.LaneDecide || v.Lane == model.LaneTurn) && !v.Since.IsZero() {
		w := now.Sub(v.Since).Minutes()
		out.WaitMin = &w
	}
	if v.Lane == model.LaneTurn || v.Lane == model.LaneDecide {
		if m.Recap != nil {
			out.Ask = ask.Ask(m.Recap.Text)
		}
		if out.Ask == nil {
			out.Ask = ask.AskAtEnd(m.LastText)
		}
		if out.Ask == nil && m.Asked != nil {
			a := *m.Asked // an earlier question still open after a turn you did not start
			out.Ask = &a
		}
	}
	if h.focus.App == "Terminal" && s.Tty != "" && s.Tty == h.focus.Tty {
		out.Focused = true
	}
	out.Gates = gs
	type kt struct {
		k  string
		at time.Time
	}
	sorted := func(xs []kt) []string {
		sort.Slice(xs, func(i, j int) bool { return xs[i].at.After(xs[j].at) })
		o := make([]string, len(xs))
		for i, x := range xs {
			o[i] = x.k
		}
		return o
	}
	var prs, jira []kt
	for k, v := range m.PRs {
		prs = append(prs, kt{k, v.At})
	}
	for k, at := range m.Jira {
		jira = append(jira, kt{k, at})
	}
	out.PRs, out.Jira = sorted(prs), sorted(jira)
	for u, l := range m.Links {
		out.Links = append(out.Links, LinkSnap{URL: u, Kind: l.Kind, At: l.At, Title: m.Titles[u]})
	}
	sort.Slice(out.Links, func(i, j int) bool { return out.Links[i].At.After(out.Links[j].At) })
	for p, at := range m.Files {
		out.Files = append(out.Files, FileSnap{Path: p, At: at})
	}
	sort.Slice(out.Files, func(i, j int) bool { return out.Files[i].At.After(out.Files[j].At) })
	for _, t := range m.Threads {
		out.Threads = append(out.Threads, t)
	}
	sort.Slice(out.Threads, func(i, j int) bool { return out.Threads[i].At.After(out.Threads[j].At) })
	return out
}

func firstOf(vs ...string) string {
	for _, v := range vs {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// gateSnaps checks each command the session's finished turn offered against what GitHub last said about its PRs.
func (h *Hub) gateSnaps(s *Session, now time.Time) []GateSnap {
	m := s.Model
	var out []GateSnap
	for _, g := range gatesOf(s) {
		gs := GateSnap{Gate: g, Heads: map[string]string{}}
		for _, o := range m.Offers {
			if o.Cmd == g.Cmd {
				gs.Offer = o
				break
			}
		}
		if g.Kind == gates.Deploy {
			if r, ok := h.runs[g.RunKey()]; ok {
				rr := r
				gs.Run = &rr
			}
			gs.Check = gates.PreflightDeploy(gs.Run)
			out = append(out, gs)
			continue
		}
		prs := map[string]github.PR{}
		for _, k := range g.Keys() {
			if p, ok := h.prs[k]; ok {
				pp := p
				gs.PRs = append(gs.PRs, &pp)
				prs[k] = p
				gs.Heads[k] = p.HeadOid
			} else {
				gs.PRs = append(gs.PRs, nil)
			}
		}
		if g.Kind == gates.Batch {
			gs.Check, gs.Steps = gates.PreflightBatch(g, prs, now)
		} else {
			var p *github.PR
			if len(gs.PRs) > 0 {
				p = gs.PRs[0]
			}
			gs.Check = gates.Preflight(g, p, now)
		}
		out = append(out, gs)
	}
	return out
}

// moot reports whether an offered command asks nothing of you any more: its PR is already merged or closed, or
// Atlantis has already applied it (for a batch, every step).
func moot(g GateSnap) bool {
	if g.Gate.Kind == gates.Deploy { // a run asks nothing of you unless GitHub says it waits for your approval
		return g.Check.Refusal != ""
	}
	done := func(word string) bool { return word == "MERGED" || word == "CLOSED" || word == "APPLIED" }
	if g.Gate.Kind == gates.Batch {
		if len(g.Steps) == 0 {
			return false
		}
		for _, st := range g.Steps {
			if !done(st.Refusal) {
				return false
			}
		}
		return true
	}
	return done(g.Check.Refusal)
}

// mootCmds lists the offered commands that are moot, by their text.
func mootCmds(gs []GateSnap) map[string]bool {
	var out map[string]bool
	for _, g := range gs {
		if moot(g) {
			if out == nil {
				out = map[string]bool{}
			}
			out[g.Gate.Cmd] = true
		}
	}
	return out
}

// viewWithout is the session's view with the moot offers left out, so a chat whose only offer is already done (a PR
// merged by hand or elsewhere) no longer lights as a decision for you.
func viewWithout(m *model.Session, moot map[string]bool, status string, now time.Time) model.View {
	if len(moot) == 0 {
		return m.View(status, now)
	}
	mm := *m
	mm.Offers = nil
	for _, o := range m.Offers {
		if !moot[o.Cmd] {
			mm.Offers = append(mm.Offers, o)
		}
	}
	return mm.View(status, now)
}
