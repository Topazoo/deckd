package apps

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Tab is one tab open in the browser.
type Tab struct {
	Window  string    `json:"window"` // the window's id
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	URL     string    `json:"url"`
	Active  bool      `json:"active"` // the selected tab of its window
	Pinned  bool      `json:"pinned"`
	Front   bool      `json:"front"`   // the tab you are looking at: the active tab of the front window while the browser is in front
	Seen    time.Time `json:"seen"`    // when the deck last saw it in front; zero: not since the deck started
	Window1 bool      `json:"window1"` // in the browser's front window
	Opened  time.Time `json:"opened"`  // when the deck first saw it at this address (the query left out)
}

// Tabs is the browser's tabs, front window first, in each window's order.
type Tabs struct {
	App     string    `json:"app"` // the browser, as Browsers names it; "" when none is set up
	Running bool      `json:"running"`
	Tabs    []Tab     `json:"tabs"`
	Err     string    `json:"err,omitempty"` // ALLOW (Automation refused) or FAILED; the tabs are the last good read
	At      time.Time `json:"at"`
}

var tabID = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,80}$`)

// ValidTabID reports whether s may name a browser window or tab.
func ValidTabID(s string) bool { return tabID.MatchString(s) }

const (
	unitSep   = "\x1f"
	recordSep = "\x1e"
)

// A Browser is a browser the deck reads and drives through AppleScript. Supporting another browser is writing its two
// scripts and registering them under the app's name.
type Browser struct {
	// List prints one record per tab, records split by the record separator (character id 30) and fields by the
	// unit separator (character id 31): window id, tab id, "true" for the tab in front of its window, "true" when
	// pinned, URL, title. It prints NOTRUNNING when the browser is not open.
	List string
	// Focus runs with two arguments, a window id and a tab id. It brings that tab and its window forward and the
	// browser to the front, and prints "ok" (anything else: the tab is gone).
	Focus string
}

var browsers = map[string]Browser{}

// RegisterBrowser adds a browser under its app name, as "tell application" takes it. Call it from an init function.
func RegisterBrowser(app string, b Browser) {
	if _, dup := browsers[app]; dup {
		panic("apps: browser " + app + " registered twice")
	}
	browsers[app] = b
}

// Browsers lists the browsers the deck can read, sorted.
func Browsers() []string {
	out := make([]string, 0, len(browsers))
	for app := range browsers {
		out = append(out, app)
	}
	sort.Strings(out)
	return out
}

// Supported reports whether the deck can read and drive the browser named app.
func Supported(app string) bool { _, ok := browsers[app]; return ok }

func init() {
	RegisterBrowser("Dia", Browser{List: diaList, Focus: diaFocus})
	for _, app := range []string{"Google Chrome", "Brave Browser", "Microsoft Edge", "Vivaldi", "Chromium"} {
		RegisterBrowser(app, chromium(app))
	}
	RegisterBrowser("Safari", Browser{List: safariList, Focus: safariFocus})
}

// diaList lists the tabs of each window's open space: one record per tab, fields split by the unit separator. As
// Dia's own Raycast extension reads them: one Apple Event per window (properties of every tab), and a tab whose
// fields cannot be read is skipped instead of failing the whole read.
const diaList = `if application "Dia" is not running then return "NOTRUNNING"
set US to character id 31
set RS to character id 30
set out to ""
tell application "Dia"
	repeat with w in every window
		try
			set wid to id of w
			set allTabs to properties of every tab of w
			repeat with t in allTabs
				try
					set tid to id of t
					set ttl to ""
					try
						set ttl to title of t
					end try
					if ttl is missing value then set ttl to ""
					set u to ""
					try
						set u to URL of t
					end try
					if u is missing value then set u to ""
					set out to out & wid & US & tid & US & (isFocused of t) & US & (isPinned of t) & US & u & US & ttl & RS
				end try
			end repeat
		end try
	end repeat
end tell
return out`

// diaFocus walks windows and tabs instead of using "whose", and takes the ids as arguments, as Dia's own Raycast
// extension does.
const diaFocus = `on run argv
	set wantW to item 1 of argv
	set wantT to item 2 of argv
	tell application "Dia"
		repeat with w in every window
			if (id of w as text) is wantW then
				repeat with t in every tab of w
					if (id of t as text) is wantT then
						activate
						focus t
						return "ok"
					end if
				end repeat
			end if
		end repeat
	end tell
	return "missing"
