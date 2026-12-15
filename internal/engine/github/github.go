// Package github reads the pull requests the sessions mention, in one batched GraphQL call through the gh CLI:
// state, checks, approval, mergeability and the Review Bot verdict since the last push. Ported from the deck's
// engine/github.mjs (2026-12-07).
//
// A review bot, when the config names one, is read like this: APPROVED arrives as a review, COMMENT and
// REQUEST_CHANGES as PR comments whose footer reads "verdict: `COMMENT`".
package github

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Bot is the review bot's login, from the config; empty means no bot verdict is read or required.
var Bot = ""

// AtlantisUser is the login Atlantis comments as when it runs with a user token rather than as a GitHub App (set
// from the settings); empty: only a GitHub App whose login names Atlantis is read as Atlantis (isAtlantis).
var AtlantisUser = ""

// AtlantisOn is whether the deck reads Atlantis's comments: its plan links and the locks that stopped a plan (the
// atlantis tool, config.ToolOn). Atlantis's statuses are read either way, so a plan that would change something keeps
// its PR from merging before the apply. Not every developer uses Atlantis.
var AtlantisOn = false

// PerCall is the most PRs one GraphQL query asks for. GitHub ends a request that runs past 10 s: 53 or 60 real PRs in
// one query got HTTP 502 in 5 of 11 tries, while the same PRs 15 at a time answered 8 of 8 (audit 2026-12-08).
const PerCall = 15

// PR is one pull request as the deck uses it.
type PR struct {
	Key            string    `json:"key"` // "owner/repo#123"
	Number         int       `json:"number"`
	Repo           string    `json:"repo"`
	Title          string    `json:"title"`
	URL            string    `json:"url"`
	Author         string    `json:"author"`
	State          string    `json:"state"` // OPEN, MERGED, CLOSED
	Draft          bool      `json:"draft"`
	Mergeable      string    `json:"mergeable"`  // MERGEABLE, CONFLICTING, UNKNOWN
	MergeState     string    `json:"mergeState"` // CLEAN, BEHIND, BLOCKED, DIRTY, HAS_HOOKS, UNSTABLE, UNKNOWN
	Review         string    `json:"review"`     // APPROVED, CHANGES_REQUESTED, REVIEW_REQUIRED, ""
	Checks         string    `json:"checks"`     // pass, fail, pending, none
	Failing        []string  `json:"failing"`
	Pending        int       `json:"pending"`
	Bot            string    `json:"bot"` // approved, changes, comment, stale, none
	BotSuggestions *int      `json:"botSuggestions"`
	Ready          bool      `json:"ready"`
	MergedAt       time.Time `json:"mergedAt"`
	PushedAt       time.Time `json:"pushedAt"`
	HeadOid        string    `json:"headOid"`
	// HeadSince is when this process first read HeadOid: GitHub keeps no push time, and a commit's date is when it was
	// made. Zero when unknown.
	HeadSince time.Time `json:"headSince"`
	Atlantis  *Atlantis `json:"atlantis,omitempty"` // what Atlantis says about the head commit; nil when it said nothing
	Base      string    `json:"base"`
	ReadAt    time.Time `json:"readAt"`
}

