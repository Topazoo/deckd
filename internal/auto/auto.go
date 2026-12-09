// Package auto approves a colleague's pull requests on your behalf while you have it on.
//
// It approves a pull request only when all of these hold: it is open and ready (not a draft); the colleague named
// in the settings opened it, in one of the organisations named there; nobody's approval makes it approved already;
// you have not approved its latest commit; and the review bot's latest verdict comment says "approve" and was
// posted after that commit was pushed (the repository's activity log says when; a commit's own date can be older).
// Anything it cannot read, or reads as something else, means no.
//
// Each approval is pinned to the commit that was checked (the review API's commit_id), the head is read again just
// before, and the approval is read back from GitHub's answer. Every approval is logged before and after it runs. It
// is off until a hold on the deck turns it on, turns itself off after the hours set, and stops after maxApprovals
// approvals in one turn-on in case something is wrong.
package auto

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/topazoo/deckd/internal/config"
)

const (
	onEvery      = 2 * time.Minute  // how often it reads GitHub while on
	offEvery     = 10 * time.Minute // while off: often enough for the page to show what it would approve
	maxApprovals = 10               // in one turn-on; then it turns itself off
)

// Status is what auto-approve makes of one pull request.
type Status string

const (
	Approve  Status = "approve"  // it approves this one while on
	Mine     Status = "mine"     // you approved its latest commit
	Approved Status = "approved" // approved already, by someone
	Waiting  Status = "waiting"  // no bot verdict since the latest push
	Comment  Status = "comment"  // the bot's latest verdict is a comment
	Changes  Status = "changes"  // the bot asks for changes
	Unknown  Status = "unknown"  // something could not be read; never approved
)

// PR is one of their open pull requests.
type PR struct {
	Key    string `json:"key"` // owner/repo#123
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Title  string `json:"title"`
	URL    string `json:"url"`
	Head   string `json:"head"`
	Status Status `json:"status"`
}

// Approval is one approval it made.
type Approval struct {
	PR  string    `json:"pr"`
	SHA string    `json:"sha"`
	At  time.Time `json:"at"`
}

// State is what the deck shows.
type State struct {
	Enabled  bool       // the settings name a colleague
	Name     string     // the words for them on keys
	Hours    int        // how long a hold turns it on for
	On       bool       // approving now
	Until    time.Time  // when it turns itself off
	PRs      []PR       // their open pull requests at the last read
	Approved []Approval // made in this turn-on
	Stopped  string     // why it turned itself off early, if it did
	Err      string     // the last read failed: a word for the key
	At       time.Time  // the last read
	Search   string     // the GitHub search for their pull requests, for a link to all of them
}

// Runner runs a program without a shell and returns its standard output.
type Runner func(ctx context.Context, name string, args ...string) ([]byte, error)

// Log records an approval about to run (phase "start", ok nil) and what it did (phase "end").
type Log func(phase, target string, cmd []string, ok *bool, word, out string)

// saved is what survives a restart: until when it is on, and what it approved in this turn-on.
type saved struct {
	Until    time.Time  `json:"until"`
	Approved []Approval `json:"approved"`
	Stopped  string     `json:"stopped,omitempty"`
}

// Watcher reads their pull requests and approves the ones that qualify while on.
type Watcher struct {
	cfg  config.AutoApprove
	gh   string
	run  Runner
	path string // the file that keeps saved
	log  Log
	kick func()
	now  func() time.Time

	readOnly bool // a preview or a one-shot picture: it reads, never approves or writes

	mu    sync.Mutex
	sv    saved
	prs   []PR
	err   string
	at    time.Time
	wake  chan struct{}
	ready bool
}

// New makes a watcher. path is the file that keeps its state (~/.deckd/automations.json); log and kick may be nil.
func New(cfg config.AutoApprove, gh string, run Runner, path string, log Log, kick func()) *Watcher {
	return &Watcher{cfg: cfg, gh: gh, run: run, path: path, log: log, kick: kick, now: time.Now, wake: make(chan struct{}, 1)}
}

