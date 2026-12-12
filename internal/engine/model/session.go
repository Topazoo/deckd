// Package model keeps what the deck knows about one Claude Code session, built line by line from its transcript.
//
// Ported from the deck's JavaScript engine (engine/sessions.mjs, 2026-12-07), whose turn rules came from the author's
// earlier Go daemon:
//   - main thread only: not a sidechain and no agentId
//   - a turn ends on a system record with subtype "turn_duration" or an assistant record with stop_reason "end_turn"
//   - a usage limit is an API error whose error is "rate_limit" (or whose text says so); the reset time is read from
//     "resets 4:30pm (America/Los_Angeles)" or "resets Sep 14 at 9pm (America/Los_Angeles)"
//   - "[Request interrupted by user" ends the turn without arming a wait
//   - AskUserQuestion and ExitPlanMode block until their tool_result arrives
//   - who started a turn: turnOrigin, or the older origin.kind; task notifications continue the turn that started them
//
// Added for the deck: offered "! " commands in the turn's last text, PR links, Slack threads, Jira keys, artifact and
// site links with their titles, TodoWrite progress, context size, API errors other than limits, Claude Code's own
// recap (away_summary), and the bang commands the person typed.
package model

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/topazoo/deckd/internal/engine/ask"
)

// Origin is who started a turn: the latest prompt's sender. Every prompt sets it, isMeta ones included.
type Origin int

const (
	Person    Origin = iota // the person, at the composer
	Agent                   // a peer message from another agent, an SDK caller or Claude Code itself
	Scheduled               // a /loop or cron fire
	Notify                  // a task report: background work Claude started has finished
	Auto                    // Claude Code continuing by itself after a usage limit reset
	Unknown                 // no prompt read: a deck start read only part of a turn longer than it reads
)

// String names an origin for the snapshot: person, agent, scheduled, notify or auto.
func (o Origin) String() string {
	switch o {
	case Agent:
		return "agent"
	case Scheduled:
		return "scheduled"
	case Notify:
		return "notify"
	case Auto:
		return "auto"
	case Unknown:
		return "unknown"
	}
	return "person"
}

var turnOrigins = map[string]Origin{"human": Person, "scheduled": Scheduled, "auto_continuation": Auto, "peer": Agent, "sdk": Agent, "system": Agent, "coordinator": Agent, "task_notification": Notify}
var originKinds = map[string]Origin{"human": Person, "auto-continuation": Auto, "peer": Agent, "coordinator": Agent, "task-notification": Notify}

// originOf reads who sent a user record, from turnOrigin or else origin.kind; known is false when neither names one.
func originOf(e *record) (origin Origin, known bool) {
	if e.TurnOrigin != "" {
		origin, known = turnOrigins[e.TurnOrigin]
	}
	if !known && e.Origin != nil {
		origin, known = originKinds[e.Origin.Kind]
	}
	return origin, known
}

const interrupted = "[Request interrupted by user"

// Limits on what one session keeps, so a long day does not grow memory without end.
const (
	maxLastText = 16 << 10 // the end of the last reply: offered commands and the ask live there
	maxPerMap   = 200      // PRs, links, Jira keys, threads, files: the newest are kept
)

type Turn struct {
	Origin    Origin
	StartedAt time.Time
}

type QItem struct {
	Q, Header string
	Options   []string
	Multi     bool
}

type Question struct {
	Tool  string
	At    time.Time
	Items []QItem
}

type Limit struct {
	At, ResetsAt time.Time // ResetsAt zero when the text gave no reset time
	Text         string
}

type APIError struct {
	At   time.Time
	Text string
	Kind string // Claude Code's error field: "server_error", "authentication_failed", "invalid_request"...
}

// Offer is a "! " command line Claude left for you at the end of a turn, or a link to a GitHub Actions run (kind
// deployment: the deck asks GitHub whether the run waits for your approval).
type Offer struct {
	Kind  string // merge, apply, approve, deploy, release, sso, script, command, deployment
	Verb  string // MERGE, APPLY, APPROVE, RUN, RELEASE, SIGN IN
	Ref   string // PR number, workflow, tag or profile, as the line gave it
	Repo  string
	Extra string
	Cmd   string    // the line without "! "
	At    time.Time // when a reply first offered it
}

type PRRef struct {
	Repo   string
	Number int
	URL    string
	At     time.Time
}

type Link struct {
	URL, Kind string
	At        time.Time
}

type Thread struct {
	Channel, TS string
	At          time.Time
	Sent        bool
}

type Todo struct {
	Done, Total int
	Now         string
	At          time.Time
}

type Recap struct {
	Text string
	At   time.Time
}

type Bang struct {
	Cmd string
	At  time.Time
}

type pendingCall struct {
	name  string
	input map[string]json.RawMessage
}

