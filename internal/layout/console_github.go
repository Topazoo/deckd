package layout

import (
	"fmt"
	"strings"
	"time"

	"github.com/topazoo/deckd/internal/engine/github"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/prinbox"
	"github.com/topazoo/deckd/internal/render"
)

func init() {
	RegisterTile(prinbox.Key, one(consoleGitHubKey))
	RegisterPage(prinbox.Key, consoleGitHubPage)
}

func inboxStatus(l prinbox.List, now time.Time) string {
	switch {
	case l.At.IsZero() && l.Unavailable:
		return "No data"
	case l.At.IsZero():
		return "Reading"
	case !l.Fresh(now):
		return "Stale"
	case l.Partial:
		return "Partial"
	}
	return ""
}

// The account searches have different clocks from the chat-linked PRs.
// A failed search never asserts that there are zero requests or passing checks.
func inboxSignal(s prinbox.Snapshot, now time.Time) (string, face.Lane) {
	if state := inboxStatus(s.Authored, now); state != "" {
		return state, face.Warn
	}
	failed, running, unknown := 0, 0, 0
	for _, p := range s.Authored.Rows {
		switch p.Checks {
		case "fail":
			failed++
		case "pending":
			running++
		case "":
			unknown++
		}
	}
	switch {
	case failed > 0:
		return itoa(failed) + " failing CI", face.Stall
	case inboxStatus(s.Reviews, now) != "":
		return "Check reviews", face.Warn
	case len(s.Reviews.Rows) > 0:
		return itoa(len(s.Reviews.Rows)) + " to review", face.Turn
	case running > 0:
		return itoa(running) + " running", face.Work
	case unknown > 0:
		return itoa(unknown) + " CI unknown", face.Warn
	}
	return itoa(len(s.Authored.Rows)) + " open", face.Quiet
}

func consoleGitHubKey(in Input) Key {
	s, _ := in.Ext[prinbox.Key].(prinbox.Snapshot)
	state, lane := inboxSignal(s, in.Now)
	k := hubKey(prinbox.Key, "github-logo", "GitHub", state, lane)
	k.Tap.ID = "inbox"
	if s.Authored.Fresh(in.Now) && !s.Authored.Partial {
		k.Face.Badge = itoa(len(s.Authored.Rows))
	}
	return k
}

type inboxFilter struct {
	id, icon, label string
	lane            face.Lane
	match           func(prinbox.PR) bool
}

// The middle row partitions all authored PRs including drafts. The last row
// filters the same PRs by draft and review state, independently of CI.
var inboxFilters = []inboxFilter{
	{"open", "git-pull-request", "My open PRs", face.Quiet, nil},
	{"reviews", "users", "To review", face.Turn, nil},
	{"fail", "x-circle", "CI failed", face.Stall, func(p prinbox.PR) bool { return p.Checks == "fail" }},
	{"pending", "circle-notch", "CI running", face.Work, func(p prinbox.PR) bool { return p.Checks == "pending" }},
	{"pass", "check-circle", "CI passed", face.OK, func(p prinbox.PR) bool { return p.Checks == "pass" }},
	{"none", "hourglass-medium", "No checks", face.Quiet, func(p prinbox.PR) bool { return p.Checks == "none" }},
	{"unknown", "question", "CI unknown", face.Warn, func(p prinbox.PR) bool { return p.Checks == "" }},
	{"draft", "file-text", "Drafts", face.Quiet, func(p prinbox.PR) bool { return p.Draft }},
	{"required", "users", "Await review", face.Quiet, func(p prinbox.PR) bool { return p.Review == "REVIEW_REQUIRED" }},
	{"changes", "chat-circle-text", "Need edits", face.Turn, func(p prinbox.PR) bool { return p.Review == "CHANGES_REQUESTED" }},
	{"approved", "shield-check", "Approved", face.Quiet, func(p prinbox.PR) bool { return p.Review == "APPROVED" }},
}

func (f inboxFilter) list(s prinbox.Snapshot) prinbox.List {
	if f.id == "reviews" {
		return s.Reviews
	}
	return s.Authored
}

func (f inboxFilter) key(in Input, s prinbox.Snapshot) Key {
	l := f.list(s)
	state, lane := inboxStatus(l, in.Now), face.Quiet
	if state == "" {
		count := 0
		for _, p := range l.Rows {
			if f.match == nil || f.match(p) {
				count++
			}
		}
		state = itoa(count) + plural(count, " PR", " PRs")
		if f.id == "reviews" {
			state = itoa(count) + " direct"
		}
		if count > 0 {
			lane = f.lane
		}
	}
	k := hubKey(prinbox.Key, f.icon, f.label, state, lane)
	k.Ident += ":" + f.id
	k.Tap.ID = f.id
	return k
}