// ReadOnly makes w only read: it shows the saved on or off and their pull requests, but never approves, turns on or
// off, or writes the file. The preview and the frame command use it, so the deck's own process is the only one that
// acts.
func (w *Watcher) ReadOnly() *Watcher {
	w.readOnly = true
	return w
}

// State is a copy of what the deck shows.
func (w *Watcher) State() State {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.loadLocked()
	now := w.now()
	st := State{Enabled: w.cfg.Author != "", Name: w.cfg.Name, Hours: w.cfg.Hours, PRs: append([]PR(nil), w.prs...),
		Err: w.err, At: w.at, Stopped: w.sv.Stopped}
	if st.Enabled {
		st.Search = w.search()
	}
	if now.Before(w.sv.Until) {
		st.On, st.Until = true, w.sv.Until
		st.Approved = append([]Approval(nil), w.sv.Approved...)
	}
	return st
}

// TurnOn turns it on for the configured hours and starts a new count of approvals.
func (w *Watcher) TurnOn() (time.Time, error) {
	if w.cfg.Author == "" {
		return time.Time{}, errors.New("NOT SET UP")
	}
	if w.readOnly {
		return time.Time{}, errors.New("PREVIEW ONLY")
	}
	w.mu.Lock()
	w.loadLocked()
	w.sv = saved{Until: w.now().Add(time.Duration(w.cfg.Hours) * time.Hour)}
	err := w.saveLocked()
	until := w.sv.Until
	w.mu.Unlock()
	if err != nil {
		return time.Time{}, err
	}
	w.poke()
	return until, nil
}

// TurnOff turns it off now.
func (w *Watcher) TurnOff() error {
	if w.readOnly {
		return errors.New("PREVIEW ONLY")
	}
	w.mu.Lock()
	w.loadLocked()
	w.sv.Until, w.sv.Stopped = time.Time{}, ""
	err := w.saveLocked()
	w.mu.Unlock()
	w.poke()
	return err
}

func (w *Watcher) poke() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
	if w.kick != nil {
		w.kick()
	}
}

// Run reads and approves until ctx ends. With no colleague in the settings it does nothing.
func (w *Watcher) Run(ctx context.Context) {
	if w.cfg.Author == "" {
		return
	}
	for {
		w.Check(ctx)
		every := offEvery
		if w.State().On {
			every = onEvery
		}
		t := time.NewTimer(every)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		case <-w.wake:
			t.Stop()
		}
	}
}

// Check reads their pull requests once and, while on, approves the ones that qualify.
func (w *Watcher) Check(ctx context.Context) {
	if w.cfg.Author == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	prs, err := w.read(ctx)
	w.mu.Lock()
	w.at = w.now()
	if err != nil {
		w.err = "CAN'T READ GITHUB"
		w.mu.Unlock()
		w.changed()
		return
	}
	w.err, w.prs = "", append([]PR(nil), prs...)
	w.mu.Unlock()
	if w.readOnly {
		w.changed()
		return
	}
	for i := range prs {
		if prs[i].Status != Approve {
			continue
		}
		if !w.mayApprove() {
			break
		}
		if w.approve(ctx, prs[i]) == nil {
			w.mu.Lock()
			for j := range w.prs {
				if w.prs[j].Key == prs[i].Key {
					w.prs[j].Status = Mine
				}
			}
			w.mu.Unlock()
		}
	}
	w.changed()
}

func (w *Watcher) changed() {
	if w.kick != nil {
		w.kick()
	}
}

// mayApprove reports whether it is on and under its limit; reaching the limit turns it off.
func (w *Watcher) mayApprove() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.loadLocked()
	if !w.now().Before(w.sv.Until) {
		return false
	}
	if len(w.sv.Approved) >= maxApprovals {
		w.sv.Until, w.sv.Stopped = time.Time{}, "STOPPED AFTER "+strconv.Itoa(maxApprovals)
		_ = w.saveLocked()
		return false
	}
	return true
}

