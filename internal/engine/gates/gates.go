// Package gates handles the commands only you run: merging a PR and posting an Atlantis apply. The deck reads an
// offered "! " line into a structure, checks it against the PR's live state, rebuilds the command from the structure
// (it never runs Claude's text), and runs it only on a completed hold of that gate's own key: a merge or an apply
// happens because you pressed that one key, never because a chat asked.
//
// Ported from the deck's engine/gates.mjs (2026-12-07), with three changes found against the author's typed history (958 merge
// commands, 2026-10 to 12-07):
//   - flags are read as gh reads them: "--delete-branch=false" keeps the branch (6 commands had a value), short
//     flags count, and a flag the deck does not know makes the line one to run by hand;
//   - an offered --match-head-commit is kept: if the PR's head is no longer that commit, nothing runs (163 had one);
//   - a chain of merges or applies joined by && becomes one batch gate, run in order and stopped at the first refusal
//     or failure. Anything else in a chain (a loop, a pipe, another command) stays a line to run by hand.
package gates

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
)

// me is the GitHub login whose PRs the deck may run gates for (SetMe, Login).
var me atomic.Value

// SetMe sets the GitHub login whose PRs the deck may run gates for: at start from the settings or `gh api user`, and
// later when gh answers only after the start. While it is empty every PR is refused (NO LOGIN), so a deck that does
// not know who you are runs nothing.
func SetMe(login string) { me.Store(login) }

// Login is the login SetMe set, or "".
func Login() string {
	l, _ := me.Load().(string)
	return l
}

// TrustedAuthors are other PR authors the deck may run gates for, such as a bot that opens PRs you merge. Empty
// unless the config names them.
var TrustedAuthors []string

// Mine reports whether the deck may run a gate on a PR by this author.
func Mine(author string) bool {
	l := Login()
	if l == "" || author == "" {
		return false
	}
	if author == l {
		return true
	}
	for _, t := range TrustedAuthors {
		if author == t {
			return true
		}
	}
	return false
}

// Kinds of gate.
const (
	Merge = "merge"
	Apply = "apply"
	Batch = "batch"
	Raw   = "raw" // shown, never run: you run it by hand
	// Deploy approves an environment a GitHub Actions run waits on, from a link to the run a chat left you (note 96).
	// It acts on a run, not a PR, so it has no PR key.
	Deploy = "deploy"
)

// Gate is one offered command, read.
type Gate struct {
	Kind   string `json:"kind"`
	Number int    `json:"number,omitempty"`
	Repo   string `json:"repo,omitempty"`
	// merge
	Method       string `json:"method,omitempty"` // squash, merge, rebase
	DeleteBranch bool   `json:"deleteBranch,omitempty"`
	Subject      string `json:"subject,omitempty"`
	Body         string `json:"body,omitempty"`
	MatchHead    string `json:"matchHead,omitempty"` // the head the offer was pinned to
	// apply
	Dir       string `json:"dir,omitempty"`
	Project   string `json:"project,omitempty"`
	Workspace string `json:"workspace,omitempty"`
	// batch
	Steps []Gate `json:"steps,omitempty"`
	// deploy: the run, and the environment a key offers to approve; MatchHead is the run's head commit the key drew
	RunID int64  `json:"runId,omitempty"`
	EnvID int64  `json:"envId,omitempty"`
	Env   string `json:"env,omitempty"`

	Cmd string `json:"cmd"`
	Why string `json:"why,omitempty"` // for raw: why it is not run from the deck
}

// Key is the PR the gate acts on ("owner/repo#123"), or "".
func (g Gate) Key() string {
	if g.Repo == "" || g.Number == 0 {
		return ""
	}
	return g.Repo + "#" + strconv.Itoa(g.Number)
}

// Merges reports whether the gate only merges (a merge, or a batch of merges).
func (g Gate) Merges() bool {
	if g.Kind == Batch {
		for _, s := range g.Steps {
			if s.Kind != Merge {
				return false
			}
		}
		return len(g.Steps) > 0
	}
	return g.Kind == Merge
}

// Keys are every PR the gate acts on, in order.
func (g Gate) Keys() []string {
	if g.Kind == Batch {
		var ks []string
		for _, s := range g.Steps {
			ks = append(ks, s.Key())
		}
		return ks
	}
	if k := g.Key(); k != "" {
		return []string{k}
	}
	return nil
}

