package github

import (
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Atlantis is what Atlantis says about a PR's head commit: one entry per project it planned there, from its commit
// statuses, and whether those plans still stand, from its newest comments. Atlantis keeps a project's status at
// success after it discards the plan (an unlock, or a newer plan elsewhere), so the statuses alone cannot say a plan
// is gone; a discard comment newer than the newest plan comment can.
type Atlantis struct {
	Projects  []AtlantisProject `json:"projects"`
	Discarded bool              `json:"discarded"`
	// PlanURL is the newest "Ran Plan" comment by Atlantis, where the plan itself can be read; empty when there is
	// none among the comments read, or the plans were discarded after it.
	PlanURL string `json:"planURL,omitempty"`
	// LockedBy are the PRs whose unapplied plans hold the locks that stopped this PR's newest plan, as Atlantis's
	// newest Ran Plan comment names them; empty when none did.
	LockedBy []int `json:"lockedBy,omitempty"`
}

// LockWord is a plan stopped by other PRs' locks in a few words, LOCKED BY #1157 or LOCKED BY 3 PRS; "" when no lock
// stopped it.
func (a *Atlantis) LockWord() string {
	switch {
	case a == nil || len(a.LockedBy) == 0:
		return ""
	case len(a.LockedBy) == 1:
		return "LOCKED BY #" + strconv.Itoa(a.LockedBy[0])
	}
	return "LOCKED BY " + strconv.Itoa(len(a.LockedBy)) + " PRS"
}

// lockRx is Atlantis's words for a project another PR's unapplied plan has locked, in a Ran Plan comment.
var lockRx = regexp.MustCompile(`currently locked by an unapplied plan from pull #(\d{1,7})`)

// locksIn are the PRs a Ran Plan comment says hold locks, each once, in the order named.
func locksIn(body string) []int {
	var out []int
	for _, m := range lockRx.FindAllStringSubmatch(body, -1) {
		if n, err := strconv.Atoi(m[1]); err == nil && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

// AtlantisProject is one planned project, named as Atlantis names it in the status: a folder and workspace, or a
// project name (Dir set, Workspace empty).
type AtlantisProject struct {
	Dir       string `json:"dir"`
	Workspace string `json:"workspace"`
	Plan      string `json:"plan"`    // "no changes", "1 to add, 0 to change, 0 to destroy", "planned", "failed", "planning"
	Changes   bool   `json:"changes"` // the plan would change something (true when the status does not say)
	Applied   string `json:"applied"` // "", "applied", "failed", "applying"
}

var planCountsRx = regexp.MustCompile(`(\d+) to add, (\d+) to change, (\d+) to destroy`)

// atlantisContext reads a commit status name: "atlantis/plan: <dir>/<workspace>", "atlantis/apply: <dir>/<workspace>"
// or the same with a project name. ok is false for any other status, including the overall "atlantis/plan".
func atlantisContext(context string) (kind, dir, ws string, ok bool) {
	for _, k := range []string{"plan", "apply"} {
		rest, found := strings.CutPrefix(context, "atlantis/"+k+": ")
		if !found || rest == "" {
			continue
		}
		if i := strings.LastIndex(rest, "/"); i > 0 && i < len(rest)-1 {
			return k, rest[:i], rest[i+1:], true
		}
		return k, rest, "", true
	}
	return "", "", "", false
}

type atlantisStatus struct{ Context, State, Description string }

type atlantisComment struct {
	At   time.Time
	Body string
	URL  string
}

// readAtlantis builds what Atlantis says from the head commit's statuses and the PR's comments by Atlantis. nil when
// Atlantis has said nothing on this PR.
func readAtlantis(statuses []atlantisStatus, comments []atlantisComment) *Atlantis {
	a := &Atlantis{}
	index := map[string]int{}
	for _, s := range statuses {
		kind, dir, ws, ok := atlantisContext(s.Context)
		if !ok {
			continue
		}
		i, seen := index[dir+"\x00"+ws]
		if !seen {
			a.Projects = append(a.Projects, AtlantisProject{Dir: dir, Workspace: ws})
			i = len(a.Projects) - 1
			index[dir+"\x00"+ws] = i
		}
		p := &a.Projects[i]
		switch kind {
		case "plan":
			switch s.State {
			case "SUCCESS":
				p.Plan, p.Changes = "planned", true
				if strings.Contains(s.Description, "No changes") {
					p.Plan, p.Changes = "no changes", false
				} else if m := planCountsRx.FindStringSubmatch(s.Description); m != nil {
					p.Plan, p.Changes = m[0], m[1] != "0" || m[2] != "0" || m[3] != "0"
				}
			case "FAILURE", "ERROR":
				p.Plan = "failed"
			default:
				p.Plan = "planning"
			}
		case "apply":
			switch s.State {
			case "SUCCESS":
				p.Applied = "applied"
			case "FAILURE", "ERROR":
				p.Applied = "failed"
			default:
				p.Applied = "applying"
			}
		}
	}
	sort.SliceStable(comments, func(i, j int) bool { return comments[i].At.Before(comments[j].At) })
	for _, c := range comments {
		switch {
		case strings.Contains(c.Body, "plans discarded") || strings.Contains(c.Body, "Deleted lock"):
			a.Discarded, a.PlanURL, a.LockedBy = true, "", nil
		case strings.Contains(c.Body, "Ran Plan"):
			// A plan another PR's lock stopped reads FAILURE in the status: the comment says whose lock (audit
			// 2026-12-08: it read PLAN FAILED, as if the change were broken).
			a.Discarded, a.PlanURL, a.LockedBy = false, c.URL, locksIn(c.Body)
		}
	}
	if len(a.Projects) == 0 && !a.Discarded {
		return nil
	}
	return a
}

// Summary is the plan in a few words for a key, such as "2 PROJECTS, 1 CHANGES" or "NO CHANGES".
func (a *Atlantis) Summary() string {
	if a == nil || len(a.Projects) == 0 {
		return ""
	}
	changing := 0
	for _, p := range a.Projects {
		if p.Changes {
			changing++
		}
	}
	if changing == 0 {
		return "NO CHANGES"
	}
	return strconv.Itoa(len(a.Projects)) + " PROJECTS, " + strconv.Itoa(changing) + " CHANGE"
}