var (
	sha      = regexp.MustCompile(`^[0-9a-f]{40}$`)
	repoName = regexp.MustCompile(`^[\w.-]+/[\w.-]+$`)
	footer   = regexp.MustCompile("verdict:\\s*`?([A-Z_]+)`?")
)

// query reads the last 50 comments: with 15, 2 of 21 open PRs had the bot's newest verdict further back (39 and 22
// comments) and read WAITING (audit 2026-12-08).
const query = `query($q: String!) { viewer { login } search(query: $q, type: ISSUE, first: 30) { nodes { ... on PullRequest {
  number title url state isDraft reviewDecision headRefOid headRefName
  repository { nameWithOwner owner { login } }
  headRepository { nameWithOwner }
  author { login }
  commits(last: 1) { nodes { commit { oid committedDate } } }
  reviews(last: 30) { nodes { author { login } state submittedAt commit { oid } } }
  comments(last: 50) { nodes { author { login } createdAt body } } } } } }`

type login struct {
	Login string `json:"login"`
}

type rawPR struct {
	Number         int    `json:"number"`
	Title          string `json:"title"`
	URL            string `json:"url"`
	State          string `json:"state"`
	IsDraft        bool   `json:"isDraft"`
	ReviewDecision string `json:"reviewDecision"`
	HeadRefOid     string `json:"headRefOid"`
	HeadRefName    string `json:"headRefName"`
	HeadRepository *struct {
		NameWithOwner string `json:"nameWithOwner"`
	} `json:"headRepository"`
	Repository struct {
		NameWithOwner string `json:"nameWithOwner"`
		Owner         login  `json:"owner"`
	} `json:"repository"`
	Author  *login `json:"author"`
	Commits struct {
		Nodes []struct {
			Commit struct {
				Oid           string `json:"oid"`
				CommittedDate string `json:"committedDate"`
			} `json:"commit"`
		} `json:"nodes"`
	} `json:"commits"`
	Reviews struct {
		Nodes []struct {
			Author *login `json:"author"`
			State  string `json:"state"`
			Commit *struct {
				Oid string `json:"oid"`
			} `json:"commit"`
		} `json:"nodes"`
	} `json:"reviews"`
	Comments struct {
		Nodes []struct {
			Author    *login `json:"author"`
			CreatedAt string `json:"createdAt"`
			Body      string `json:"body"`
		} `json:"nodes"`
	} `json:"comments"`
}

// search is the GitHub search for their open, ready pull requests in the named organisations.
func (w *Watcher) search() string {
	q := []string{"is:pr", "is:open", "draft:false", "author:" + w.cfg.Author}
	for _, o := range w.cfg.Owners {
		q = append(q, "org:"+o)
	}
	return strings.Join(append(q, "sort:updated-desc"), " ")
}

func (w *Watcher) read(ctx context.Context) ([]PR, error) {
	out, err := w.run(ctx, w.gh, "api", "graphql", "-f", "query="+query, "-f", "q="+w.search())
	if err != nil {
		return nil, err
	}
	var resp struct {
		Data struct {
			Viewer login `json:"viewer"`
			Search struct {
				Nodes []rawPR `json:"nodes"`
			} `json:"search"`
		} `json:"data"`
		Errors []struct{ Message string } `json:"errors"`
	}
	if err := json.Unmarshal(out, &resp); err != nil {
		return nil, err
	}
	if len(resp.Errors) > 0 {
		return nil, errors.New(resp.Errors[0].Message)
	}
	viewer := resp.Data.Viewer.Login
	if viewer == "" {
		return nil, errors.New("no viewer")
	}
	var prs []PR
	for _, p := range resp.Data.Search.Nodes {
		if p.Number == 0 || !w.theirs(p) {
			continue
		}
		status, verdictAt := w.classify(p, viewer)
		if status == Approve {
			status = w.pushedBefore(ctx, p, verdictAt)
		}
		prs = append(prs, PR{Key: p.Repository.NameWithOwner + "#" + strconv.Itoa(p.Number), Repo: p.Repository.NameWithOwner,
			Number: p.Number, Title: p.Title, URL: p.URL, Head: p.HeadRefOid, Status: status})
	}
	sort.SliceStable(prs, func(i, j int) bool { return rank(prs[i].Status) < rank(prs[j].Status) })
	return prs, nil
}