// Session is the transcript state of one session. It is fed one line at a time and is not safe for concurrent use.
type Session struct {
	ID          string
	Title       string
	CustomTitle bool
	Cwd, Branch string
	Model       string
	Planning    bool

	Turn               *Turn // open turn, nil between turns
	EndedAt            time.Time
	EndReason          string // done, limit, aborted
	LastOrigin         Origin
	LastPromptAt       time.Time
	LastPersonPromptAt time.Time
	FirstPrompt        string

	Question *Question
	Limit    *Limit
	Error    *APIError
	// Asked is what a finished turn's reply asked of you while you have not answered it (AskAtEnd). It holds through
	// turns you did not start (a task report, a peer, a /loop fire) until your prompt, a bang or a local slash command.
	Asked      *ask.Result
	AskedAt    time.Time
	LastText   string
	LastTextAt time.Time
	Offers     []Offer
	Activity   string
	Recap      *Recap
	LastBang   *Bang
	BangDoneAt time.Time // when the last bang's output came back: its <bash-stdout> or <bash-stderr> line
	AnsweredAt time.Time // the person ran a bang or a local slash command after the last turn ended: that answers it

	PRs      map[string]PRRef     // "owner/repo#n"
	Threads  map[string]Thread    // "C123:ts"
	Jira     map[string]time.Time // key -> last seen
	Links    map[string]Link      // url
	Titles   map[string]string    // artifact url -> title
	Files    map[string]time.Time // reports and pages this session wrote
	CaseSlug string

	Todo          *Todo
	ContextTokens int
	Compactions   int

	Lines    int // lines fed
	BadLines int // lines that were not JSON

	pending map[string]pendingCall
	// bg is background work Claude started (a shell run in the background, an async agent) whose report has not come:
	// task id -> when it started.
	bg map[string]time.Time
	// awaitFrom is the start of your last turn while it ended with background work it started still running.
	awaitFrom time.Time
	// reports: the last turn was Claude's answer to the report that finished that work, the real end of your turn.
	reports bool
}

// New returns an empty session.
func New(id string) *Session {
	s := &Session{ID: id}
	s.init()
	return s
}

func (s *Session) init() {
	id := s.ID
	*s = Session{ID: id, LastOrigin: Person}
	s.PRs, s.Threads, s.Jira, s.Links = map[string]PRRef{}, map[string]Thread{}, map[string]time.Time{}, map[string]Link{}
	s.Titles, s.Files, s.pending = map[string]string{}, map[string]time.Time{}, map[string]pendingCall{}
	s.bg = map[string]time.Time{}
}

// Merge takes what an earlier part of the same transcript mentioned: its PRs, links and their titles, Slack threads,
// Jira keys and files. A deck start reads only the end of a transcript, so a restart forgot 58 of 68 PRs and most
// links (audit 2026-12-08); the rest is read in the background into another session and merged here. Both reads went
// through the same parser, so nothing is checked again. What this session holds stays unless the earlier read saw it
// later, each map keeps its newest maxPerMap, and the turn's state is not touched.
func (s *Session) Merge(o *Session) {
	for k, v := range o.PRs {
		if old, ok := s.PRs[k]; !ok || old.At.Before(v.At) {
			s.PRs[k] = v
		}
	}
	for k, v := range o.Links {
		if old, ok := s.Links[k]; !ok || old.At.Before(v.At) {
			s.Links[k] = v
		}
	}
	for k, v := range o.Threads {
		if old, ok := s.Threads[k]; !ok {
			s.Threads[k] = v
		} else if old.At.Before(v.At) {
			v.Sent = v.Sent || old.Sent
			s.Threads[k] = v
		}
	}
	for k, v := range o.Jira {
		if old, ok := s.Jira[k]; !ok || old.Before(v) {
			s.Jira[k] = v
		}
	}
	for k, v := range o.Files {
		if old, ok := s.Files[k]; !ok || old.Before(v) {
			s.Files[k] = v
		}
	}
	for len(s.PRs) > maxPerMap {
		oldestPR(s.PRs)
	}
	for len(s.Links) > maxPerMap {
		oldestLink(s.Links)
	}
	for len(s.Threads) > maxPerMap {
		oldestThread(s.Threads)
	}
	for len(s.Jira) > maxPerMap {
		oldestTime(s.Jira)
	}
	for len(s.Files) > maxPerMap {
		oldestTime(s.Files)
	}
	for u, t := range o.Titles {
		if _, ok := s.Links[u]; ok && s.Titles[u] == "" {
			s.Titles[u] = t
		}
	}
}

// ResetPending starts the session again: its transcript was truncated or replaced.
func (s *Session) ResetPending() { s.init() }

// Feed reads one transcript line.
func (s *Session) Feed(line []byte) {
	s.Lines++
	var e record
	if err := json.Unmarshal(line, &e); err != nil {
		s.BadLines++
		return
	}
	s.apply(&e)
}

var (
	slackTools = regexp.MustCompile(`slack_(read_thread|send_message|read_channel|send_message_draft|schedule_message)$`)
	urlRx      = regexp.MustCompile(`https://(?:claude\.ai/artifact/[\w-]+|notes\.granola\.ai/d/[\w-]+|[\w-]+\.slack\.com/archives/[\w/]+|[\w-]+\.atlassian\.net/[\w\-./?=]+|app\.usepylon\.com/[\w\-./?=]+)`)
	hostURL    = regexp.MustCompile(`https://([\w-]+(?:\.[\w-]+)+)/[\w\-./#]+`)
	projectKey = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,9}$`)
	prRx       = regexp.MustCompile(`https://github\.com/([\w.-]+/[\w.-]+)/pull/(\d+)`)
	urlTail    = regexp.MustCompile(`[.,)]+$`)
	invRx      = regexp.MustCompile(`investigations/([\w.-]+)`)
	pageFile   = regexp.MustCompile(`(?i)\.(md|pdf|html|csv|png)$`)
	artURL     = regexp.MustCompile(`https://claude\.ai/artifact/[\w-]+`)
	artTitle   = regexp.MustCompile(`\\?"title\\?"\s*:\s*\\?"([^"\\]{1,80})`)
	recapTail  = regexp.MustCompile(`\s*\((turn off|disable) recaps in /config\)\s*$`)
	bangRx     = regexp.MustCompile(`(?s)<bash-input>(.*?)</bash-input>`)
)