end run`

// chromium is the shared scripting dictionary of Chrome and the browsers built on Chromium: tabs have ids, a window
// has an active tab index, and a window comes forward by becoming index 1. Incognito windows are left out.
func chromium(app string) Browser {
	name := asString(app)
	return Browser{
		List: `if application ` + name + ` is not running then return "NOTRUNNING"
set US to character id 31
set RS to character id 30
set out to ""
tell application ` + name + `
	repeat with w in every window
		try
			if mode of w is not "incognito" then
				set wid to id of w
				set ai to active tab index of w
				set tids to id of every tab of w
				set turls to URL of every tab of w
				set ttitles to title of every tab of w
				repeat with i from 1 to count of tids
					set out to out & wid & US & (item i of tids) & US & (i is ai) & US & "false" & US & (item i of turls) & US & (item i of ttitles) & RS
				end repeat
			end if
		end try
	end repeat
end tell
return out`,
		Focus: `on run argv
	set wantW to item 1 of argv
	set wantT to item 2 of argv
	tell application ` + name + `
		repeat with w in every window
			if (id of w as text) is wantW then
				set i to 0
				repeat with t in every tab of w
					set i to i + 1
					if (id of t as text) is wantT then
						set active tab index of w to i
						set index of w to 1
						activate
						return "ok"
					end if
				end repeat
			end if
		end repeat
	end tell
	return "missing"
end run`,
	}
}

// Safari's tabs have no ids: a tab is named by its place in its window, which holds until tabs move.
const safariList = `if application "Safari" is not running then return "NOTRUNNING"
set US to character id 31
set RS to character id 30
set out to ""
tell application "Safari"
	repeat with w in every window
		try
			set wid to id of w
			set ci to index of current tab of w
			set turls to URL of every tab of w
			set tnames to name of every tab of w
			repeat with i from 1 to count of turls
				set out to out & wid & US & i & US & (i is ci) & US & "false" & US & (item i of turls) & US & (item i of tnames) & RS
			end repeat
		end try
	end repeat
end tell
return out`

const safariFocus = `on run argv
	set wantW to item 1 of argv
	set wantT to (item 2 of argv) as integer
	tell application "Safari"
		repeat with w in every window
			if (id of w as text) is (item 1 of argv) then
				set current tab of w to tab wantT of w
				set index of w to 1
				activate
				return "ok"
			end if
		end repeat
	end tell
	return "missing"
