package apps

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Tab is one tab open in Dia.
type Tab struct {
	Window  string    `json:"window"` // the window's id
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	URL     string    `json:"url"`
	Active  bool      `json:"active"` // the selected tab of its window
	Pinned  bool      `json:"pinned"`
	Front   bool      `json:"front"`   // the tab he is looking at: the active tab of Dia's front window while Dia is in front
	Seen    time.Time `json:"seen"`    // when the deck last saw it in front; zero: not since the deck started
	Window1 bool      `json:"window1"` // in Dia's front window
}

// Dia is the browser's tabs, front window first, in each window's order.
type Dia struct {
	Running bool      `json:"running"`
	Tabs    []Tab     `json:"tabs"`
	Err     string    `json:"err,omitempty"` // ALLOW (Automation refused) or FAILED; the tabs are the last good read
	At      time.Time `json:"at"`
}

var diaID = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,80}$`)

// ValidTabID reports whether s may name a Dia window or tab in a script.
func ValidTabID(s string) bool { return diaID.MatchString(s) }

const (
	unitSep   = "\x1f"
	recordSep = "\x1e"
)

// diaScript lists the tabs of each window's open space: one record per tab, fields split by the unit separator. As
// Dia's own Raycast extension reads them: one Apple Event per window (properties of every tab), and a tab whose
// fields cannot be read is skipped instead of failing the whole read.
const diaScript = `if application "Dia" is not running then return "NOTRUNNING"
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

// readDia reads the tabs. changed: the tabs or the error differ from the last read; refused: macOS refused.
func (p *Poller) readDia(ctx context.Context, diaInFront bool, now time.Time) (changed, refused bool) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	out, err := p.run(ctx, osascript, "-e", diaScript)
	d := Dia{At: now}
	switch {
	case err == nil && strings.TrimSpace(string(out)) == "NOTRUNNING":
	case err != nil:
		d = p.State().Dia
		d.Err = refusal(out, err)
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
			t.Front = diaInFront && t.Window1 && t.Active
			if t.Front {
				p.seenF[t.ID] = now
			}
		}
		live := map[string]bool{}
		for i := range d.Tabs {
			live[d.Tabs[i].ID] = true
			d.Tabs[i].Seen = p.seenF[d.Tabs[i].ID]
		}
		for id := range p.seenF {
			if !live[id] {
				delete(p.seenF, id)
			}
		}
	}
	changed = !sameTabs(p.st.Dia, d)
	p.st.Dia = d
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

func sameTabs(a, b Dia) bool {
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

// FocusTab brings a Dia tab and its window forward, and Dia to the front. The ids go in as arguments, never into the
// script's text, and windows and tabs are found by walking them, as Dia's own Raycast extension does.
func FocusTab(ctx context.Context, run Runner, window, tab string) error {
	if !ValidTabID(window) || !ValidTabID(tab) {
		return errors.New("not a tab id")
	}
	out, err := run(ctx, osascript, "-e", focusScript, window, tab)
	if err != nil {
		return errors.New(refusal(out, err))
	}
	if strings.TrimSpace(string(out)) != "ok" {
		return errors.New("NO TAB")
	}
	return nil
}

const focusScript = `on run argv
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

// TabFor finds an open tab showing u (samePage). The front window's tabs win, then the one he looked at last.
func TabFor(d Dia, u string) (Tab, bool) {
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