var (
	safeArg  = regexp.MustCompile(`^[\w./@:=+-]+$`)
	repoRx   = regexp.MustCompile(`^[\w.-]+/[\w.-]+$`)
	shaRx    = regexp.MustCompile(`^[0-9a-f]{7,40}$`)
	prURL    = regexp.MustCompile(`^https://github\.com/([\w.-]+/[\w.-]+)/pull/(\d+)/?$`)
	numberRx = regexp.MustCompile(`^\d{1,7}$`)
)

func raw(cmd, why string) Gate { return Gate{Kind: Raw, Cmd: cmd, Why: why} }

// Parse reads one offered command line (without the leading "! ").
func Parse(cmd string) Gate {
	c := strings.TrimSpace(cmd)
	parts, ok := splitChain(c)
	if !ok {
		return raw(c, "shell syntax")
	}
	if len(parts) > 1 {
		b := Gate{Kind: Batch, Cmd: c}
		for _, p := range parts {
			g := parseOne(p)
			if g.Kind == Raw {
				return raw(c, "a chain with "+g.Why)
			}
			b.Steps = append(b.Steps, g)
		}
		return b
	}
	return parseOne(c)
}

// splitChain splits a line on && outside quotes. It refuses any other shell syntax outside quotes (; | & ` $ < > and
// line breaks), and quotes left open.
func splitChain(c string) ([]string, bool) {
	var parts []string
	var cur strings.Builder
	var q byte
	for i := 0; i < len(c); i++ {
		ch := c[i]
		if q != 0 {
			if ch == q {
				q = 0
			} else if q == '"' && (ch == '`' || ch == '$' || ch == '\\') {
				return nil, false // expansion inside double quotes
			}
			cur.WriteByte(ch)
			continue
		}
		switch ch {
		case '\'', '"':
			q = ch
			cur.WriteByte(ch)
		case '&':
			if i+1 < len(c) && c[i+1] == '&' {
				parts = append(parts, strings.TrimSpace(cur.String()))
				cur.Reset()
				i++
				continue
			}
			return nil, false
		case ';', '|', '`', '$', '<', '>', '\n', '\r', '\\', '(', ')', '{', '}', '*', '?', '[', ']', '~', '#', '!':
			return nil, false
		default:
			cur.WriteByte(ch)
		}
	}
	if q != 0 {
		return nil, false
	}
	parts = append(parts, strings.TrimSpace(cur.String()))
	for _, p := range parts {
		if p == "" {
			return nil, false
		}
	}
	return parts, true
}

// words splits a command into words as a shell would for plain quoted text (no expansions reach here).
func words(c string) []string {
	var out []string
	var cur strings.Builder
	var q byte
	in := false
	for i := 0; i < len(c); i++ {
		ch := c[i]
		switch {
		case q != 0:
			if ch == q {
				q = 0
			} else {
				cur.WriteByte(ch)
			}
		case ch == '\'' || ch == '"':
			q, in = ch, true
		case ch == ' ' || ch == '\t':
			if in {
				out = append(out, cur.String())
				cur.Reset()
				in = false
			}
		default:
			cur.WriteByte(ch)
			in = true
		}
	}
	if in {
		out = append(out, cur.String())
	}
	return out
}

// flagSet walks gh's flags. Value flags take the next word or "=value"; bool flags take an optional "=true/false".
type flagSet struct {
	values map[string]string // canonical name -> value
	bools  map[string]bool
	pos    []string
	bad    string // the first word it could not read
}

func readFlags(ws []string, valueFlags, boolFlags map[string]string) flagSet {
	f := flagSet{values: map[string]string{}, bools: map[string]bool{}}
	for i := 0; i < len(ws); i++ {
		w := ws[i]
		if !strings.HasPrefix(w, "-") || w == "-" {
			f.pos = append(f.pos, w)
			continue
		}
		name, val, hasVal := strings.Cut(w, "=")
		if canon, ok := valueFlags[name]; ok {
			if !hasVal {
				if i+1 >= len(ws) {
					f.bad = w
					return f
				}
				i++
				val = ws[i]
			}
			f.values[canon] = val
			continue
		}
		if canon, ok := boolFlags[name]; ok {
			b := true
			if hasVal {
				switch strings.ToLower(val) {
				case "true", "1", "t", "yes":
				case "false", "0", "f", "no":
					b = false
				default:
					f.bad = w
					return f
				}
			}
			f.bools[canon] = b
			continue
		}
		f.bad = w
		return f
	}
	return f
}