// The hosts of your team sites and docs, and your ticket projects, come from the settings: main sets them once at
// start, before any chat is read (SetLinkHosts, SetJiraKeys).
var (
	hostKinds = map[string]string{} // host -> "site" or "docs"
	jiraRx    *regexp.Regexp        // nil: tickets are not looked for
)

// SetLinkHosts names the hosts of your team sites and docs pages, so a link a chat mentions on one of them shows on
// TEAM SITES (or counts as a docs page). A host in both lists counts as a site.
func SetLinkHosts(sites, docs []string) {
	m := map[string]string{}
	for kind, hosts := range map[string][]string{"docs": docs} {
		for _, h := range hosts {
			if h = strings.ToLower(strings.TrimSpace(h)); h != "" {
				m[h] = kind
			}
		}
	}
	for _, h := range sites {
		if h = strings.ToLower(strings.TrimSpace(h)); h != "" {
			m[h] = "site"
		}
	}
	hostKinds = m
}

// SetJiraKeys names your ticket projects ("SHIP" finds SHIP-1234). Keys that are not capitals and digits are left
// out; none turns ticket finding off.
func SetJiraKeys(keys []string) {
	var ok []string
	for _, k := range keys {
		if projectKey.MatchString(k) {
			ok = append(ok, k)
		}
	}
	if len(ok) == 0 {
		jiraRx = nil
		return
	}
	jiraRx = regexp.MustCompile(`\b(` + strings.Join(ok, "|") + `)-\d{2,6}\b`)
}

func linkKind(url string) string {
	switch {
	case strings.Contains(url, "claude.ai/artifact"):
		return "artifact"
	case strings.Contains(url, "notes.granola.ai"):
		return "meeting"
	case strings.Contains(url, ".slack.com/"):
		return "slack"
	case strings.Contains(url, ".atlassian.net/"):
		return "jira"
	case strings.Contains(url, "usepylon"):
		return "pylon"
	}
	if m := hostURL.FindStringSubmatch(url); m != nil {
		if k, ok := hostKinds[strings.ToLower(m[1])]; ok {
			return k
		}
	}
	return "link"
}

// from is where a text harvest reads came from.
type from int

const (
	fromChat   from = iota // the chat's own words, and the inputs of its tool calls
	fromOutput             // a command's output: a site link cut short by the script is left out (siteStub)
	fromFile               // a file's contents being written: no links, as test code makes them up
)

// fileTools write a file's contents from their input.
var fileTools = map[string]bool{"Write": true, "Edit": true, "MultiEdit": true, "NotebookEdit": true}

// opensArtifact reports whether an artifacts tool's result names an artifact the chat made or opened. A listing names
// every artifact there is: one added 62 keys to ARTIFACTS (audit 2026-12-08).
func opensArtifact(tool string) bool {
	switch strings.TrimPrefix(tool, "mcp__claude-artifacts__") {
	case "publish_version", "publish_files", "edit_version", "create_from_type", "read_artifact", "get_artifact", "read_shared_artifact":
		return true
	}
	return false
}

// siteStub reports whether a site link in a command's output looks cut short by a script's clipped text or fixed-width
// columns: its last part has no file extension and no closing slash. Such stubs open a missing page; on a week of
// chats the rule left out 11 of 14 dead links and none of 49 live ones (audit 2026-12-08). A folder a script prints
// without its slash is left out too; the chat's own words still list it.
func siteStub(u string) bool {
	return !strings.HasSuffix(u, "/") && !strings.Contains(u[strings.LastIndex(u, "/")+1:], ".")
}

func (s *Session) harvest(text string, at time.Time, src from) {
	if text == "" {
		return
	}
	for _, m := range prRx.FindAllStringSubmatch(text, -1) {
		n := atoi(m[2])
		if n > 0 {
			s.PRs[m[1]+"#"+m[2]] = PRRef{Repo: m[1], Number: n, URL: m[0], At: at}
		}
	}
	if jiraRx != nil {
		for _, m := range jiraRx.FindAllString(text, -1) {
			s.Jira[m] = at
		}
	}
	add := func(m string) {
		u := urlTail.ReplaceAllString(m, "")
		if src == fromOutput && linkKind(u) == "site" && siteStub(u) {
			return
		}
		s.Links[u] = Link{URL: u, Kind: linkKind(u), At: at}
	}
	if src == fromFile {
		add = func(string) {}
	}
	for _, m := range urlRx.FindAllString(text, -1) {
		add(m)
	}
	if len(hostKinds) > 0 {
		for _, m := range hostURL.FindAllStringSubmatch(text, -1) {
			switch hostKinds[strings.ToLower(m[1])] {
			case "docs":
				add(m[0]) // a docs link keeps its #section
			case "site":
				u, _, _ := strings.Cut(m[0], "#")
				add(u)
			}
		}
	}
	trimMaps(s)
}