func rank(s Status) int {
	return map[Status]int{Approve: 0, Waiting: 1, Comment: 2, Changes: 3, Unknown: 4, Mine: 5, Approved: 6}[s]
}

// theirs: open, ready, opened by them, in a named organisation. The search asks for exactly these; this checks
// what came back.
func (w *Watcher) theirs(p rawPR) bool {
	if p.State != "OPEN" || p.IsDraft || p.Author == nil || !strings.EqualFold(p.Author.Login, w.cfg.Author) {
		return false
	}
	for _, o := range w.cfg.Owners {
		if strings.EqualFold(p.Repository.Owner.Login, o) {
			return repoName.MatchString(p.Repository.NameWithOwner)
		}
	}
	return false
}

// classify says what auto-approve makes of a pull request from the search, and when the verdict it read was posted.
// A commit's date says when it was made, not pushed: pushedBefore checks the push for the ones this approves.
func (w *Watcher) classify(p rawPR, viewer string) (Status, time.Time) {
	head := p.HeadRefOid
	if !sha.MatchString(head) || len(p.Commits.Nodes) != 1 || p.Commits.Nodes[0].Commit.Oid != head {
		return Unknown, time.Time{}
	}
	for _, r := range p.Reviews.Nodes {
		if r.Author != nil && strings.EqualFold(r.Author.Login, viewer) && r.State == "APPROVED" && r.Commit != nil && r.Commit.Oid == head {
			return Mine, time.Time{}
		}
	}
	if p.ReviewDecision == "APPROVED" {
		return Approved, time.Time{}
	}
	committed, err := time.Parse(time.RFC3339, p.Commits.Nodes[0].Commit.CommittedDate)
	if err != nil {
		return Unknown, time.Time{}
	}
	var verdict string
	var at time.Time
	for _, c := range p.Comments.Nodes {
		if c.Author == nil || !strings.EqualFold(c.Author.Login, w.cfg.Bot) {
			continue
		}
		v, ok := Verdict(c.Body, w.cfg.Marker)
		t, err := time.Parse(time.RFC3339, c.CreatedAt)
		if !ok || err != nil || t.Before(at) {
			continue
		}
		verdict, at = v, t
	}
	switch {
	case verdict == "" || !at.After(committed):
		return Waiting, at
	case verdict == "approve":
		return Approve, at
	case verdict == "request changes":
		return Changes, at
	case verdict == "comment":
		return Comment, at
	}
	return Unknown, at
}

var branchName = regexp.MustCompile(`^[^\x00-\x20\x7f~^:?*\[\\]{1,250}$`)

// pushedBefore checks that the head was pushed before the verdict was posted, from the repository's activity log:
// the newest update to the pull request's branch must be the one that made it the head. Approve if so; Waiting if the
// push came after the verdict; Unknown if the branch is in another repository or the log cannot be read or disagrees.
func (w *Watcher) pushedBefore(ctx context.Context, p rawPR, verdictAt time.Time) Status {
	repo := p.Repository.NameWithOwner
	if p.HeadRepository == nil || p.HeadRepository.NameWithOwner != repo || !branchName.MatchString(p.HeadRefName) {
		return Unknown
	}
	out, err := w.run(ctx, w.gh, "api", "-X", "GET", "repos/"+repo+"/activity", "-f", "ref=refs/heads/"+p.HeadRefName, "-f", "per_page=1")
	if err != nil {
		return Unknown
	}
	var log []struct {
		After     string `json:"after"`
		Timestamp string `json:"timestamp"`
	}
	if json.Unmarshal(out, &log) != nil || len(log) != 1 || log[0].After != p.HeadRefOid {
		return Unknown
	}
	pushed, err := time.Parse(time.RFC3339, log[0].Timestamp)
	if err != nil {
		return Unknown
	}
	if !verdictAt.After(pushed) {
		return Waiting
	}
	return Approve
}

