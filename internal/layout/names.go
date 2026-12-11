package layout

import (
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/engine/gates"
	"github.com/topazoo/deckd/internal/engine/github"
	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/render"
	"github.com/topazoo/deckd/internal/render/label"
)

var (
	repoDrop  = map[string]bool{}
	repoShort = map[string]string{}
)

// SetRepoWords sets the words dropped from repo names on keys and the short forms used for others (config).
func SetRepoWords(drop []string, short map[string]string) {
	repoDrop, repoShort = map[string]bool{}, map[string]string{}
	for _, w := range drop {
		repoDrop[strings.ToLower(w)] = true
	}
	for k, v := range short {
		repoShort[strings.ToLower(k)] = v
	}
}

// ShortRepo is a repo or folder name as keys show it, with the configured words dropped and shortened:
// "service-order-subscription" -> "order subs" when "service" is dropped and "subscription" shortens to "subs". Every
// key that names a repo uses it, so one repo has one name across the deck.
func ShortRepo(r string) string {
	r = filepath.Base(strings.TrimSpace(r))
	if r == "." || r == "/" {
		return ""
	}
	var ws []string
	for _, w := range strings.Split(r, "-") {
		if w == "" || repoDrop[strings.ToLower(w)] {
			continue
		}
		if s, ok := repoShort[strings.ToLower(w)]; ok {
			w = s
		}
		ws = append(ws, w)
	}
	if len(ws) == 0 {
		return r
	}
	return strings.Join(ws, " ")
}

// repoNumber names a PR or issue for a key as its repo and number, dropping the repo's last words while the name
// does not pass fits, the key's own test (QUARTERLY LEDGER #32), down to the number alone.
func repoNumber(repo, n string, fits func(string) bool) string {
	words := strings.Fields(strings.ToUpper(repo))
	for ; len(words) > 0; words = words[:len(words)-1] {
		if s := strings.Join(words, " ") + " #" + n; fits(s) {
			return s
		}
	}
	return "#" + n
}

// stateFits is whether s fits a key's last line.
func stateFits(s string) bool { return render.Fits(s, 19) }

// Age is a short age: now, 4m, 3h, 2d.
func Age(d time.Duration) string {
	m := d.Minutes()
	switch {
	case m < 1:
		return "now"
	case m < 60:
		return fmt.Sprintf("%dm", int(m+0.5))
	case m < 1440:
		return fmt.Sprintf("%dh", int(m/60+0.5))
	}
	return fmt.Sprintf("%dd", int(m/1440+0.5))
}

// clock is a time as keys show it: "3PM", "3:30PM".
func clock(t time.Time) string {
	t = t.Local()
	if t.Minute() == 0 {
		return t.Format("3PM")
	}
	return t.Format("3:04PM")
}

// dayClock is a time with its day, so an evening key never leaves "3PM" to guess: "TUE 3PM".
func dayClock(t time.Time) string {
	return strings.ToUpper(t.Local().Format("Mon")) + " " + clock(t)
}

// labelItem is a session as the label rules read it: a name the person gave counts as a name; a derived name only
// stands in for a missing title. The hint (investigation folder or ticket) adds a word when one word says too little.
func labelItem(s live.SessionSnap) label.Item {
	it := label.Item{Title: s.Title, Repo: s.Repo, Hint: s.CaseSlug}
	if s.NameSource == "user" {
		it.Name = s.Name
	} else if it.Title == "" {
		it.Title = s.Name
	}
	// A name in a script the deck would draw wrong (right to left, or with joined letters) is left out, so the chat is
	// named by its other words or its folder (render.CanShow; audit 2026-12-08, lifecycle 8).
	if !render.CanShow(it.Name) {
		it.Name = ""
	}
	if !render.CanShow(it.Title) {
		it.Title = ""
	}
	// Characters no font has (an emoji) are taken out, so the words are measured and centred as drawn.
	it.Name, it.Title = render.Drawable(it.Name), render.Drawable(it.Title)
	if it.Hint == "" && len(s.Jira) > 0 {
		it.Hint = s.Jira[0]
	}
	if len(s.ID) >= 4 {
		it.ShortID = s.ID[:4]
	}
	return it
}

// wholeName is a chat's own name, or its title when it has none, if the key can show every word of it: the
// person's own words beat a shortened label whenever there is room. Empty when it does not fit.
func wholeName(it label.Item) string {
	src := it.Name
	if label.IsAutoName(src) {
		src = it.Title
	}
	src = strings.Join(strings.Fields(src), " ")
	if src == "" || strings.Contains(src, "://") || !render.ChatNameFits(src) {
		return ""
	}
	return src
}

// DisplayName is a session's name as its key shows it: whole when it fits, else at most two short lines of its
// most telling words, joined by a space.
func DisplayName(s live.SessionSnap) string {
	if w := wholeName(labelItem(s)); w != "" {
		return w
	}
	l := label.Of(labelItem(s))
	if len(l.Lines) == 0 || nameless(labelItem(s)) {
		return repoName(s.Repo)
	}
	return strings.Join(l.Lines, " ")
}

// nameless is a chat with neither a name nor a title yet (a new chat before its first reply, or one closed before
// it had one). label.Of answers "?" for it, as label.mjs does; the deck names it by its folder instead.
func nameless(it label.Item) bool {
	return strings.TrimSpace(it.Name) == "" && strings.TrimSpace(it.Title) == ""
}

// repoName is a nameless chat's name: its folder, shortened as the deck shortens repos, else CHAT.
func repoName(repo string) string { return firstNonEmpty(ShortRepo(repo), "chat") }