// GH is the gh binary. The Stream Deck app starts plugins with a short PATH, so it is found by absolute path.
var GH = func() string {
	for _, p := range []string{"/opt/homebrew/bin/gh", "/usr/local/bin/gh"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return "gh"
}()

// Env is the environment gh runs with: no prompts, no update notices.
func Env() []string {
	return append(os.Environ(), "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "NO_COLOR=1")
}

const frag = `fragment P on PullRequest { number title url state isDraft mergeable mergeStateStatus reviewDecision
  author { login } headRefOid baseRefName updatedAt mergedAt
  commits(last: 1) { nodes { commit { committedDate statusCheckRollup { state contexts(first: 50) { nodes {
    ... on CheckRun { name conclusion status startedAt } ... on StatusContext { context state description } } } } } } }
  recent: commits(last: 10) { nodes { commit { committedDate messageHeadline parents { totalCount }
    signature { isValid signer { login } } } } }
  reviews(last: 20) { nodes { author { login } state submittedAt } }%s }`

// comments is the part of frag that asks for comments, with their bodies: most of an answer's bytes (1.4 to 1.8 MB of
// a 60-PR one, audit 2026-12-08), read only for the Review Bot's verdict and Atlantis's plans.
const comments = `
  comments(last: 20) { nodes { author { login __typename } createdAt body url } }`

// fragment is frag with comments only when something reads them.
func fragment() string {
	if Bot != "" || AtlantisOn {
		return fmt.Sprintf(frag, comments)
	}
	return fmt.Sprintf(frag, "")
}

var safeName = regexp.MustCompile(`^[\w.-]+$`)

// Key is the map key for a PR.
func Key(repo string, n int) string { return repo + "#" + strconv.Itoa(n) }

// SplitKey reads "owner/repo#123".
func SplitKey(k string) (owner, name string, n int, ok bool) {
	repo, num, found := strings.Cut(k, "#")
	if !found {
		return "", "", 0, false
	}
	owner, name, found = strings.Cut(repo, "/")
	n, err := strconv.Atoi(num)
	if !found || err != nil || n <= 0 || !safeName.MatchString(owner) || !safeName.MatchString(name) {
		return "", "", 0, false
	}
	return owner, name, n, true
}

// Query builds the GraphQL query for keys (deduplicated, the first PerCall of them) and returns the keys it covers in
// order.
func Query(keys []string) (string, []string) {
	seen := map[string]bool{}
	var uniq []string
	var parts []string
	for _, k := range keys {
		if seen[k] || len(uniq) >= PerCall {
			continue
		}
		owner, name, n, ok := SplitKey(k)
		if !ok {
			continue
		}
		seen[k] = true
		parts = append(parts, fmt.Sprintf("p%d: repository(owner: %q, name: %q) { pullRequest(number: %d) { ...P } }", len(uniq), owner, name, n))
		uniq = append(uniq, k)
	}
	if len(uniq) == 0 {
		return "", nil
	}
	return "query { " + strings.Join(parts, "\n") + " }\n" + fragment(), uniq
}

// batches splits keys into the queries Fetch sends: valid keys, each once, PerCall to a query.
func batches(keys []string) [][]string {
	seen := map[string]bool{}
	var out [][]string
	var cur []string
	for _, k := range keys {
		if _, _, _, ok := SplitKey(k); !ok || seen[k] {
			continue
		}
		seen[k] = true
		if cur = append(cur, k); len(cur) == PerCall {
			out, cur = append(out, cur), nil
		}
	}
	if len(cur) > 0 {
		out = append(out, cur)
	}
	return out
}

// Runner runs a command and returns its standard output; tests replace it.
type Runner func(ctx context.Context, name string, args ...string) ([]byte, error)

// Run runs a command without a shell.
func Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...) // #nosec G204 -- gh by absolute path, arguments checked (repo, number, head) and passed without a shell
	cmd.Env = Env()
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return out, fmt.Errorf("%w: %s", err, msg)
	}
	return out, nil
}

// Fetch reads the PRs named by keys, PerCall to a query, one query after another. PRs GitHub does not return
// (deleted, no access) are absent from the map. A query that fails loses only its own PRs: the others come back with
// an error that says how many queries failed.
func Fetch(ctx context.Context, run Runner, keys []string, now time.Time) (map[string]PR, error) {
	res := map[string]PR{}
	all := batches(keys)
	failed := 0
	var first error
	for _, b := range all {
		prs, err := fetch(ctx, run, b, now)
		if err != nil {
			failed++
			first = cmp.Or(first, err)
			continue
		}
		maps.Copy(res, prs)
	}
	if failed > 0 {
		return res, fmt.Errorf("%d of %d GitHub reads failed: %w", failed, len(all), first)
	}
	return res, nil
}