// Verdict reads a review bot's verdict comment: the words after marker on the first line that has it (within the
// first 300 bytes), as "approve", "request changes" or "comment"; any other words read as "unknown". ok is false
// when the comment is not a verdict. When the comment also carries a footer such as "verdict: `APPROVE`", the two
// must agree, or the verdict is "unknown".
func Verdict(body, marker string) (string, bool) {
	head := body
	if len(head) > 300 {
		head = head[:300]
	}
	i := strings.Index(head, marker)
	if marker == "" || i < 0 {
		return "", false
	}
	line, _, _ := strings.Cut(body[i+len(marker):], "\n")
	var words []string
	for _, f := range strings.Fields(strings.ToLower(line)) {
		f = strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' {
				return r
			}
			return -1
		}, f)
		if f != "" {
			words = append(words, f)
		}
	}
	v := strings.Join(words, " ")
	switch v {
	case "approve", "approved":
		v = "approve"
	case "request changes", "changes requested":
		v = "request changes"
	case "comment":
	default:
		return "unknown", true
	}
	if m := footer.FindStringSubmatch(body); m != nil {
		want := map[string]string{"APPROVE": "approve", "REQUEST_CHANGES": "request changes", "COMMENT": "comment"}[m[1]]
		if want != v {
			return "unknown", true
		}
	}
	return v, true
}

// approve reads the head again and approves that commit, then reads the approval back from GitHub's answer.
func (w *Watcher) approve(ctx context.Context, p PR) error {
	if !repoName.MatchString(p.Repo) || !sha.MatchString(p.Head) || p.Number <= 0 {
		return errors.New("bad pull request")
	}
	path := "repos/" + p.Repo + "/pulls/" + strconv.Itoa(p.Number)
	out, err := w.run(ctx, w.gh, "api", path, "--jq", `.head.sha + " " + .state + " " + (.draft | tostring)`)
	if err != nil || strings.TrimSpace(string(out)) != p.Head+" open false" {
		return errors.New("the pull request moved")
	}
	cmd := []string{w.gh, "api", "-X", "POST", path + "/reviews", "-f", "event=APPROVE", "-f", "commit_id=" + p.Head}
	if w.log != nil {
		w.log("start", p.Key, cmd, nil, "", "")
	}
	out, err = w.run(ctx, cmd[0], cmd[1:]...)
	var got struct {
		State    string `json:"state"`
		CommitID string `json:"commit_id"`
	}
	ok := err == nil && json.Unmarshal(out, &got) == nil && got.State == "APPROVED" && got.CommitID == p.Head
	word, msg := "APPROVED", ""
	if !ok {
		word = "FAILED"
		if err != nil {
			msg = err.Error()
		}
	}
	if w.log != nil {
		w.log("end", p.Key, cmd, &ok, word, msg)
	}
	if !ok {
		return errors.New("approval failed")
	}
	w.mu.Lock()
	w.sv.Approved = append(w.sv.Approved, Approval{PR: p.Key, SHA: p.Head, At: w.now()})
	_ = w.saveLocked()
	w.mu.Unlock()
	return nil
}

// file is the shape of the automations file; other automations may add their own fields.
type file struct {
	AutoApprove saved `json:"autoApprove"`
}

// loadLocked reads the saved state once; a missing or unreadable file means off.
func (w *Watcher) loadLocked() {
	if w.ready {
		return
	}
	w.ready = true
	if w.path == "" {
		return
	}
	b, err := os.ReadFile(w.path) // #nosec G304 -- the deck's own file in ~/.deckd
	if err != nil {
		return
	}
	var f file
	if json.Unmarshal(b, &f) == nil {
		w.sv = f.AutoApprove
	}
}

func (w *Watcher) saveLocked() error {
	if w.path == "" || w.readOnly {
		return nil
	}
	b, err := json.MarshalIndent(file{AutoApprove: w.sv}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(w.path), 0o700); err != nil {
		return err
	}
	tmp := w.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, w.path)
}