// distinctNames labels sessions shown together so no two read the same (each label adds its own next word).
func distinctNames(ss []live.SessionSnap) map[string]string {
	items := make([]label.Item, len(ss))
	for i, s := range ss {
		items[i] = labelItem(s)
	}
	short := map[string]string{}
	for i, l := range label.Distinct(items) {
		if len(l.L.Lines) > 0 && !nameless(items[i]) {
			short[ss[i].ID] = strings.Join(l.L.Lines, " ")
		} else {
			short[ss[i].ID] = repoName(ss[i].Repo)
		}
	}
	// Whole names where they fit; any name two chats would share goes back to the labels that tell them apart.
	out, count := map[string]string{}, map[string]int{}
	for i, s := range ss {
		out[s.ID] = short[s.ID]
		if w := wholeName(items[i]); w != "" {
			out[s.ID] = w
		}
		count[strings.ToLower(out[s.ID])]++
	}
	for _, s := range ss {
		if count[strings.ToLower(out[s.ID])] > 1 {
			out[s.ID] = short[s.ID]
		}
	}
	return out
}

var idSeg = regexp.MustCompile(`^[0-9a-f-]{16,}$|^[A-Z0-9]{9,}$|^p\d{10,}$`)

// linkName is what a key calls a link: its title, else the last readable part of its path.
func linkName(l live.LinkSnap) string {
	if l.Title != "" {
		return l.Title
	}
	if l.Kind == "artifact" { // its address is only an id, which no key can show
		return "artifact"
	}
	u, err := url.Parse(l.URL)
	if err == nil {
		segs := strings.Split(strings.Trim(u.Path, "/"), "/")
		for i := len(segs) - 1; i >= 0; i-- {
			s, _ := url.PathUnescape(segs[i])
			if s == "" || idSeg.MatchString(s) || s == "archives" || s == "d" || s == "docs" || s == "artifact" || s == "browse" || s == "issues" {
				continue
			}
			s = strings.TrimSpace(strings.NewReplacer("-", " ", "_", " ").Replace(strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(s, ".html"), ".md"), ".pdf")))
			if s != "" && len(s) <= 40 && !strings.EqualFold(s, "index") {
				return s
			}
			if strings.EqualFold(s, "index") && i > 0 {
				continue // a folder's index page: name it by the folder
			}
			break
		}
	}
	return map[string]string{"artifact": "artifact", "site": "site page", "docs": "docs page"}[l.Kind]
}

// moot reports whether a gate's PRs are all closed or merged: done by hand or elsewhere.
func moot(g live.GateSnap) bool {
	if g.Gate.Kind == gates.Deploy { // a run asks nothing of you unless GitHub says it waits for your approval
		return g.Check.Refusal != ""
	}
	if len(g.PRs) == 0 {
		return false
	}
	for _, p := range g.PRs {
		if p == nil || p.State == "OPEN" {
			return false
		}
	}
	return true
}

// displayCheck is the gate's check for the key: the hold reads GitHub again and checks afresh, so the key does not
// turn STALE while a read is in flight; a stale GitHub source disarms the hold instead.
func displayCheck(g live.GateSnap) gates.Check {
	if g.Gate.Kind == gates.Batch {
		prs := map[string]github.PR{}
		for _, p := range g.PRs {
			if p != nil {
				prs[p.Key] = *p
			}
		}
		at := time.Time{}
		for _, p := range prs {
			if p.ReadAt.After(at) {
				at = p.ReadAt
			}
		}
		c, _ := gates.PreflightBatch(g.Gate, prs, at)
		return c
	}
	var p *github.PR
	if len(g.PRs) > 0 {
		p = g.PRs[0]
	}
	at := time.Time{}
	if p != nil {
		at = p.ReadAt
	}
	return gates.Preflight(g.Gate, p, at)
}

// GateOn reports whether the person turned this kind of gate on (config "gates": "merge", "apply"). A batch needs
// every one of its kinds on. With no config every gate shows its PR's status and none can run.
func GateOn(c *config.Config, g gates.Gate) bool {
	if c == nil {
		return false
	}
	if g.Kind == gates.Batch {
		for _, s := range g.Steps {
			if !c.GateOn(s.Kind) {
				return false
			}
		}
		return len(g.Steps) > 0
	}
	return c.GateOn(g.Kind)
}

// myPRs are your open PRs that your live chats mention, as GitHub last said.
func myPRs(in Input) []github.PR {
	seen := map[string]bool{}
	var out []github.PR
	for _, s := range in.Snap.Sessions {
		for _, k := range s.PRs {
			if p, ok := in.Snap.PRs[k]; ok && !seen[k] && p.State == "OPEN" && gates.Mine(p.Author) {
				seen[k] = true
				out = append(out, p)
			}
		}
		for _, g := range s.Gates {
			for _, p := range g.PRs {
				if p != nil && !seen[p.Key] && p.State == "OPEN" && gates.Mine(p.Author) {
					seen[p.Key] = true
					out = append(out, *p)
				}
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// githubStale reports whether GitHub's data is too old to act on, and how old it is in minutes.
func githubStale(in Input) (bool, int) {
	if src, ok := in.Snap.Sources["github"]; ok && src.Stale {
		return true, int(in.Now.Sub(src.At).Minutes())
	}
	return false, 0
}

func lastSeg(p string) string {
	p = strings.TrimRight(p, "/")
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}

func firstNonEmpty(vs ...string) string {
	for _, v := range vs {
		if v != "" {
			return v
		}
	}
	return ""
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