// Tracked PRs and plans stay on the original paths. All merge and apply
// actions still require the original hub data and their own guarded hold.
func consoleGitHubPage(in Input) (string, string, []Key) {
	s, _ := in.Ext[prinbox.Key].(prinbox.Snapshot)
	if in.View.ID == "inbox" {
		return githubFront(in, s)
	}
	for _, f := range inboxFilters {
		if f.id == in.View.ID {
			return f.page(in, f.list(s))
		}
	}
	var keys []Key
	for _, f := range inboxFilters {
		keys = append(keys, f.key(in, s))
		if f.id == "reviews" {
			keys = append(keys, trackedPullRequests(in))
		}
	}
	plans := plansKey(in)
	planState := plans.Face.Name + " to apply"
	if !atlantisOn(in) {
		planState = "Atlantis off"
	} else if !transcriptCoverage(in) {
		planState = "Partial feed"
	}
	keys = append(keys, hubKey("plans", "stack", "Plans", planState, plans.Face.Lane))
	return "Filters", inboxReadAge(in, s), keys
}

func trackedPullRequests(in Input) Key {
	tracked := prsKey(in)
	state, lane := tracked.Face.State, tracked.Face.Lane
	if tracked.Face.Kind == face.Count {
		switch {
		case tracked.Face.StaleMin != nil:
			state, lane = "Stale", face.Quiet
		case !nowKnown(in, "github"):
			state, lane = "No fresh data", face.Quiet
		case tracked.Face.Name == "0":
			state = itoa(len(myPRs(in))) + " open"
		default:
			state = tracked.Face.Name + " to merge"
		}
	}
	return hubKey("prs", "git-merge", "Chat PRs", state, lane)
}

func inboxReadAge(in Input, s prinbox.Snapshot) string {
	state := inboxStatus(s.Authored, in.Now)
	if state == "" {
		state = Age(in.Now.Sub(s.Authored.At))
		if state == "now" {
			state = "Just read"
		} else {
			state += " ago"
		}
	}
	return state
}

func (f inboxFilter) page(in Input, l prinbox.List) (string, string, []Key) {
	var keys []Key
	for _, p := range l.Rows {
		if f.match == nil || f.match(p) {
			keys = append(keys, inboxPRKey(p, l.Fresh(in.Now)))
		}
	}
	state := inboxStatus(l, in.Now)
	if state == "" {
		state = itoa(len(keys)) + plural(len(keys), " PR", " PRs")
	} else if len(keys) > 0 {
		state = fmt.Sprintf("%s · %d", state, len(keys))
	}
	if len(keys) == 0 {
		text := "No matches"
		if !l.Fresh(in.Now) || l.Partial {
			text = "List unknown"
		}
		keys = append(keys, flatKey(f.icon, text, "", face.Quiet, "github:empty:"+f.id))
	}
	scope := "My open PRs"
	if f.id == "reviews" {
		scope = "Requests"
	}
	keys = append(keys, urlKey("github-logo", "GitHub search", scope, prinbox.SearchURL(f.id == "reviews"), "github:search:"+f.id))
	return f.label, state, keys
}

func inboxPRKey(p prinbox.PR, fresh bool) Key {
	state, lane, icon := "CI unknown", face.Quiet, "question"
	switch {
	case !fresh:
		state, icon = "Last seen", "clock-counter-clockwise"
	case p.Checks == "fail":
		state, lane, icon = "CI failed", face.Stall, "x-circle"
	case p.Checks == "pending":
		state, lane, icon = "CI running", face.Work, "circle-notch"
	case p.Checks == "pass":
		state, lane, icon = "CI passed", face.OK, "check-circle"
	case p.Checks == "none":
		state, icon = "No checks", "git-pull-request"
	}
	if p.Draft && fresh {
		switch p.Checks {
		case "none":
			state = "Draft · no CI"
		case "pending":
			state = "Draft running"
		case "fail", "pass":
			state = "Draft · " + strings.TrimPrefix(state, "CI ")
		default:
			state = "Draft · CI ?"
		}
	}
	ref := inboxPRRef(p)
	title := pullRequestCaption(p.Title, ref)
	key := github.Key(p.Repo, p.Number)
	k := urlKey(icon, title, state, p.URL(), "github:pr:"+key)
	k.Face.Head = ref
	k.Face.Lane, k.Face.Subject, k.Tap.Label = lane, p.Title, "Open "+key
	return k
}

// List titles take two lines at 12 physical pixels. Match the renderer’s
// spacing before measuring. Bound the candidate words for long external titles.
var captionSpaces = strings.NewReplacer("-", " ", "_", " ")

