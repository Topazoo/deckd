package apps

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

// Tab is one tab open in a browser.
type Tab struct {
	App     string    `json:"app"`    // the browser it is open in, as Browsers names it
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

// Tabs is the tabs of every browser the deck reads (config.Config.TabBrowsers): each browser's tabs together, in the
// order the settings list the browsers, and each browser's front window first, in each window's order.
type Tabs struct {
	Browsers []BrowserRead `json:"browsers"` // how each browser's last read went, in the settings' order
	Tabs     []Tab         `json:"tabs"`
}

// BrowserRead is how one browser's last read went.
type BrowserRead struct {
	App     string    `json:"app"` // as Browsers names it
	Running bool      `json:"running"`
	Err     string    `json:"err,omitempty"` // ALLOW (Automation refused) or FAILED; its tabs are the last good read
	At      time.Time `json:"at"`
}

// Running reports whether any of the browsers is open.
func (d Tabs) Running() bool {
	for _, b := range d.Browsers {
		if b.Running {
			return true
		}
	}
	return false
}

// Refused lists the browsers macOS has not let the deck read (Automation), in the settings' order.
func (d Tabs) Refused() []string {
	var out []string
	for _, b := range d.Browsers {
		if b.Err == "ALLOW" {
			out = append(out, b.App)
		}
	}
	return out
}

// ShortName is a browser's name in a word, for a key: CHROME for Google Chrome, EDGE for Microsoft Edge, BRAVE for
// Brave Browser.
func ShortName(app string) string {
	s := strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(app, "Google "), "Microsoft "), " Browser")
	return strings.ToUpper(strings.TrimSpace(s))
}

var safariIndex = regexp.MustCompile(`^[1-9][0-9]{0,8}$`)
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
	GuardURL bool // Focus checks an optional third argument against the tab’s URL before focusing it.
	// List prints one record per tab, records split by the record separator (character id 30) and fields by the
	// unit separator (character id 31): window id, tab id, "true" for the tab in front of its window, "true" when
	// pinned, URL, title. It prints NOTRUNNING when the browser is not open.
	List string
	// Focus runs with two arguments, a window id and a tab id. It brings that tab and its window forward and the
	// browser to the front. "selected" confirms the front window, selected tab
	// and supplied URL were read back. "sent" or legacy "ok" confirms the request only.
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

// GuardsTabURL reports whether Focus can compare an observed URL before selection.
func GuardsTabURL(app string) bool { return browsers[app].GuardURL }

// Supported reports whether the deck can read and drive the browser named app.
func Supported(app string) bool { _, ok := browsers[app]; return ok }

// BrowserNamed is the browser the deck reads for a name in the settings: its app name ("Google Chrome"), in any case,
// or its short name ("Chrome", "Edge", "Brave"). "" when the deck reads no such browser.
func BrowserNamed(name string) string {
	n := strings.TrimSpace(name)
	if Supported(n) {
		return n
	}
	for _, app := range Browsers() {
		if strings.EqualFold(app, n) || strings.EqualFold(ShortName(app), n) {
			return app
		}
	}
	return ""
}

// TabBrowsers are the browsers the deck reads tabs from, for the names the settings give (config.TabBrowsers), in
// their order, each once; a name the deck cannot read is left out (doctor says so).
func TabBrowsers(names []string) []string {
	var out []string
	for _, n := range names {
		if app := BrowserNamed(n); app != "" && !slices.Contains(out, app) {
			out = append(out, app)
		}
	}
	return out
}

// Ref names a tab for a key's press: its browser, window and tab, "Google Chrome/7/1234". Browser names have no slash.
func (t Tab) Ref() string { return t.App + "/" + t.Window + "/" + t.ID }

// ParseRef reads a Ref, refusing a browser the deck does not read and ids it would not put in a script's arguments.
func ParseRef(ref string) (app, window, tab string, ok bool) {
	app, rest, ok1 := strings.Cut(ref, "/")
	window, tab, ok2 := strings.Cut(rest, "/")
	if !ok1 || !ok2 || !Supported(app) || !ValidTabID(window) || !ValidTabID(tab) {
		return "", "", "", false
	}
	return app, window, tab, true
}

