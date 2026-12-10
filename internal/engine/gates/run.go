package gates

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/topazoo/deckd/internal/engine/github"
)

// Fresh is how recent the PR data must be for a gate to run without reading it again.
const Fresh = 30 * time.Second

// CIStartWait is how long a head with no checks waits for CI to start before the deck takes it that none will: CI
// reports within seconds to a minute of a push, so this leaves room for a slow queue.
const CIStartWait = 10 * time.Minute

// NoCI reports whether pr has no checks and has waited CIStartWait for them: a repo without CI, or a PR stacked on a
// branch CI does not run for. It merges then as far as GitHub's own rules allow, and its keys say NO CI.
func NoCI(pr *github.PR, now time.Time) bool {
	return pr.Checks == "none" && !pr.HeadSince.IsZero() && now.Sub(pr.HeadSince) >= CIStartWait
}

// CheckWait is how long a hold waits before reading a PR again while GitHub still says CHECKING; it reads at most
// CheckReads more times, then shows CHECKING and runs nothing.
var (
	CheckWait  = 2 * time.Second
	CheckReads = 3
)

// Pip is one check shown on a gate key. OK nil means not known yet.
type Pip struct {
	K  string `json:"k"`
	OK *bool  `json:"ok"`
}

// Check is a gate's state against its PR: the pips for the key and the first refusal, "" when it may run.
type Check struct {
	Refusal string `json:"refusal"`
	Pips    []Pip  `json:"pips"`
}

func tri(yes, no bool) *bool {
	switch {
	case yes:
		v := true
		return &v
	case no:
		v := false
		return &v
	}
	return nil
}

// Preflight checks one merge or apply against its PR's live state. Refusals come in a fixed order, so the word on the
// key is always the first thing to fix.
func Preflight(g Gate, pr *github.PR, now time.Time) Check {
	if g.Kind == Raw {
		return Check{Refusal: "RUN BY HAND", Pips: []Pip{}}
	}
	if g.Kind == Batch {
		return Check{Refusal: "BATCH", Pips: []Pip{}} // a batch is checked step by step (PreflightBatch)
	}
	if pr == nil {
		return Check{Refusal: "NO PR DATA", Pips: []Pip{}}
	}
	pips := []Pip{
		{K: "CI", OK: tri(pr.Checks == "pass", pr.Checks == "fail")},
		{K: "OK", OK: tri(pr.Review == "APPROVED", pr.Review == "CHANGES_REQUESTED")},
	}
	if github.Bot != "" {
		pips = append(pips, Pip{K: "BOT", OK: tri(pr.Bot == "approved", pr.Bot == "changes" || pr.Bot == "comment")})
	}
	atl := ""
	switch g.Kind {
	case Apply:
		atl = atlantisRefusal(g, pr)
	case Merge:
		atl = atlantisMergeRefusal(pr)
	}
	word := ""
	switch {
	case pr.State == "MERGED":
		word = "MERGED"
	case pr.State == "CLOSED":
		word = "CLOSED"
	case !Mine(pr.Author) && Login() == "":
		word = "NO LOGIN" // gh has not said who you are (yet)
	case !Mine(pr.Author):
		word = "NOT YOURS"
	case g.MatchHead != "" && !strings.HasPrefix(pr.HeadOid, g.MatchHead):
		word = "NEW PUSH" // the offer was pinned to a head the PR has moved past
	case pr.Draft:
		word = "DRAFT"
	case pr.Mergeable == "CONFLICTING":
		word = "CONFLICT"
	case atl != "" && atl != "APPLY FIRST" && atl != "APPLY FAILED":
		word = atl // before CI: a failed plan also fails CI, and PLAN FAILED says more
	case pr.Checks == "fail":
		word = "CI FAILS"
	case pr.Checks == "none" && !NoCI(pr, now):
		// CI may not have started yet. A PR no CI runs on read NO CHECKS for good and was merged by hand (4 of 242
		// merges in a week, audit 2026-12-08); past CIStartWait it goes on to GitHub's own rules below.
		word = "NO CHECKS"
	case pr.Checks != "pass" && pr.Checks != "none": // "none" here is NoCI
		word = "CI RUNNING"
	case pr.Review == "REVIEW_REQUIRED" || pr.Review == "CHANGES_REQUESTED":
		// A review blocks only when GitHub says this repo needs one or a reviewer asked for changes. A repo with no
		// review rule reports no decision (""); its merge still waits for GitHub's own CLEAN below.
		word = "UNAPPROVED"
	case pr.Bot == "changes":
		word = "BOT: FIX"
	case pr.Bot == "comment":
		word = "BOT: READ"
	case pr.Bot == "stale":
		word = "BOT: OLD"
	case atl != "":
		word = atl // an infra PR whose plan is not applied yet: merging it would leave the change unapplied
	case pr.MergeState == "BEHIND":
		word = "BEHIND"
	case g.Kind == Merge && (pr.MergeState == "UNKNOWN" || pr.Mergeable == "UNKNOWN"):
		word = "CHECKING" // GitHub is still working out whether it can merge (just after main or the branch moved)
	case g.Kind == Merge && !github.MergeableState(pr.MergeState):
		word = pr.MergeState
		if word == "" {
			word = "BLOCKED"
		}
	case now.Sub(pr.ReadAt) >= Fresh:
		word = "STALE"
	}
	return Check{Refusal: word, Pips: pips}
}

