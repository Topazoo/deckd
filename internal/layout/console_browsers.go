package layout

import (
	"crypto/sha256"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/prinbox"
	"github.com/topazoo/deckd/internal/render"
)

func liveBrowser(b apps.BrowserRead, now time.Time) bool {
	return b.Err == "" && !b.At.IsZero() && !b.At.After(now) && now.Sub(b.At) <= 35*time.Second
}
func browserInfo(in Input) ([]string, []apps.Tab, bool) {
	d := in.Apps.Browser
	complete := len(d.Browsers) > 0 && len(d.Browsers) == len(apps.TabBrowsers(in.Cfg.TabBrowsers()))
	var names []string
	var tabs []apps.Tab
	for _, b := range d.Browsers {
		if !liveBrowser(b, in.Now) {
			complete = false
			continue
		}
		if !b.Running {
			continue
		}
		names = append(names, b.App)
		tabs = append(tabs, tabsIn(d, b.App)...)
	}
	sort.SliceStable(names, func(i, j int) bool { return names[i] == in.Snap.Focus.App && names[j] != in.Snap.Focus.App })
	return names, tabs, complete
}
func browserOverview(in Input) Key {
	names, tabs, complete := browserInfo(in)
	detail := itoa(len(tabs)) + plural(len(tabs), " tab", " tabs")
	lane := face.Quiet
	if !complete {
		detail = "Checking"
		if len(names) > 0 {
			detail = itoa(len(tabs)) + "+ tabs"
		}
		if len(in.Apps.Browser.Refused()) > 0 {
			detail = "Allow access"
			lane = face.Warn
		}
	}
	if complete && len(names) == 0 {
		detail = "None open"
	}
	k := hubKey("consolebrowsers", "browsers", "Browsers", detail, lane)
	k.Face.Stack = names
	if len(names) > 1 && !in.Cfg.ConsoleStill {
		k.Face.Anim = face.AnimPlay
		k.Face.Fps = min(20, in.Cfg.Frames())
	}
	return k
}

var tabGroups = []string{"Pinned", "Pull requests", "Docs", "Meetings", "Recent"}