var mergeValues = map[string]string{"-R": "repo", "--repo": "repo", "-t": "subject", "--subject": "subject", "-b": "body", "--body": "body", "--match-head-commit": "match"}
var mergeBools = map[string]string{"-s": "squash", "--squash": "squash", "-m": "merge", "--merge": "merge", "-r": "rebase", "--rebase": "rebase", "-d": "delete", "--delete-branch": "delete", "--auto": "auto", "--admin": "admin", "--disable-auto": "disable-auto"}
var commentValues = map[string]string{"-R": "repo", "--repo": "repo", "-b": "body", "--body": "body"}

// prArg reads the PR argument: a number or a PR URL.
func prArg(pos []string) (int, string, bool) {
	if len(pos) != 1 {
		return 0, "", false
	}
	if numberRx.MatchString(pos[0]) {
		n, _ := strconv.Atoi(pos[0])
		return n, "", n > 0
	}
	if m := prURL.FindStringSubmatch(pos[0]); m != nil {
		n, _ := strconv.Atoi(m[2])
		return n, m[1], n > 0
	}
	return 0, "", false
}

func parseOne(c string) Gate {
	ws := words(c)
	if len(ws) < 3 || ws[0] != "gh" || ws[1] != "pr" {
		return raw(c, "not a merge or apply")
	}
	switch ws[2] {
	case "merge":
		return parseMerge(c, ws[3:])
	case "comment":
		return parseComment(c, ws[3:])
	}
	return raw(c, "not a merge or apply")
}

func parseMerge(c string, ws []string) Gate {
	f := readFlags(ws, mergeValues, mergeBools)
	if f.bad != "" {
		return raw(c, "flag "+f.bad)
	}
	n, urlRepo, ok := prArg(f.pos)
	if !ok {
		return raw(c, "no PR number")
	}
	if f.bools["auto"] || f.bools["disable-auto"] {
		return raw(c, "auto-merge") // merges later, on GitHub's schedule: not a press-now action
	}
	if f.bools["admin"] {
		return raw(c, "admin merge") // skips branch protection: never from a key
	}
	g := Gate{Kind: Merge, Number: n, Repo: firstOf(f.values["repo"], urlRepo), Method: "squash", Cmd: c,
		DeleteBranch: f.bools["delete"], Subject: f.values["subject"], Body: f.values["body"]}
	methods := 0
	for _, m := range []string{"squash", "merge", "rebase"} {
		if f.bools[m] {
			g.Method = m
			methods++
		}
	}
	if methods > 1 {
		return raw(c, "two merge methods")
	}
	if g.Repo != "" && !repoRx.MatchString(g.Repo) {
		return raw(c, "repo")
	}
	if urlRepo != "" && f.values["repo"] != "" && urlRepo != f.values["repo"] {
		return raw(c, "two repos")
	}
	if h := f.values["match"]; h != "" {
		if !shaRx.MatchString(h) {
			return raw(c, "head commit")
		}
		g.MatchHead = h
	}
	return g
}

func parseComment(c string, ws []string) Gate {
	f := readFlags(ws, commentValues, nil)
	if f.bad != "" {
		return raw(c, "flag "+f.bad)
	}
	n, urlRepo, ok := prArg(f.pos)
	if !ok {
		return raw(c, "no PR number")
	}
	body := strings.Fields(f.values["body"])
	if len(body) < 2 || body[0] != "atlantis" || body[1] != "apply" {
		return raw(c, "a comment that is not an apply")
	}
	g := Gate{Kind: Apply, Number: n, Repo: firstOf(f.values["repo"], urlRepo), Cmd: c}
	for i := 2; i < len(body); i++ {
		if i+1 >= len(body) || !safeArg.MatchString(body[i+1]) {
			return raw(c, "apply option "+body[i])
		}
		switch body[i] {
		case "-d":
			g.Dir = body[i+1]
		case "-p":
			g.Project = body[i+1]
		case "-w":
			g.Workspace = body[i+1]
		default:
			return raw(c, "apply option "+body[i])
		}
		i++
	}
	if g.Repo != "" && !repoRx.MatchString(g.Repo) {
		return raw(c, "repo")
	}
	return g
}

func firstOf(vs ...string) string {
	for _, v := range vs {
		if v != "" {
			return v
		}
	}
	return ""
}

// RepoFromURL reads "owner/repo" from a GitHub URL, or "".
func RepoFromURL(u string) string {
	p, err := url.Parse(u)
	if err != nil || p.Host != "github.com" {
		return ""
	}
	seg := strings.Split(strings.Trim(p.Path, "/"), "/")
	if len(seg) < 2 {
		return ""
	}
	return seg[0] + "/" + seg[1]
}