// Ready reports whether a merge of pr would pass every check a hold makes, apart from the age of the read. The READY
// TO MERGE light and the hold share this one rule, so the light never promises a merge the hold would refuse.
func Ready(pr *github.PR) bool {
	if pr == nil {
		return false
	}
	return Preflight(Gate{Kind: Merge}, pr, pr.ReadAt).Refusal == ""
}

// PreflightBatch checks each step; the batch's refusal is its first step's refusal, with the step number.
func PreflightBatch(g Gate, prs map[string]github.PR, now time.Time) (Check, []Check) {
	var steps []Check
	first := ""
	for i, s := range g.Steps {
		var pr *github.PR
		if p, ok := prs[s.Key()]; ok {
			pr = &p
		}
		c := Preflight(s, pr, now)
		steps = append(steps, c)
		if first == "" && c.Refusal != "" {
			first = strconv.Itoa(i+1) + ": " + c.Refusal
		}
	}
	return Check{Refusal: first, Pips: []Pip{}}, steps
}

// Argv is the gh command the deck runs, rebuilt from the structure and pinned to the head it checked. nil when it
// cannot be built safely.
func Argv(g Gate, pr *github.PR) []string {
	repo := g.Repo
	if repo == "" && pr != nil {
		repo = pr.Repo
	}
	if repo == "" || !repoRx.MatchString(repo) || g.Number <= 0 {
		return nil
	}
	n := strconv.Itoa(g.Number)
	switch g.Kind {
	case Merge:
		if pr == nil || !shaRx.MatchString(pr.HeadOid) || len(pr.HeadOid) != 40 {
			return nil
		}
		a := []string{"pr", "merge", n, "--repo", repo, "--" + g.Method, "--match-head-commit", pr.HeadOid}
		if g.DeleteBranch {
			a = append(a, "--delete-branch")
		}
		// Free text goes in as one argument each; there is no shell to read it.
		if g.Subject != "" {
			a = append(a, "--subject", g.Subject)
		}
		if g.Body != "" {
			a = append(a, "--body", g.Body)
		}
		return a
	case Apply:
		body := "atlantis apply"
		for _, o := range [][2]string{{"-d", g.Dir}, {"-p", g.Project}, {"-w", g.Workspace}} {
			if o[1] != "" {
				if !safeArg.MatchString(o[1]) {
					return nil
				}
				body += " " + o[0] + " " + o[1]
			}
		}
		return []string{"pr", "comment", n, "--repo", repo, "--body", body}
	}
	return nil
}