func atoi(d string) int {
	n := 0
	for _, c := range d {
		if c < '0' || c > '9' || n > 1e8 {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}

func (s *Session) apply(e *record) {
	at := parseTime(e.Timestamp)
	if e.Cwd != "" {
		s.Cwd = e.Cwd
	}
	if e.GitBranch != "" {
		s.Branch = e.GitBranch
	}
	switch e.Type {
	case "ai-title":
		if !s.CustomTitle && e.AITitle != "" {
			s.Title = e.AITitle
		}
		return
	case "custom-title":
		if e.CustomTitle != "" {
			s.Title, s.CustomTitle = e.CustomTitle, true
		}
		return
	case "permission-mode":
		s.Planning = e.PermissionMode == "plan"
		return
	case "pr-link":
		if e.PRNumber > 0 && e.PRRepository != "" {
			s.PRs[e.PRRepository+"#"+itoa(e.PRNumber)] = PRRef{Repo: e.PRRepository, Number: e.PRNumber, URL: e.PRURL, At: at}
		}
		return
	}
	main := !e.IsSidechain && e.AgentID == ""
	if e.Type == "system" {
		if !main {
			return
		}
		switch e.Subtype {
		case "turn_duration":
			s.endTurn(at, "done")
		case "compact_boundary":
			s.Compactions++
		case "away_summary":
			// Claude Code's own recap, written about 3 minutes after a turn ends unanswered: what the session is
			// doing and what it needs next, in plain words.
			if t := stringOf(e.Content); t != "" {
				s.Recap = &Recap{Text: strings.TrimSpace(recapTail.ReplaceAllString(t, "")), At: at}
			}
		case "scheduled_task_fire":
			s.Turn, s.LastOrigin = &Turn{Origin: Scheduled, StartedAt: at}, Scheduled
		case "local_command":
			s.answer(at)
		}
		return
	}
	if e.Type == "attachment" {
		if main && e.Attachment != nil {
			s.attach(e.Attachment)
		}
		return
	}
	m := e.Message
	if m == nil || !main {
		return
	}
	switch e.Type {
	case "assistant":
		s.assistant(e, m, at)
	case "user":
		s.user(e, m, at)
	}
}

func (s *Session) assistant(e *record, m *message, at time.Time) {
	if m.Usage != nil {
		s.ContextTokens = m.Usage.Input + m.Usage.CacheRead + m.Usage.CacheCreate
	}
	if m.Model != "" && m.Model != "<synthetic>" {
		s.Model = m.Model
	}
	content := blocks(m.Content)
	for _, b := range content {
		if b.Type != "tool_use" {
			continue
		}
		in := object(b.Input)
		s.pending[b.ID] = pendingCall{name: b.Name, input: in}
		if s.Turn == nil && (s.EndedAt.IsZero() || at.After(s.EndedAt)) {
			s.Turn = &Turn{Origin: s.LastOrigin, StartedAt: at} // work resumed after a stop hook, or the tail began mid-turn
		}
		s.Activity = activity(b.Name, in)
		switch b.Name {
		case "ExitPlanMode":
			s.Question = &Question{Tool: b.Name, At: at, Items: []QItem{{Q: "Approve the plan?", Header: "Plan", Options: []string{"Approve", "Keep planning"}}}}
		case "AskUserQuestion":
			s.Question = &Question{Tool: b.Name, At: at, Items: questions(in)}
		case "TodoWrite":
			if t := todos(in, at); t != nil {
				s.Todo = t
			}
		}
		if slackTools.MatchString(b.Name) {
			ch := str(in, "channel_id")
			if ch == "" {
				ch = str(in, "channel")
			}
			ts := firstOf(str(in, "thread_ts"), str(in, "message_ts"), str(in, "ts"))
			if ch != "" {
				sent := strings.Contains(b.Name, "send") || strings.Contains(b.Name, "schedule")
				s.Threads[ch+":"+ts] = Thread{Channel: ch, TS: ts, At: at, Sent: sent}
			}
		}
		inputText := string(b.Input)
		if fileTools[b.Name] {
			s.harvest(inputText, at, fromFile)
		} else {
			s.harvest(inputText, at, fromChat)
		}
		if mm := invRx.FindStringSubmatch(inputText); mm != nil {
			s.CaseSlug = mm[1]
		}
		if b.Name == "Write" {
			if p := str(in, "file_path"); pageFile.MatchString(p) {
				s.Files[p] = at
			}
		}
	}
	if e.IsAPIErrorMessage || m.Model == "<synthetic>" {
		t := textOf(m.Content)
		if strings.Contains(string(e.Error), "rate_limit") || limitText.MatchString(t) {
			l := &Limit{At: at, ResetsAt: ResetTime(t, at), Text: clip(t, 160)}
			// A task report or a /loop fire that runs into the same limit again does not start a new stop.
			if old := s.Limit; old != nil && (old.ResetsAt.IsZero() || at.Before(old.ResetsAt)) {
				l.At = old.At
				if l.ResetsAt.IsZero() {
					l.ResetsAt = old.ResetsAt
				}
			}
			s.Limit = l
			s.endTurn(at, "limit")
		} else {
			var kind string
			_ = json.Unmarshal(e.Error, &kind) // a string in every error record read (2026-11-24 to 12-08); else ""
			s.Error = &APIError{At: at, Text: clip(t, 160), Kind: kind}
		}
		return
	}
	// Real output: the session is working again, so a usage limit is over (before its reset time too: the limit no
	// longer applies). Until then the limit holds through task reports and /loop fires that run into it.
	s.Limit = nil
	if t := textOf(m.Content); t != "" {
		if len(t) > maxLastText {
			t = t[len(t)-maxLastText:]
		}
		s.LastText, s.LastTextAt, s.Error = t, at, nil
		s.harvest(t, at, fromChat)
	}
	if m.StopReason == "end_turn" {
		s.endTurn(at, "done")
	}
}

var limitText = regexp.MustCompile(`(?i)hit your (weekly|individual spend|session) limit|out of usage credits|usage limit`)

func (s *Session) user(e *record, m *message, at time.Time) {
	bs := blocks(m.Content)
	results := false
	for _, b := range bs {
		if b.Type == "tool_result" {
			results = true
			break
		}
	}
	if results {
		for _, b := range bs {
			if b.Type != "tool_result" {
				continue
			}
			p, ok := s.pending[b.ToolUseID]
			if ok && (p.name == "AskUserQuestion" || p.name == "ExitPlanMode") {
				s.Question = nil
			}
			delete(s.pending, b.ToolUseID)
			rt := stringOf(b.Content)
			if rt == "" {
				rt = textOf(b.Content)
			}
			switch {
			case ok && p.name == "Bash":
				s.harvest(rt, at, fromOutput)
			case ok && opensArtifact(p.name):
				s.harvest(rt, at, fromChat)
			}
			// An artifact's title: from the publish call's own input, else from the result next to its URL.
			if ok && opensArtifact(p.name) && rt != "" {
				url := artURL.FindString(rt)
				title := firstOf(str(p.input, "title"), str(p.input, "artifact_title"))
				if title == "" {
					if mm := artTitle.FindStringSubmatch(rt); mm != nil {
						title = mm[1]
					}
				}
				if url != "" && title != "" {
					s.Titles[url] = title
				}
			}
		}
		if id := bgTaskOf(e.ToolUseResult); id != "" {
			for old, a := range s.bg {
				if at.Sub(a) > bgKeep {
					delete(s.bg, old) // a server run in the background never reports
				}
			}
			s.bg[id] = at
		}
		return
	}
	if e.IsCompactSummary {
		s.Compactions++
		return
	}
	// isMeta marks prompts Claude Code wrote rather than the person: a /loop fire, a peer message, auto-continue. Those
	// carry an origin and are read as prompts; other isMeta lines (reminders, caveats, a skill's body) are not prompts.
	origin, known := originOf(e)
	if e.IsMeta && !known {
		return
	}
	t := strings.TrimSpace(textOf(m.Content))
	if strings.HasPrefix(t, "<bash-stdout>") || strings.HasPrefix(t, "<bash-stderr>") {
		s.BangDoneAt = at // a bang's <bash-input> line comes as it starts, this one as it ends (BangRunning)
	}
	if strings.HasPrefix(t, interrupted) {
		s.endTurn(at, "aborted")
		return
	}
	// A bang command the person typed in the session. It is their own action, not a prompt: the turn state does not move,
	// but an offered command you have now run yourself is no longer waiting for the deck.
	if strings.HasPrefix(t, "<bash-input>") {
		if mm := bangRx.FindStringSubmatch(t); mm != nil {
			cmd := strings.TrimSpace(mm[1])
			s.LastBang = &Bang{Cmd: clip(cmd, 400), At: at}
			kept := s.Offers[:0]
			for _, o := range s.Offers {
				if !sameCommand(o.Cmd, cmd) {
					kept = append(kept, o)
				}
			}
			s.Offers = kept
		}
		s.answer(at)
		return
	}
	// A local slash command (/model, /config ...) is the person's own action too; Claude Code starts no model turn for it.
	if !known && (strings.HasPrefix(t, "<command-name>") || strings.HasPrefix(t, "<command-message>")) {
		s.answer(at)
		return
	}
	if (known && origin == Notify) || (!known && strings.HasPrefix(t, "<task-notification>")) {
		s.reported(t)
		s.LastOrigin = Notify
		if s.Turn == nil {
			s.Turn = &Turn{Origin: Notify, StartedAt: at}
		}
		return
	}
	if !known {
		if t == "" || strings.HasPrefix(t, "<") {
			return
		}
		origin = Person
	}
	s.LastOrigin = origin
	if origin == Person && s.FirstPrompt == "" {
		s.FirstPrompt = clip(t, 200)
	}
	s.Turn = &Turn{Origin: origin, StartedAt: at}
	s.LastPromptAt = at
	if origin == Person {
		s.LastPersonPromptAt = at
		s.Error, s.Recap, s.Asked = nil, nil, nil
		s.awaitFrom, s.reports = time.Time{}, false // a report on work from before this prompt is news, not your turn
		// The output of a bang comes next to the bang, tagged as your prompt: Claude Code hands it to Claude, which
		// replies in a turn of yours (2026-10-20 to 12-07: 1,278 of 1,293 such lines were followed by Claude's output, a
		// median 3.5 s later). It is not a request to go on, so a usage limit waits for Claude's next real output, and
		// the commands the chat offered still wait too. A prompt you type moves the chat on: they are done with.
		if !strings.HasPrefix(t, "<bash-stdout>") && !strings.HasPrefix(t, "<bash-stderr>") {
			s.Limit, s.Offers = nil, nil
		}
	}
}

// answer records the person's own action in the session (a bang or a local slash command). After a finished turn it answers
// that turn: the offered commands and Claude Code's recap of what it needed are done with, and the key stops asking.
func (s *Session) answer(at time.Time) {
	if s.Error != nil && at.After(s.Error.At) {
		s.Error = nil // you have seen it: a /login, or anything you ran after it
	}
	if s.Turn == nil && !s.EndedAt.IsZero() && at.After(s.EndedAt) {
		s.AnsweredAt, s.Recap, s.Asked = at, nil, nil // a bang drops only the command it ran (above); the others still wait
	}
}

// noteAsk records what the reply that ended a turn asks you, if anything; a reply that asks nothing leaves an earlier
// question open.
func (s *Session) noteAsk(at time.Time) {
	if r := ask.AskAtEnd(s.LastText); r != nil {
		s.Asked, s.AskedAt = r, at
	}
}

// Answered reports whether the person answered the last finished turn themselves with a bang or a local slash command. It
// holds until the next turn ends, so the key does not light again in the moment before Claude replies to a bang.
func (s *Session) Answered() bool { return !s.AnsweredAt.IsZero() && s.AnsweredAt.After(s.EndedAt) }

func (s *Session) endTurn(at time.Time, reason string) {
	if reason == "done" && s.EndReason == "done" && s.Turn == nil {
		// Claude Code writes a final reply as two records, the thinking and then the text, and both end the turn:
		// the commands are in the second (86 of 296 offered commands in 7 days were lost reading only the first).
		if !s.Answered() {
			s.addOffers(offersIn(s.LastText), at)
			s.noteAsk(at)
		}
		s.EndedAt = at
		return
	}
	// Text from before this turn began is the last reply's: its commands are not this reply's to offer.
	fresh := s.Turn == nil || !s.LastTextAt.Before(s.Turn.StartedAt)
	t := s.Turn
	s.Turn = nil
	s.EndedAt = at
	s.EndReason = reason
	if reason == "done" && fresh {
		s.addOffers(offersIn(s.LastText), at)
		s.noteAsk(at)
	}
	s.noteWait(t, reason)
}

// bgKeep is how long background work is kept waiting for its report.
const bgKeep = 24 * time.Hour

// noteWait follows background work your turn started. Your turn still ends YOUR TURN: he acted before the work's
// report on 175 of 336 such turn ends in 7 days. When the last of that work reports and Claude's answer to it ends,
// that answer is the real end of your turn and lights YOUR TURN too (reports); he acted next on 58 of 90 of them,
// and the deck showed every one grey UPDATED (audit 2026-12-08).
func (s *Session) noteWait(t *Turn, reason string) {
	s.reports = false
	if t == nil || reason != "done" {
		return
	}
	switch {
	case t.Origin == Person:
		s.awaitFrom = time.Time{}
		if s.openSince(t.StartedAt) {
			s.awaitFrom = t.StartedAt
		}
	case t.Origin == Notify && !s.awaitFrom.IsZero() && !s.openSince(s.awaitFrom):
		s.awaitFrom, s.reports = time.Time{}, true
	}
}

// openSince reports whether background work started at or after from has not reported.
func (s *Session) openSince(from time.Time) bool {
	for _, a := range s.bg {
		if !a.Before(from) {
			return true
		}
	}
	return false
}

// reported ends the background work a task report finished. Each <task-notification> names its task and, once the
// work is over, a final status; a monitor's events carry none and leave it running.
func (s *Session) reported(text string) {
	for _, n := range strings.Split(text, "<task-notification>")[1:] {
		id, status := tagIn(n, "task-id"), tagIn(n, "status")
		if id != "" && status != "" && status != "running" && status != "pending" {
			delete(s.bg, id)
		}
	}
}

// tagIn is the text of the first <tag>...</tag> in s, trimmed, or "".
func tagIn(s, tag string) string {
	i := strings.Index(s, "<"+tag+">")
	if i < 0 {
		return ""
	}
	s = s[i+len(tag)+2:]
	j := strings.Index(s, "</"+tag+">")
	if j < 0 {
		return ""
	}
	return strings.TrimSpace(s[:j])
}

// attach reads what Claude Code adds into a running turn: a background task's state, or a task report queued for it.
func (s *Session) attach(a *attachment) {
	switch a.Type {
	case "task_status":
		if a.TaskID != "" && a.Status != "running" && a.Status != "pending" {
			delete(s.bg, a.TaskID)
		}
	case "queued_command":
		if p := strings.TrimSpace(textOf(a.Prompt)); strings.HasPrefix(p, "<task-notification>") {
			s.reported(p)
		}
	}
}

// bgTaskOf is the task id of background work a tool call started, from Claude Code's note on its result: a shell's
// backgroundTaskId, or an async agent's agentId. Most results are not that, and are not decoded twice.
func bgTaskOf(raw json.RawMessage) string {
	if !bytes.Contains(raw, []byte(`"backgroundTaskId"`)) && !bytes.Contains(raw, []byte(`"async_launched"`)) {
		return ""
	}
	var r struct {
		BackgroundTaskID string `json:"backgroundTaskId"`
		IsAsync          bool   `json:"isAsync"`
		Status           string `json:"status"`
		AgentID          string `json:"agentId"`
	}
	if json.Unmarshal(raw, &r) != nil {
		return ""
	}
	if r.BackgroundTaskID != "" {
		return r.BackgroundTaskID
	}
	if r.IsAsync && r.Status == "async_launched" {
		return r.AgentID
	}
	return ""
}

// offerKeep is how long an offered command waits when nothing else ends it: your prompt, its PR merging or closing,
// or a bang that runs it.
const offerKeep = 24 * time.Hour

// addOffers adds a reply's commands to those still waiting. A turn you did not start (a Stop hook's follow-up, a
// task report, a /loop fire, a peer) often does not repeat what an earlier reply offered, and that command still
// waits for you: 20 of 137 turns in 7 days lost theirs when each reply replaced the last (audit 2026-12-08).
func (s *Session) addOffers(more []Offer, at time.Time) {
	kept := s.Offers[:0:0]
	seen := map[string]bool{}
	for _, o := range s.Offers {
		if at.Sub(o.At) < offerKeep {
			kept = append(kept, o)
			seen[cmdKey(o.Cmd)] = true
		}
	}
	for _, o := range more {
		if !seen[cmdKey(o.Cmd)] {
			seen[cmdKey(o.Cmd)] = true
			o.At = at
			kept = append(kept, o)
		}
	}
	s.Offers = kept
}

// offerKinds are the "! " lines the deck offers on a key. Merges and applies hold through the deck's own checks (gates
// package); the others are copied, or typed into their chat on a hold. A run a reply links to is offered too
// (RunLinksIn).
var offerKinds = []struct {
	kind, verb string
	rx         *regexp.Regexp
}{
	{"merge", "MERGE", regexp.MustCompile(`\bgh pr merge\s+(\d+)(?:.*?(?:--repo|-R)\s+([\w.-]+/[\w.-]+))?`)},
	{"apply", "APPLY", regexp.MustCompile(`\bgh pr comment\s+(\d+)(?:.*?(?:--repo|-R)\s+([\w.-]+/[\w.-]+))?.*atlantis apply(?:\s+-d\s+(\S+))?`)},
	{"approve", "APPROVE", regexp.MustCompile(`\bgh pr review\s+(\d+)(?:.*?(?:--repo|-R)\s+([\w.-]+/[\w.-]+))?.*--approve`)},
	{"deploy", "RUN", regexp.MustCompile(`\bgh workflow run\s+(\S+)(?:.*?(?:--repo|-R)\s+([\w.-]+/[\w.-]+))?`)},
	{"release", "RELEASE", regexp.MustCompile(`\bgh release create\s+(\S+)(?:.*?(?:--repo|-R)\s+([\w.-]+/[\w.-]+))?`)},
	{"sso", "SIGN IN", regexp.MustCompile(`\baws sso login(?:.*?--(?:profile|sso-session)\s+(\S+))?`)},
	{"script", "RUN", regexp.MustCompile(`\bbash\s+(\S+\.sh)\b.*--(apply|merge|release|publish|run)\b`)},
}

// OffersIn finds the commands a reply leaves you to run: lines that start with "! " (in a code block or not), and
// "`! command`" anywhere in a line, in a bullet or a sentence. A command none of offerKinds matches is kept as a
// plain "command": the deck never runs it, only copies it into its chat. Each command is listed once.
func OffersIn(text string) []Offer {
	var out []Offer
	seen := map[string]bool{}
	add := func(cmd string) {
		cmd = strings.TrimSpace(cmd)
		key := cmdKey(cmd)
		if !isCommand(cmd) || seen[key] {
			return
		}
		seen[key] = true
		out = append(out, offerOf(cmd))
	}
	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		l := strings.TrimSpace(lines[i])
		if strings.HasPrefix(l, "! ") {
			// A whole line: a command split with backslashes goes on to the next lines.
			cmd := l[2:]
			indent := lines[i][:len(lines[i])-len(strings.TrimLeft(lines[i], " \t"))]
			for strings.HasSuffix(cmd, `\`) && i+1 < len(lines) {
				i++
				cmd = strings.TrimSpace(strings.TrimSuffix(cmd, `\`)) + " " + strings.TrimSpace(lines[i])
			}
			// A heredoc's lines are part of the command (seen 2026-12-09: a branch protection PUT with its JSON
			// below it; the deck kept the first line, so it copied a broken command and never saw it run).
			if ends := heredocs(cmd); len(ends) > 0 {
				if body, next, ok := heredocBody(lines, i+1, ends, indent); ok {
					cmd += "\n" + body
					i = next - 1
				}
			}
			add(cmd)
			continue
		}
		for _, span := range codeSpans(l) {
			if strings.HasPrefix(span, "! ") {
				add(span[2:])
			}
		}
	}
	return out
}

// isCommand says whether the words after "! " start like a command (a program, a path, a variable or a subshell),
// not a warning in bold or a bare "!".
func isCommand(cmd string) bool {
	if cmd == "" {
		return false
	}
	c := cmd[0]
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || strings.IndexByte("~/.(", c) >= 0
}

// offerOf names a command by the first of offerKinds it matches, or as a plain command.
func offerOf(cmd string) Offer {
	for _, k := range offerKinds {
		if m := k.rx.FindStringSubmatch(cmd); m != nil {
			o := Offer{Kind: k.kind, Verb: k.verb, Cmd: cmd}
			if len(m) > 1 {
				o.Ref = m[1]
			}
			if len(m) > 2 {
				o.Repo = m[2]
			}
			if len(m) > 3 {
				o.Extra = m[3]
			}
			return o
		}
	}
	return Offer{Kind: "command", Verb: "RUN", Cmd: cmd}
}

// codeSpans gives the text inside each code span of a line, by Markdown's rule: a run of backticks opens a span that
// the next run of the same length closes; a run with no match is plain text.
func codeSpans(line string) []string {
	var out []string
	run := func(i int) int { // the end of the run of backticks that starts at i
		j := i
		for j < len(line) && line[j] == '`' {
			j++
		}
		return j
	}
	for i := 0; i < len(line); {
		if line[i] != '`' {
			i++
			continue
		}
		open := run(i)
		n, closed := open-i, false
		for k := open; k < len(line); {
			if line[k] != '`' {
				k++
				continue
			}
			end := run(k)
			if end-k == n {
				out = append(out, strings.TrimSpace(line[open:k]))
				i, closed = end, true
				break
			}
			k = end
		}
		if !closed {
			i = open
		}
	}
	return out
}

func trimMaps(s *Session) {
	if len(s.PRs) > maxPerMap {
		oldestPR(s.PRs)
	}
	if len(s.Links) > maxPerMap {
		oldestLink(s.Links)
	}
	if len(s.Jira) > maxPerMap {
		oldestTime(s.Jira)
	}
}

func oldestPR(m map[string]PRRef) {
	var k string
	var t time.Time
	for kk, v := range m {
		if k == "" || v.At.Before(t) {
			k, t = kk, v.At
		}
	}
	delete(m, k)
}

func oldestLink(m map[string]Link) {
	var k string
	var t time.Time
	for kk, v := range m {
		if k == "" || v.At.Before(t) {
			k, t = kk, v.At
		}
	}
	delete(m, k)
}

func oldestThread(m map[string]Thread) {
	var k string
	var t time.Time
	for kk, v := range m {
		if k == "" || v.At.Before(t) {
			k, t = kk, v.At
		}
	}
	delete(m, k)
}

func oldestTime(m map[string]time.Time) {
	var k string
	var t time.Time
	for kk, v := range m {
		if k == "" || v.Before(t) {
			k, t = kk, v
		}
	}
	delete(m, k)
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	// Cut on a rune boundary.
	for n > 0 && n < len(s) && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n]
}

func normSpace(s string) string { return strings.Join(strings.Fields(s), " ") }

// cmdKey is a command as the deck compares it: lines split with a backslash joined, and each run of spaces and line
// ends one space. The bang you type keeps the backslashes that the deck's copy of the offer joined.
func cmdKey(s string) string { return normSpace(continued.ReplaceAllString(s, " ")) }

var continued = regexp.MustCompile(`\\\r?\n`)

// head is a command's first line, with the lines it continues with a backslash: for a heredoc, the command line.
func head(s string) string {
	l, _, _ := strings.Cut(continued.ReplaceAllString(s, " "), "\n")
	return normSpace(l)
}

// sameCommand says whether the bang you ran is a command a chat offered. A command with a heredoc is the same when its
// command line is: you may have changed what it feeds in before you ran it.
func sameCommand(offered, ran string) bool {
	if cmdKey(offered) == cmdKey(ran) {
		return true
	}
	h := head(offered)
	return len(heredocs(h)) > 0 && h == head(ran)
}

var heredocRx = regexp.MustCompile(`<<-?[ \t]*(?:'([^'\n]+)'|"([^"\n]+)"|\\?([A-Za-z_][A-Za-z0-9_]*))`)

// heredocs gives the word that ends each heredoc a command line opens, in order: "cat <<'EOF'" gives EOF. A
// here-string (<<<) opens none.
func heredocs(line string) []string {
	var out []string
	for _, m := range heredocRx.FindAllStringSubmatchIndex(line, -1) {
		if m[0] > 0 && line[m[0]-1] == '<' {
			continue
		}
		for g := 1; g <= 3; g++ { // the word in single quotes, in double quotes, or bare
			if m[2*g] >= 0 {
				out = append(out, line[m[2*g]:m[2*g+1]])
				break
			}
		}
	}
	return out
}

// IsHeredocCommand says whether a command of more than one line is a command line and the heredocs it opens, each
// to its end word, with nothing after them: the one shape of command on more than one line that the deck copies.
func IsHeredocCommand(cmd string) bool {
	lines := strings.Split(cmd, "\n")
	if len(lines) < 2 {
		return false
	}
	ends := heredocs(lines[0])
	if len(ends) == 0 {
		return false
	}
	_, next, ok := heredocBody(lines, 1, ends, "")
	return ok && next == len(lines)
}

// heredocBody reads what a command's heredocs feed it: from lines[from], each heredoc up to the line that holds only
// its end word, end lines included. It gives the lines, the index after the last, and false when a heredoc does not
// end before the text or a code fence does. A reply indents a command in a list; its heredoc loses that indent too.
func heredocBody(lines []string, from int, ends []string, indent string) (string, int, bool) {
	var body []string
	i := from
	for _, end := range ends {
		for {
			if i >= len(lines) || strings.HasPrefix(strings.TrimSpace(lines[i]), "```") {
				return "", from, false
			}
			l := strings.TrimRight(strings.TrimPrefix(lines[i], indent), " \t\r")
			body = append(body, l)
			i++
			if strings.TrimSpace(l) == end {
				break
			}
		}
	}
	return strings.Join(body, "\n"), i, true
}

func firstOf(vs ...string) string {
	for _, v := range vs {
		if v != "" {
			return v
		}
	}
	return ""
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