// fetch reads one batch of at most PerCall PRs.
func fetch(ctx context.Context, run Runner, keys []string, now time.Time) (map[string]PR, error) {
	q, uniq := Query(keys)
	if q == "" {
		return map[string]PR{}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := run(ctx, GH, "api", "graphql", "-f", "query="+q)
	if err != nil && len(out) == 0 {
		return nil, err
	}
	var resp struct {
		Data   map[string]*struct{ PullRequest *rawPR } `json:"data"`
		Errors []struct{ Message string }               `json:"errors"`
	}
	if jerr := json.Unmarshal(out, &resp); jerr != nil {
		if err != nil {
			return nil, err
		}
		return nil, jerr
	}
	res := map[string]PR{}
	for i, k := range uniq {
		if d := resp.Data[fmt.Sprintf("p%d", i)]; d != nil && d.PullRequest != nil {
			pr := Summarize(k, d.PullRequest, now)
			pr.HeadSince = headSince(k, pr.HeadOid, now)
			res[k] = pr
		}
	}
	if len(res) == 0 && len(resp.Errors) > 0 {
		return nil, errors.New(resp.Errors[0].Message)
	}
	return res, nil
}

type rawPR struct {
	Number           int    `json:"number"`
	Title            string `json:"title"`
	URL              string `json:"url"`
	State            string `json:"state"`
	IsDraft          bool   `json:"isDraft"`
	Mergeable        string `json:"mergeable"`
	MergeStateStatus string `json:"mergeStateStatus"`
	ReviewDecision   string `json:"reviewDecision"`
	Author           *struct {
		Login string `json:"login"`
	} `json:"author"`
	HeadRefOid  string `json:"headRefOid"`
	BaseRefName string `json:"baseRefName"`
	MergedAt    string `json:"mergedAt"`
	// Recent is the last commits, oldest first: what the bot's verdict is dated against (codeAt).
	Recent struct {
		Nodes []struct {
			Commit recentCommit `json:"commit"`
		} `json:"nodes"`
	} `json:"recent"`
	Commits struct {
		Nodes []struct {
			Commit struct {
				CommittedDate     string `json:"committedDate"`
				StatusCheckRollup *struct {
					Contexts struct {
						TotalCount *int `json:"totalCount"` // the account inbox also asks whether every context fit
						Nodes      []struct {
							Name        string `json:"name"`
							Conclusion  string `json:"conclusion"`
							Status      string `json:"status"`
							StartedAt   string `json:"startedAt"`
							Context     string `json:"context"`
							State       string `json:"state"`
							Description string `json:"description"`
						} `json:"nodes"`
					} `json:"contexts"`
				} `json:"statusCheckRollup"`
			} `json:"commit"`
		} `json:"nodes"`
	} `json:"commits"`
	Reviews struct {
		Nodes []struct {
			Author *struct {
				Login string `json:"login"`
			} `json:"author"`
			State       string `json:"state"`
			SubmittedAt string `json:"submittedAt"`
		} `json:"nodes"`
	} `json:"reviews"`
	Comments struct {
		Nodes []struct {
			Author *struct {
				Login    string `json:"login"`
				Typename string `json:"__typename"` // Bot for a GitHub App, which only a repository admin can add
			} `json:"author"`
			CreatedAt string `json:"createdAt"`
			Body      string `json:"body"`
			URL       string `json:"url"`
		} `json:"nodes"`
	} `json:"comments"`
}

func ts(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	return t
}

var verdictRx = regexp.MustCompile("verdict:\\s*`?([A-Z_]+)`?")

func failingConclusion(s string) bool {
	switch s {
	case "FAILURE", "ERROR", "TIMED_OUT", "CANCELLED", "ACTION_REQUIRED":
		return true
	}
	return false
}

type recentCommit struct {
	CommittedDate   string `json:"committedDate"`
	MessageHeadline string `json:"messageHeadline"`
	Parents         struct {
		TotalCount int `json:"totalCount"`
	} `json:"parents"`
	Signature *struct {
		IsValid bool `json:"isValid"`
		Signer  *struct {
			Login string `json:"login"`
		} `json:"signer"`
	} `json:"signature"`
}

// baseUpdate is a merge GitHub made to bring the branch up to date with its base (the Update branch button): two
// parents, GitHub's own signature (web-flow), and GitHub's message. It adds no code for the bot to review. A merge
// made anywhere else may carry hand-made conflict fixes, and a name alone can be typed on any laptop.
func baseUpdate(c recentCommit, base string) bool {
	return c.Parents.TotalCount == 2 && c.Signature != nil && c.Signature.IsValid && c.Signature.Signer != nil &&
		c.Signature.Signer.Login == "web-flow" && strings.HasPrefix(c.MessageHeadline, "Merge branch '"+base+"' into ")
}

// codeAt is when the branch last got code to review: its newest commit that is not a base update, or the oldest in
// view when every one is. An approval before only base updates stays fresh: in a repo that requires up-to-date
// branches it read BOT: OLD after each update, 21 of 48 merges in a week (audit 2026-12-08).
func codeAt(pr *rawPR, head time.Time) time.Time {
	at := head
	for i := len(pr.Recent.Nodes) - 1; i >= 0; i-- {
		c := pr.Recent.Nodes[i].Commit
		at = ts(c.CommittedDate)
		if !baseUpdate(c, pr.BaseRefName) {
			break
		}
	}
	return at
}

// isAtlantis reports whether a comment's author is Atlantis itself: a GitHub App whose login names it, or the login
// set as AtlantisUser. Any account can call itself atlantis-something and comment on a PR; its "Ran Plan" became the
// plan key's link and its "plans discarded" stopped the apply (audit 2026-12-08).
func isAtlantis(login, typename string) bool {
	if AtlantisUser != "" && strings.EqualFold(login, AtlantisUser) {
		return true
	}
	return typename == "Bot" && strings.Contains(strings.ToLower(login), "atlantis")
}

// Summarize turns GitHub's answer into the deck's PR.
// headsSeen is, for each PR this process has read, its head and when it first read it: one entry per PR, a new head
// replacing the old. The live reads and a hold's own read both go through Fetch, so they agree.
var headsSeen = struct {
	sync.Mutex
	m map[string]headSeen
}{m: map[string]headSeen{}}

type headSeen struct {
	oid string
	at  time.Time
}

// Forget drops what this process remembers of key's head: the hub calls it for a PR it no longer keeps, so headsSeen
// holds the PRs the deck still shows, not every PR the run ever read.
func Forget(key string) {
	headsSeen.Lock()
	defer headsSeen.Unlock()
	delete(headsSeen.m, key)
}

// headSince is when this process first read oid as key's head: now, unless an earlier read saw the same head.
func headSince(key, oid string, now time.Time) time.Time {
	headsSeen.Lock()
	defer headsSeen.Unlock()
	if h, ok := headsSeen.m[key]; ok && h.oid == oid {
		return h.at
	}
	headsSeen.m[key] = headSeen{oid: oid, at: now}
	return now
}

func Summarize(key string, pr *rawPR, now time.Time) PR {
	out := PR{Key: key, Number: pr.Number, Title: pr.Title, URL: pr.URL, State: pr.State, Draft: pr.IsDraft,
		Mergeable: pr.Mergeable, MergeState: pr.MergeStateStatus, Review: pr.ReviewDecision, HeadOid: pr.HeadRefOid,
		Base: pr.BaseRefName, MergedAt: ts(pr.MergedAt), ReadAt: now, Failing: []string{}}
	out.Repo, _, _ = strings.Cut(key, "#")
	if pr.Author != nil {
		out.Author = pr.Author.Login
	}
	nctx := 0
	var astat []atlantisStatus
	if len(pr.Commits.Nodes) > 0 {
		c := pr.Commits.Nodes[0].Commit
		out.PushedAt = ts(c.CommittedDate)
		if c.StatusCheckRollup != nil {
			// Only the newest run of a check counts, as GitHub counts a required check: an older run cancelled by a
			// newer one read CI FAILS after the newer one passed (14 of 242 merges in a week, audit 2026-12-08).
			newest := map[string]time.Time{}
			for _, x := range c.StatusCheckRollup.Contexts.Nodes {
				if t := ts(x.StartedAt); x.Name != "" && t.After(newest[x.Name]) {
					newest[x.Name] = t
				}
			}
			for _, x := range c.StatusCheckRollup.Contexts.Nodes {
				if x.Context != "" {
					astat = append(astat, atlantisStatus{Context: x.Context, State: x.State, Description: x.Description})
					if strings.HasPrefix(x.Context, "atlantis/") {
						// Atlantis's own statuses are not CI: the Atlantis rules read them (readAtlantis). Counted as CI,
						// an apply done a project at a time kept the overall status pending, so every later apply and
						// the merge read CI RUNNING; and a deck without Atlantis must not count them.
						continue
					}
				}
				if x.Name != "" && ts(x.StartedAt).Before(newest[x.Name]) {
					continue
				}
				nctx++
				name := x.Name
				if name == "" {
					name = x.Context
				}
				concl := x.Conclusion
				if concl == "" {
					concl = x.State
				}
				if failingConclusion(concl) {
					out.Failing = append(out.Failing, name)
				}
				if (x.Status != "" && x.Status != "COMPLETED") || x.State == "PENDING" || x.State == "EXPECTED" {
					out.Pending++
				}
			}
		}
	}
	switch {
	case len(out.Failing) > 0:
		out.Checks = "fail"
	case out.Pending > 0:
		out.Checks = "pending"
	case nctx > 0:
		out.Checks = "pass"
	default:
		out.Checks = "none"
	}
	var acom []atlantisComment
	for _, c := range pr.Comments.Nodes {
		if AtlantisOn && c.Author != nil && isAtlantis(c.Author.Login, c.Author.Typename) {
			acom = append(acom, atlantisComment{At: ts(c.CreatedAt), Body: c.Body, URL: c.URL})
		}
	}
	out.Atlantis = readAtlantis(astat, acom)
	// The Review Bot's verdict since the last push: the newest of its reviews and its comments with a verdict footer.
	type ev struct {
		at          time.Time
		verdict     string
		suggestions *int
	}
	var evs []ev
	for _, r := range pr.Reviews.Nodes {
		if r.Author != nil && r.Author.Login == Bot && r.SubmittedAt != "" {
			v := r.State
			switch v {
			case "APPROVED":
				v = "APPROVE"
			case "CHANGES_REQUESTED":
				v = "REQUEST_CHANGES"
			}
			evs = append(evs, ev{at: ts(r.SubmittedAt), verdict: v})
		}
	}
	for _, c := range pr.Comments.Nodes {
		if c.Author == nil || c.Author.Login != Bot {
			continue
		}
		if m := verdictRx.FindStringSubmatch(c.Body); m != nil {
			n := 0
			if _, after, ok := strings.Cut(c.Body, "### Suggestions"); ok {
				sec, _, _ := strings.Cut(after, "\n### ")
				for _, l := range strings.Split(sec, "\n") {
					if strings.HasPrefix(l, "- ") {
						n++
					}
				}
			}
			evs = append(evs, ev{at: ts(c.CreatedAt), verdict: m[1], suggestions: &n})
		}
	}
	sort.SliceStable(evs, func(i, j int) bool { return evs[i].at.After(evs[j].at) })
	switch {
	case len(evs) == 0:
		out.Bot = "none"
	case evs[0].at.Before(codeAt(pr, out.PushedAt)):
		out.Bot = "stale"
	case evs[0].verdict == "APPROVE":
		out.Bot = "approved"
	case evs[0].verdict == "REQUEST_CHANGES":
		out.Bot = "changes"
	default:
		out.Bot = "comment"
	}
	if len(evs) > 0 {
		out.BotSuggestions = evs[0].suggestions
	}
	// Ready is left to the hub, which sets it from the merge gate's own checks (gates.Ready), so the READY TO MERGE
	// light and a hold can never disagree.
	return out
}

// MergeableState reports whether GitHub's merge state lets a merge go ahead.
func MergeableState(s string) bool { return s == "CLEAN" || s == "HAS_HOOKS" || s == "UNSTABLE" }