// Result is what running a gate did, as one word for the key and the details for the receipt.
type Result struct {
	OK     bool     `json:"ok"`
	Word   string   `json:"word"`
	Argv   []string `json:"argv,omitempty"`
	Out    string   `json:"out,omitempty"`
	DryRun bool     `json:"dryRun,omitempty"`
	Steps  []Result `json:"steps,omitempty"`
}

// Fetcher reads PRs; Exec runs gh. Both are replaced in tests.
type Fetcher func(ctx context.Context, keys []string) (map[string]github.PR, error)
type Exec func(ctx context.Context, name string, args ...string) ([]byte, error)

// Seen is the PR heads the key showed when you started the hold, by PR key.
type Seen map[string]string

// Run runs a gate. Call it only from a completed hold on that gate's own key. It never uses a shell.
// Each PR is read again at the moment of the hold; if its head moved since the key was drawn, nothing runs, so a
// commit pushed while you looked is never merged unseen. A merge is read back afterwards.
func Run(ctx context.Context, g Gate, seen Seen, fetch Fetcher, exec Exec, dryRun bool) Result {
	if g.Kind == Batch {
		var res Result
		for i, s := range g.Steps {
			r := runOne(ctx, s, seen, fetch, exec, dryRun)
			res.Steps = append(res.Steps, r)
			if !r.OK {
				res.Word = strconv.Itoa(i+1) + ": " + r.Word
				return res
			}
		}
		res.OK, res.DryRun = true, dryRun
		res.Word = strconv.Itoa(len(g.Steps)) + " DONE"
		if dryRun {
			res.Word = "DRY RUN"
		}
		return res
	}
	return runOne(ctx, g, seen, fetch, exec, dryRun)
}

// Checked reads a merge's or an apply's PR again, checks it as a hold does (the head the key showed, then Preflight,
// reading again while GitHub says CHECKING), and gives the gh arguments that do it, pinned to the head it checked.
// word is why it may not run now, and args is nil then. The deck's own run and a run typed into the chat that asked
// for it (actions' gateInChat) share it, so both make the same checks.
func Checked(ctx context.Context, g Gate, seen Seen, fetch Fetcher) (args []string, word string) {
	if g.Kind != Merge && g.Kind != Apply {
		return nil, "RUN BY HAND"
	}
	key := g.Key()
	if key == "" {
		return nil, "NO PR"
	}
	read := func() (github.PR, string) {
		prs, err := fetch(ctx, []string{key})
		if err != nil {
			return github.PR{}, "NO GITHUB"
		}
		p, ok := prs[key]
		if !ok {
			return github.PR{}, "NO PR DATA"
		}
		if h := seen[key]; h != "" && p.HeadOid != h {
			return p, "NEW PUSH"
		}
		return p, ""
	}
	p, w := read()
	if w != "" {
		return nil, w
	}
	c := Preflight(g, &p, p.ReadAt)
	for i := 0; c.Refusal == "CHECKING" && i < CheckReads; i++ {
		select {
		case <-ctx.Done():
			return nil, "CHECKING"
		case <-time.After(CheckWait):
		}
		if p, w = read(); w != "" {
			return nil, w
		}
		c = Preflight(g, &p, p.ReadAt)
	}
	if c.Refusal != "" {
		return nil, c.Refusal
	}
	a := Argv(g, &p)
	if a == nil {
		return nil, "CAN'T BUILD"
	}
	return a, ""
}

func runOne(ctx context.Context, g Gate, seen Seen, fetch Fetcher, exec Exec, dryRun bool) Result {
	a, word := Checked(ctx, g, seen, fetch)
	if word != "" {
		return Result{Word: word}
	}
	key := g.Key()
	argv := append([]string{github.GH}, a...)
	if dryRun {
		return Result{OK: true, DryRun: true, Word: "DRY RUN", Argv: argv}
	}
	cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	out, err := exec(cctx, github.GH, a...)
	o := strings.TrimSpace(string(out))
	if len(o) > 400 {
		o = o[:400]
	}
	if err != nil {
		msg := err.Error()
		if len(msg) > 400 {
			msg = msg[:400]
		}
		return Result{Word: "FAILED", Argv: argv, Out: strings.TrimSpace(o + " " + msg)}
	}
	if g.Kind == Apply {
		return Result{OK: true, Word: "APPLY SENT", Argv: argv, Out: o}
	}
	after, err := fetch(ctx, []string{key})
	if err == nil && after[key].State == "MERGED" {
		return Result{OK: true, Word: "MERGED", Argv: argv, Out: o}
	}
	return Result{Word: "CHECK PR", Argv: argv, Out: o}
}