// Only a real, numbered PR belongs in the filter. Keep files/checks tabs
// bound to their original URL, including a specific diff anchor.
func browserPullRequest(u *url.URL) (prinbox.PR, string, bool) {
	if u.Scheme != "https" || !strings.EqualFold(u.Host, "github.com") || u.User != nil {
		return prinbox.PR{}, "", false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 4 || parts[0] == "" || parts[1] == "" || parts[2] != "pull" {
		return prinbox.PR{}, "", false
	}
	number, err := strconv.Atoi(parts[3])
	if err != nil || number <= 0 || strconv.Itoa(number) != parts[3] {
		return prinbox.PR{}, "", false
	}
	section := "PR"
	if len(parts) > 4 {
		switch parts[4] {
		case "files", "changes":
			section = "Diff"
		case "checks":
			section = "CI"
		case "commits":
			section = "Commits"
		}
	}
	return prinbox.PR{Repo: parts[0] + "/" + parts[1], Number: number}, section, true
}

func matchesGroup(t apps.Tab, g string) bool {
	u, err := url.Parse(t.URL)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	switch g {
	case "Pinned":
		return t.Pinned
	case "Pull requests":
		_, _, ok := browserPullRequest(u)
		return ok
	case "Docs":
		return strings.HasPrefix(host, "docs.") || strings.HasPrefix(host, "developer.") || strings.Contains(u.Path, "/docs/") || strings.HasSuffix(host, ".atlassian.net") || host == "notion.so" || host == "www.notion.so"
	case "Meetings":
		return host == "meet.google.com" || host == "teams.microsoft.com" || host == "teams.cloud.microsoft" || host == "teams.live.com" || host == "zoom.us" || strings.HasSuffix(host, ".zoom.us")
	case "Recent":
		return !t.Seen.IsZero() || t.Front
	}
	return false
}

func tabSiteLabel(site string) string {
	fits := func(s string) bool { return render.Advance(s, 22, 700) <= 126 }
	if strings.Contains(site, ".") {
		site = strings.ToLower(site)
	}
	if fits(site) {
		return site
	}
	parts := strings.Split(site, ".")
	for len(parts) > registered(parts) {
		parts = parts[1:]
		if short := strings.Join(parts, "."); fits(short) {
			return short
		}
	}
	if fits(parts[0]) {
		return parts[0]
	}
	return cutToFit(parts[0], fits)
}

func boundTab(t apps.Tab) Key {
	k := browserTabKey(t)
	k.Ident = fmt.Sprintf("tab:%s:%x", t.Ref(), sha256.Sum256([]byte(t.URL)))
	app := apps.ShortName(t.App)
	if t.Pinned {
		app += " •"
	}
	k.Face.Head = app
	k.Face.State = tabSiteLabel(k.Face.State)
	if strings.EqualFold(k.Face.State, k.Face.Name) {
		k.Face.State = ""
		if t.Pinned {
			k.Face.State = "Pinned"
			k.Face.Head = apps.ShortName(t.App)
		}
	}
	if t.Front {
		k.Face.Lane = face.Work
		k.Face.State = "In front"
	}
	u, err := url.Parse(t.URL)
	if err != nil {
		return k
	}
	if p, section, ok := browserPullRequest(u); ok {
		// GitHub puts boilerplate and the fully qualified PR after the first
		// separator. Its shorter repo reference stays visible on every tab.
		title, meta, _ := strings.Cut(t.Title, " · ")
		if i := strings.LastIndex(title, " by "); i > 0 && strings.HasPrefix(meta, "Pull Request #") &&
			!strings.Contains(title[i+4:], " ") && strings.Contains(conventional.ReplaceAllString(title[:i], ""), " ") {
			title = title[:i]
		}
		if strings.HasPrefix(title, "https://") || strings.HasPrefix(title, "Pull Request #") {
			title = ""
		}
		k.Face.Head = inboxPRRef(p)
		k.Face.Name = pullRequestCaption(title, "Pull request")
		if section == "Commits" && render.Advance(app+" "+section, 22, 700) > 126 {
			section = "Log"
		}
		k.Face.State = app + " " + section
	} else if u.Host != "meet.google.com" && !(u.Host == "github.com" && strings.Contains(u.Path, "/issues/")) {
		title := strings.TrimSpace(t.Title)
		for _, sep := range []string{" - ", " | ", " · ", " — ", " – "} {
			title, _, _ = strings.Cut(title, sep)
		}
		if title != "" && !strings.Contains(title, "://") {
			k.Face.Name = listCaption(title, k.Face.Name)
		}
	}
	return k
}

// Browser bookmarks and open tabs are different datasets. Give library
// destinations their real list counts and reserve "tabs" for browser reads.
func browserLibraries(in Input) []Key {
	items := []Key{}
	add := func(k Key, n int) {
		if k.Tap != nil {
			k.Face.State = itoa(n) + plural(n, " link", " links")
			items = append(items, k)
		}
	}
	add(docsKey(in), len(in.Cfg.Docs))
	sites := map[string]bool{}
	for _, link := range in.Cfg.Sites {
		sites[firstNonEmpty(link.URL, link.Path)] = true
	}
	for _, link := range linksOf(in, "site") {
		sites[link.url] = true
	}
	add(sitesKey(in), len(sites))
	a := artifactsKey(in)
	a.Face.Name = "Artifacts"
	add(a, len(linksOf(in, "artifact")))
	return items
}

// Tabs with the same heading, subject and site can be different live
// destinations. Keep each reachable and number only those that look alike.
func distinguishTabs(items []Key) {
	type card struct{ head, title, state string }
	matches := make(map[card][]int)
	for i, k := range items {
		if k.Tap == nil || k.Tap.Kind != "tab" {
			continue
		}
		f := k.Face
		id := card{f.Head, f.Name, f.State}
		matches[id] = append(matches[id], i)
	}
	for _, indices := range matches {
		if len(indices) < 2 {
			continue
		}
		for i, index := range indices {
			f := &items[index].Face
			label := itoa(i+1) + "/" + itoa(len(indices))
			if t := f.Head + " " + label; render.Advance(t, 22, 700) <= 124 {
				f.Head = t
				continue
			}
			if t := f.State + " " + label; render.Advance(t, 22, 700) <= 126 {
				f.State = t
				continue
			}
			// Leave room for a long PR number or browser name.
			f.Name = listCaption(label+" "+f.Name, label)
		}
	}
}

func browserDirectory(in Input) (string, string, []Key) {
	names, ts, current := browserInfo(in)
	scope := queueNumber(len(ts), current) + plural(len(ts), " tab", " tabs")
	var items []Key
	if in.View.ID != "" {
		id := in.View.ID
		var rows []apps.Tab
		for _, t := range ts {
			if t.App == id || matchesGroup(t, id) {
				rows = append(rows, t)
			}
		}
		sort.SliceStable(rows, func(i, j int) bool {
			a, b := rows[i], rows[j]
			if a.Front != b.Front {
				return a.Front
			}
			return a.Seen.After(b.Seen)
		})
		seen := map[string]bool{}
		for _, t := range rows {
			key := boundTab(t)
			if seen[key.Ident] {
				continue
			}
			seen[key.Ident] = true
			items = append(items, key)
		}
		distinguishTabs(items)
		count := len(items)
		if apps.Supported(id) {
			for _, name := range names {
				if name == id {
					current = true
				}
			}
			id = apps.ShortName(id)
		}
		if count == 0 {
			if current {
				items = append(items, flatKey("browsers", "No tabs", "In this view", face.Quiet, "tabs:none"))
			} else {
				items = append(items, flatKey("browsers", "No reading", "Check access", face.Warn, "tabs:unread"))
			}
		}
		return id, queueNumber(count, current) + plural(count, " tab", " tabs"), items
	}
	route := func(id, icon, title string, n int, isApp bool) Key {
		k := hubKey("consolebrowsers", icon, title, queueNumber(n, current || isApp)+plural(n, " tab", " tabs"), face.Quiet)
		k.Tap.ID = id
		k.Ident += ":" + id
		if isApp {
			k.Face.Stack = []string{id}
			if id == in.Snap.Focus.App {
				k.Face.Lane = face.Work
			}
		}
		return k
	}
	for _, app := range names {
		items = append(items, route(app, "browsers", apps.ShortName(app), len(tabsIn(in.Apps.Browser, app)), true))
	}
	// A denied app leads to the same settings panel as every other denied
	// app. One access button and one retry are enough for the entire read.
	var denied, retry []string
	for _, b := range in.Apps.Browser.Browsers {
		if b.Err == "ALLOW" {
			denied = append(denied, b.App)
		} else if !liveBrowser(b, in.Now) {
			retry = append(retry, b.App)
		}
	}
	affected := func(appsList []string) string {
		if len(appsList) == 1 {
			return apps.ShortName(appsList[0])
		}
		return itoa(len(appsList)) + " browsers"
	}
	if len(denied) > 0 {
		k := allowKey(denied[0])
		k.Face.Name, k.Face.State = "Allow tabs", affected(denied)
		k.Ident = "browser:access"
		items = append(items, k)
	}
	if len(retry) > 0 {
		items = append(items, Key{Face: face.Key{Kind: face.Tile, Icon: "warning", Name: "Retry tabs", State: affected(retry), Lane: face.Warn}, Tap: &Action{Kind: "refresh", Text: "browser", Label: "read tabs"}, Ident: "browser:retry"})
	}
	icons := []string{"stack", "git-pull-request", "book-open-text", "users", "clock-counter-clockwise"}
	for i, g := range tabGroups {
		n := 0
		for _, t := range ts {
			if matchesGroup(t, g) {
				n++
			}
		}
		title := g
		if g == "Docs" {
			title = "Doc tabs"
		}
		if g == "Pull requests" {
			title = "PR tabs"
		}
		items = append(items, route(g, icons[i], title, n, false))
	}
	items = append(items, browserLibraries(in)...)
	if len(items) < 13 {
		sort.SliceStable(ts, func(i, j int) bool { return ts[i].Seen.After(ts[j].Seen) })
		seen := map[string]bool{}
		for _, t := range ts {
			if len(items) >= 13 {
				break
			}
			if t.URL != "" && !seen[t.URL] && (!t.Seen.IsZero() || t.Pinned || t.Front) {
				items = append(items, boundTab(t))
				seen[t.URL] = true
			}
		}
	}
	distinguishTabs(items)
	return "Browsers", scope, items
}