func init() {
	RegisterBrowser("Dia", Browser{GuardURL: true, List: diaList, Focus: diaFocus})
	for _, app := range []string{"Google Chrome", "Brave Browser", "Microsoft Edge", "Vivaldi", "Chromium"} {
		RegisterBrowser(app, chromium(app))
	}
	RegisterBrowser("Safari", Browser{GuardURL: true, List: safariList, Focus: safariFocus})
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
	if application "Dia" is not running then return "missing"
	set wantW to item 1 of argv
	set wantT to item 2 of argv
	tell application "Dia"
		repeat with w in every window
			if (id of w as text) is wantW then
				repeat with t in every tab of w
					if (id of t as text) is wantT then
						if (count of argv) > 2 then
							considering case
								if (URL of t as text) is not (item 3 of argv) then return "changed"
							end considering
						end if
						activate
						focus t
						` + selectedTabByID + `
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
	return Browser{GuardURL: true,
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
	if application ` + name + ` is not running then return "missing"
	set wantW to item 1 of argv
	set wantT to item 2 of argv
	tell application ` + name + `
		repeat with w in every window
			if (id of w as text) is wantW then
				if mode of w is "incognito" then return "missing"
				set i to 0
				repeat with t in every tab of w
					set i to i + 1
					if (id of t as text) is wantT then
						if (count of argv) > 2 then
							considering case
								if (URL of t as text) is not (item 3 of argv) then return "changed"
							end considering
						end if
						if (id of tab i of w as text) is not wantT then return "changed"
						set active tab index of w to i
						set index of w to 1
						activate
						` + selectedTabByID + `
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
	if application "Safari" is not running then return "missing"
	set wantW to item 1 of argv
	set wantT to (item 2 of argv) as integer
	tell application "Safari"
		repeat with w in every window
			if (id of w as text) is wantW then
				if (count of argv) > 2 then
					considering case
						if (URL of tab wantT of w as text) is not (item 3 of argv) then return "changed"
					end considering
				end if
				set current tab of w to tab wantT of w
				set index of w to 1
				activate
				try
					set observedWindow to front window
					if (id of observedWindow as text) is not wantW then return "sent"
					set observedTab to current tab of observedWindow
					if index of observedTab is not wantT then return "sent"
					` + selectedTabURL + `
			end if
		end repeat
	end tell
	return "missing"
end run`

const selectedTabByID = `try
	set observedWindow to front window
	if (id of observedWindow as text) is not wantW then return "sent"
	set observedTab to active tab of observedWindow
	if (id of observedTab as text) is not wantT then return "sent"
	` + selectedTabURL

const selectedTabURL = `if (count of argv) > 2 then
		considering case
			if (URL of observedTab as text) is not (item 3 of argv) then return "sent"
		end considering
	end if
	return "selected"
end try
return "sent"`

// readTabs reads one browser's tabs, app as Browsers names it. changed: its tabs or its error differ from its last
// read; refused: macOS refused. Each browser is read on its own (Poller.reads), so one that hangs, as a browser does
// while macOS's "control it?" question waits, never holds up another's tabs.
func (p *Poller) readTabs(ctx context.Context, app string, inFront bool, now time.Time) (changed, refused bool) {
	b, ok := browsers[app]
	if !ok { // not a browser the deck can read: none of its tabs and no read to report
		p.mu.Lock()
		defer p.mu.Unlock()
		_, had := p.tabsOf[app]
		delete(p.tabsOf, app)
		p.st.Browser = p.allTabs()
		return had, false
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	out, err := p.run(ctx, osascript, "-e", b.List)
	p.mu.Lock()
	defer p.mu.Unlock()
	last := p.tabsOf[app]
	d := browserTabs{read: BrowserRead{App: app, At: now}}
	switch {
	case err == nil && strings.TrimSpace(string(out)) == "NOTRUNNING":
	case err != nil:
		d.tabs = last.tabs
		d.read.Running, d.read.Err = last.read.Running, refusal(out, err)
		refused = d.read.Err == "ALLOW"
	default:
		d.read.Running = true
		d.tabs = parseTabs(string(out))
	}
	if err == nil {
		p.markTabs(app, d.tabs, inFront, now)
	}
	changed = last.read.App == "" || last.read.Running != d.read.Running || last.read.Err != d.read.Err || !sameTabs(last.tabs, d.tabs)
	p.tabsOf[app] = d
	p.st.Browser = p.allTabs()
	return changed, refused
}

// browserTabs is one browser's last read and its tabs.
type browserTabs struct {
	read BrowserRead
	tabs []Tab
}

// markTabs fills in what the deck knows of a fresh read of app's tabs: which window is in front, the tab you are
// looking at, when each was last in front and first seen at its address. It forgets the tabs of app that closed.
// Ids are a browser's own, so the memory is kept per browser (Safari names tabs 1, 2, 3). Under mu.
func (p *Poller) markTabs(app string, tabs []Tab, inFront bool, now time.Time) {
	key := func(t Tab) string {
		k := app + unitSep + t.Window + unitSep + t.ID
		if app == "Safari" { // each window has its own slot 1, reused as tabs move
			k += unitSep + t.URL
		}
		return k
	}
	first := ""
	for i := range tabs {
		t := &tabs[i]
		t.App = app
		if first == "" {
			first = t.Window
		}
		t.Window1 = t.Window == first
		t.Front = inFront && t.Window1 && t.Active
		if t.Front {
			p.seenF[key(*t)] = now
		}
	}
	live, here := map[string]bool{}, map[string]bool{}
	for i := range tabs {
		k := key(tabs[i])
		live[k] = true
		tabs[i].Seen = p.seenF[k]
		at := k + " " + pagePath(tabs[i].URL)
		if _, ok := p.openedF[at]; !ok {
			p.openedF[at] = now
		}
		tabs[i].Opened, here[at] = p.openedF[at], true
	}
	mine := app + unitSep
	for k := range p.seenF {
		if strings.HasPrefix(k, mine) && !live[k] {
			delete(p.seenF, k)
		}
	}
	for at := range p.openedF {
		if strings.HasPrefix(at, mine) && !here[at] {
			delete(p.openedF, at)
		}
	}
}

// allTabs is every browser's last read and tabs, in the settings' order. Under mu.
func (p *Poller) allTabs() Tabs {
	var d Tabs
	for _, app := range TabBrowsers(p.cfg.TabBrowsers()) {
		b, ok := p.tabsOf[app]
		if !ok {
			continue
		}
		d.Browsers = append(d.Browsers, b.read)
		d.Tabs = append(d.Tabs, b.tabs...)
	}
	return d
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

func sameTabs(a, b []Tab) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, y := a[i], b[i]
		if x.ID != y.ID || x.Window != y.Window || x.Window1 != y.Window1 || x.Title != y.Title || x.URL != y.URL || x.Front != y.Front || x.Active != y.Active || x.Pinned != y.Pinned {
			return false
		}
	}
	return true
}

// FocusTab brings a tab of the browser named app forward. The ids go in as arguments, never into the script's text.
func FocusTab(ctx context.Context, run Runner, app, window, tab string) error {
	_, err := SelectTab(ctx, run, app, window, tab, "")
	return err
}

var ErrTabChanged = errors.New("TAB CHANGED")

// FocusTabURL verifies the exact previously observed URL inside the browser before bringing the tab forward.
func FocusTabURL(ctx context.Context, run Runner, app, window, tab, pageURL string) error {
	if pageURL == "" {
		return errors.New("NO TAB")
	}
	_, err := SelectTab(ctx, run, app, window, tab, pageURL)
	return err
}

// SelectTab distinguishes a selected target observed by the browser from a
// request it accepted. The caller separately checks which app is in front.
func SelectTab(ctx context.Context, run Runner, app, window, tab, pageURL string) (bool, error) {
	b, ok := browsers[app]
	if !ok {
		return false, errors.New("NO BROWSER")
	}
	if !ValidTabID(window) || !ValidTabID(tab) {
		return false, errors.New("not a tab id")
	}
	if app == "Safari" && (pageURL == "" || !safariIndex.MatchString(tab)) {
		return false, errors.New("NO TAB")
	}
	args := []string{"-e", b.Focus, window, tab}
	if pageURL != "" {
		if !b.GuardURL || strings.ContainsAny(pageURL, "\r\n\x00") {
			return false, errors.New("NO TAB")
		}
		args = append(args, pageURL)
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := run(ctx, osascript, args...)
	if err != nil {
		return false, errors.New(refusal(out, err))
	}
	switch strings.TrimSpace(string(out)) {
	case "changed":
		return false, ErrTabChanged
	case "selected":
		return true, nil
	case "sent", "ok":
		return false, nil
	default:
		return false, errors.New("NO TAB")
	}
}

// TabFor finds a tab showing u (samePage) in any browser the deck reads. A browser's front window's tabs win, then
// the one you looked at last.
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

// Keep scheme, path, query and all fragments, including named anchors.
// Only host case and a trailing slash on the path are interchangeable.
func samePage(u string) string {
	p, err := url.Parse(u)
	if err != nil || p.Host == "" || p.User != nil || p.Scheme == "" {
		return ""
	}
	page := strings.ToLower(p.Scheme) + "://" + strings.ToLower(p.Host) + strings.TrimSuffix(p.EscapedPath(), "/")
	if i := strings.IndexAny(u, "?#"); i >= 0 {
		page += u[i:] // even an empty fragment or escaped punctuation is part of the destination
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