// ApplyResult reads an apply back from what Atlantis says about the PR's head: "applied" once every project the apply
// names reports applied, "failed" when one reports its apply failed, "applying" while Atlantis says one is in
// progress, "" while nothing has been said.
func ApplyResult(g Gate, pr *github.PR) string {
	if g.Kind != Apply || pr == nil || pr.Atlantis == nil {
		return ""
	}
	hit, applied, applying := 0, 0, false
	for _, p := range pr.Atlantis.Projects {
		if (g.Project != "" && p.Dir != g.Project) || (g.Dir != "" && p.Dir != g.Dir) || (g.Workspace != "" && p.Workspace != g.Workspace) {
			continue
		}
		hit++
		switch p.Applied {
		case "failed":
			return "failed"
		case "applied":
			applied++
		case "applying":
			applying = true
		}
	}
	switch {
	case hit > 0 && applied == hit:
		return "applied"
	case applying: // Atlantis says the apply is in progress: not settled, but not silent either
		return "applying"
	}
	return ""
}

// atlantisRefusal is why an apply cannot run, from what Atlantis says about this head commit; "" when it can. An apply
// with -d (and -w) or -p is checked against that project only; a bare apply against every project Atlantis planned.
// atlantisMergeRefusal is why a PR Atlantis planned cannot merge yet. Atlantis applies before the merge (and merges
// by itself after an apply), and GitHub does not stop a merge whose plan is unapplied, so the deck does: a plan
// that would change something must be applied first. "" when nothing waits for Atlantis.
func atlantisMergeRefusal(pr *github.PR) string {
	if pr.Atlantis == nil {
		return ""
	}
	word := ""
	for _, p := range pr.Atlantis.Projects {
		switch {
		case p.Plan == "failed":
			return planFailed(pr.Atlantis)
		case p.Plan == "planning":
			return "PLANNING"
		case p.Applied == "applying":
			return "APPLYING"
		case p.Applied == "failed":
			word = "APPLY FAILED"
		case p.Changes && p.Applied != "applied" && word == "":
			word = "APPLY FIRST"
		}
	}
	return word
}

// planFailed is a failed plan in words: whose lock stopped it (LOCKED BY #1157), or PLAN FAILED.
func planFailed(a *github.Atlantis) string {
	if w := a.LockWord(); w != "" {
		return w
	}
	return "PLAN FAILED"
}

func atlantisRefusal(g Gate, pr *github.PR) string {
	a := pr.Atlantis
	if a == nil || len(a.Projects) == 0 {
		return "NO PLAN"
	}
	var hit []github.AtlantisProject
	for _, p := range a.Projects {
		switch {
		case g.Project != "" && p.Dir != g.Project:
			continue
		case g.Dir != "" && p.Dir != g.Dir:
			continue
		case g.Workspace != "" && p.Workspace != g.Workspace:
			continue
		}
		hit = append(hit, p)
	}
	if len(hit) == 0 {
		return "NO PLAN"
	}
	applied := 0
	for _, p := range hit {
		switch {
		case p.Plan == "failed":
			return planFailed(a)
		case p.Plan == "planning":
			return "PLANNING"
		case p.Applied == "applying":
			return "APPLYING"
		case p.Applied == "applied":
			applied++
		}
	}
	if applied == len(hit) {
		return "APPLIED"
	}
	if a.Discarded {
		return "PLAN GONE"
	}
	return ""
}