func listCaption(text, fallback string) string {
	words := strings.Fields(captionSpaces.Replace(render.Drawable(text)))
	words = words[:min(len(words), 6)]
	if len(words) == 0 {
		return fallback
	}
	_, _, used, ok := render.Pack(words, []float64{24}, 700, 124)
	if !ok {
		return fallback
	}
	for used > 1 {
		switch strings.ToLower(words[used-1]) {
		case "of", "for", "the", "a", "with", "to", "in", "from", "on", "and", "or", "by", "into", "&":
			used--
		default:
			return strings.Join(words[:used], " ")
		}
	}
	return words[0]
}

func pullRequestCaption(title, fallback string) string {
	t := strings.TrimSpace(conventional.ReplaceAllString(strings.TrimSpace(title), ""))
	// Dependency PRs often differ only in the package or new version.
	// Skip a common verb only if the original subject does not fit.
	if fields := strings.Fields(t); len(fields) > 1 {
		switch strings.ToLower(fields[0]) {
		case "bump":
			if pkg, versions, ok := strings.Cut(strings.Join(fields[1:], " "), " from "); ok {
				if _, next, ok := strings.Cut(versions, " to "); ok {
					version, _, _ := strings.Cut(next, " ")
					t = pkg + " " + version
				}
			}
		case "add", "update", "implement", "change", "rework", "handle", "rotate", "improve", "ensure", "remove", "enable", "disable", "support", "use":
			first := listCaption(t, fallback)
			if first == captionSpaces.Replace(t) {
				return first
			}
			words := fields[1:]
			if len(words) > 1 {
				switch strings.ToLower(words[0]) {
				case "a", "an", "the":
					words = words[1:]
				}
			}
			if rest := listCaption(strings.Join(words, " "), ""); rest != "" {
				return rest
			}
			// A long object may not fit even on a line by itself. Prefer
			// its recognizable stem and a following noun to a bare verb.
			if len(words) > 0 {
				fits := func(s string) bool { return render.Advance(s, 24, 700) <= 124 }
				stem := cutToFit(render.Drawable(words[0]), fits)
				if stem != "" {
					words[0] = stem
					return listCaption(strings.Join(words, " "), stem)
				}
			}
			return first
		}
	}
	return listCaption(t, fallback)
}

// Keep the exact PR number at the end of the header, even if only the first
// repo word fits. Prefer a whole name over a sliced second word.
func inboxPRRef(p prinbox.PR) string {
	return inboxPRRefWidth(p, 124)
}

func inboxPRRefWidth(p prinbox.PR, width float64) string {
	repo := captionSpaces.Replace(ShortRepo(p.Repo))
	ref := "#" + itoa(p.Number)
	fits := func(t string) bool {
		return render.Advance(t+" "+ref, 22, 700) <= width
	}
	words := strings.Fields(repo)
	for n := min(len(words), 5); n > 0; n-- {
		candidate := strings.Join(words[:n], " ")
		if fits(candidate) {
			return candidate + " " + ref
		}
	}
	if len(words) > 0 {
		runes := []rune(words[0])
		if short := cutToFit(string(runes[:min(len(runes), 16)]), fits); short != "" {
			return short + " " + ref
		}
	}
	return ref
}

// The first press shows work, with filter counts around one row of real PRs.
// Keep the complete filter grid one level deeper and every result reachable.
func githubFront(in Input, s prinbox.Snapshot) (string, string, []Key) {
	f := func(id string) Key {
		for _, filter := range inboxFilters {
			if filter.id == id {
				return filter.key(in, s)
			}
		}
		return Key{}
	}
	all := hubKey(prinbox.Key, "sliders", "Filters", "CI + reviews", face.Quiet)
	rows := []Key{f("open"), f("reviews"), all}
	seen := map[string]bool{}
	show := func(list prinbox.List, match string) {
		if !list.Fresh(in.Now) {
			return
		}
		for _, p := range list.Rows {
			if len(rows) == 8 {
				return
			}
			if seen[p.URL()] || match != "" && p.Checks != match {
				continue
			}
			seen[p.URL()] = true
			k := inboxPRKey(p, true)
			k.Face.Dock = true
			rows = append(rows, k)
		}
	}
	show(s.Reviews, "")
	show(s.Authored, "fail")
	show(s.Authored, "")
	for _, id := range []string{"draft", "required", "changes", "approved", "unknown"} {
		if len(rows) < 8 {
			rows = append(rows, f(id))
		}
	}
	rows = append(rows, f("fail"), f("pending"), f("pass"), f("none"), trackedPullRequests(in))
	return "GitHub", inboxReadAge(in, s), rows
}