end run`

// readTabs reads the browser's tabs. changed: the tabs or the error differ from the last read; refused: macOS refused.
func (p *Poller) readTabs(ctx context.Context, inFront bool, now time.Time) (changed, refused bool) {
	app := p.cfg.Browser
	b, ok := browsers[app]
	if !ok {
		p.mu.Lock()
		defer p.mu.Unlock()
		changed = p.st.Browser.App != "" || p.st.Browser.Running
		p.st.Browser = Tabs{At: now}
		return changed, false
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	out, err := p.run(ctx, osascript, "-e", b.List)
	d := Tabs{App: app, At: now}
	switch {
	case err == nil && strings.TrimSpace(string(out)) == "NOTRUNNING":
	case err != nil:
		d = p.State().Browser
		d.App, d.Err = app, refusal(out, err)
		refused = d.Err == "ALLOW"
	default:
		d.Running = true
		d.Tabs = parseTabs(string(out))
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if err == nil {
		first := ""
		for i := range d.Tabs {
			t := &d.Tabs[i]
			if first == "" {
				first = t.Window
			}
			t.Window1 = t.Window == first
			t.Front = inFront && t.Window1 && t.Active
			if t.Front {
				p.seenF[t.ID] = now
			}
		}
		live, here := map[string]bool{}, map[string]bool{}
		for i := range d.Tabs {
			live[d.Tabs[i].ID] = true
			d.Tabs[i].Seen = p.seenF[d.Tabs[i].ID]
			at := d.Tabs[i].ID + " " + pagePath(d.Tabs[i].URL)
			if _, ok := p.openedF[at]; !ok {
				p.openedF[at] = now
			}
			d.Tabs[i].Opened, here[at] = p.openedF[at], true
		}
		for id := range p.seenF {
			if !live[id] {
				delete(p.seenF, id)
			}
		}
		for at := range p.openedF {
			if !here[at] {
				delete(p.openedF, at)
			}
		}
	}
	changed = !sameTabs(p.st.Browser, d)
	p.st.Browser = d
	return changed, refused
}

func parseTabs(s string) []Tab {
	var out []Tab
	for _, rec := range strings.Split(strings.TrimRight(s, "\n"), recordSep) {
		f := strings.Split(rec, unitSep)
		if len(f) < 6 || !ValidTabID(f[0]) || !ValidTabID(f[1]) {
			continue
		}
		u := f[4]
		if u == "missing value" {
			u = ""
		}
		out = append(out, Tab{Window: f[0], ID: f[1], Active: f[2] == "true", Pinned: f[3] == "true", URL: u,
			Title: strings.TrimSpace(strings.Join(f[5:], " "))})
	}
	return out
}

func sameTabs(a, b Tabs) bool {
	if a.Running != b.Running || a.Err != b.Err || len(a.Tabs) != len(b.Tabs) {
		return false
	}
	for i := range a.Tabs {
		x, y := a.Tabs[i], b.Tabs[i]
		if x.ID != y.ID || x.Title != y.Title || x.URL != y.URL || x.Front != y.Front || x.Active != y.Active || x.Pinned != y.Pinned {
			return false
		}
	}
	return true
}

// FocusTab brings a tab of the browser named app forward. The ids go in as arguments, never into the script's text.
func FocusTab(ctx context.Context, run Runner, app, window, tab string) error {
	b, ok := browsers[app]
	if !ok {
		return errors.New("NO BROWSER")
	}
	if !ValidTabID(window) || !ValidTabID(tab) {
		return errors.New("not a tab id")
	}
	out, err := run(ctx, osascript, "-e", b.Focus, window, tab)
	if err != nil {
		return errors.New(refusal(out, err))
	}
	if strings.TrimSpace(string(out)) != "ok" {
		return errors.New("NO TAB")
	}
	return nil
}

// TabFor finds an open tab showing u (samePage). The front window's tabs win, then the one you looked at last.
func TabFor(d Tabs, u string) (Tab, bool) {
	want := samePage(u)
	if want == "" {
		return Tab{}, false
	}
	var best Tab
	found := false
	for _, t := range d.Tabs {
		if samePage(t.URL) != want {
			continue
		}
		if !found || (t.Window1 && !best.Window1) || (t.Window1 == best.Window1 && t.Seen.After(best.Seen)) {
			best, found = t, true
		}
	}
	return best, found
}

// samePage is u's page: host, path without a trailing slash, and query. The part after # is left out, except an
// app route (#/console?...), which names a different page of the same address.
func samePage(u string) string {
	p, err := url.Parse(u)
	if err != nil || p.Host == "" {
		return ""
	}
	page := strings.ToLower(p.Host) + strings.TrimSuffix(p.EscapedPath(), "/") + "?" + p.RawQuery
	if strings.HasPrefix(p.Fragment, "/") {
		page += "#" + p.Fragment
	}
	return page
}

// Site names a tab's site in a word or two for a key: the host without www, and for a few known places the place
// ("GITHUB", "MEET").
func Site(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return ""
	}
	h := strings.TrimPrefix(strings.ToLower(p.Host), "www.")
	for suffix, name := range knownSites {
		if h == suffix || strings.HasSuffix(h, "."+suffix) {
			return name
		}
	}
	return strings.ToUpper(h)
}

var knownSites = map[string]string{
	"github.com": "GITHUB", "meet.google.com": "MEET", "calendar.google.com": "CALENDAR", "mail.google.com": "GMAIL",
	"docs.google.com": "GOOGLE DOCS", "drive.google.com": "DRIVE", "claude.ai": "CLAUDE", "atlassian.net": "JIRA",
	"slack.com": "SLACK", "zoom.us": "ZOOM", "console.aws.amazon.com": "AWS CONSOLE", "awsapps.com": "AWS PORTAL",
	"linear.app": "LINEAR", "notion.so": "NOTION", "figma.com": "FIGMA", "granola.ai": "GRANOLA",
}
