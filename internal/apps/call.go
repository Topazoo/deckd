package apps

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Call is a video call in progress: Zoom (its meeting helper is running), or Meet or Teams in a browser (the browser
// extension reports a call tab, or deckd reads Safari's). Mic, Cam and Hand are "" when the deck cannot read them;
// Err then says why.
type Call struct {
	App     string    `json:"app"`               // "zoom", "meet", "teams", or "" for no call
	Browser string    `json:"browser,omitempty"` // "Safari" for a call deckd reads there itself; "" for the extension's
	URL     string    `json:"url,omitempty"`     // meet: the meeting's link
	Joined  bool      `json:"joined"`            // meet: in the call, not the waiting room
	Mic     string    `json:"mic"`               // "on", "off" or ""
	Cam     string    `json:"cam"`
	Hand    string    `json:"hand"`  // "up", "down" or "" (the app shows no such control)
	Share   string    `json:"share"` // zoom: "on" while the screen is shared, "off", or "" (its menu shows no such item)
	Leave   bool      `json:"leave"` // the deck can leave this call
	Err     string    `json:"err,omitempty"`
	Since   time.Time `json:"since"`
	menu    []string  // zoom: the Meeting menu's items as last read
}

// MeetLink is a Google Meet meeting: three letters, four, three.
var MeetLink = regexp.MustCompile(`^https://meet\.google\.com/[a-z]{3}-[a-z]{4}-[a-z]{3}(?:[/?#].*)?$`)

// readCall finds a call and reads its controls. A Zoom meeting wins over Meet: a Meet tab may be left open after
// its call. With no call from either, a Meet or Teams tab on show in Safari is read through Accessibility.
func (p *Poller) readCall(ctx context.Context, now time.Time) (changed, refused bool) {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	st := p.State()
	prev := st.Call
	var c Call
	if out, err := p.run(ctx, "/usr/bin/pgrep", "-x", "CptHost"); err == nil && strings.TrimSpace(string(out)) != "" {
		c = p.readZoom(ctx)
	} else if p.calls != nil {
		if m, ok := p.calls.Call(); ok {
			c = m
		}
	}
	if c.App == "" {
		if s, ok := p.readSafariCall(ctx, st); ok {
			c = s
		}
	}
	if c.App != "" {
		c.Since = now
		if prev.App == c.App && !prev.Since.IsZero() {
			c.Since = prev.Since
		}
	}
	refused = c.Err == "ALLOW" || c.Err == "ACCESSIBILITY"
	ext := p.calls != nil && p.calls.Connected()
	unpaired := false
	if r, ok := p.calls.(interface{ Refused() bool }); ok {
		unpaired = r.Refused()
	}
	var pair Pairing
	if w, ok := p.calls.(interface{ Waiting() (string, string, bool) }); ok {
		if code, browser, waiting := w.Waiting(); waiting {
			pair = Pairing{Code: code, Browser: browser}
		}
	}
	p.mu.Lock()
	changed = prev.App != c.App || prev.Browser != c.Browser || prev.URL != c.URL || prev.Mic != c.Mic || prev.Cam != c.Cam || prev.Hand != c.Hand ||
		prev.Share != c.Share || prev.Err != c.Err || prev.Joined != c.Joined || prev.Leave != c.Leave || st.Extension != ext ||
		st.ExtensionRefused != unpaired || st.Pairing != pair
	p.st.Call, p.st.Extension, p.st.ExtensionRefused, p.st.Pairing = c, ext, unpaired, pair
	logf := p.logf
	p.mu.Unlock()
	// Zoom's Meeting menu names are what the keys click, and Zoom renames them between versions: the log keeps them,
	// at the start of a call and when sharing starts or stops, so a key that finds no item can be put right.
	if logf != nil && c.App == "zoom" && len(c.menu) > 0 && (prev.App != "zoom" || prev.Share != c.Share) {
		logf("zoom: Meeting menu: %s", strings.Join(c.menu, ", "))
	}
	return changed, refused
}

// CallTab is the browser tab showing a call in the browser (Meet, Teams), found by its address without the query:
// the extension reports the meeting's path, and the tab's address may carry ?authuser=0 and the like.
func (p *Poller) CallTab() (Tab, bool) {
	st := p.State()
	if st.Call.App != "meet" && st.Call.App != "teams" {
		return Tab{}, false
	}
	want := pagePath(st.Call.URL)
	var best Tab
	found := false
	for _, t := range st.Browser.Tabs {
		if want != "" && pagePath(t.URL) == want && (!found || t.Seen.After(best.Seen)) {
			best, found = t, true
		}
	}
	return best, found
}

// pagePath is a page's host and path, without a trailing slash, query or fragment.
func pagePath(u string) string {
	p, err := url.Parse(u)
	if err != nil || p.Host == "" {
		return ""
	}
	return strings.ToLower(p.Host) + strings.TrimSuffix(p.EscapedPath(), "/")
}

// zoomMenuScript reads the names in Zoom's Meeting menu, which say the state: "Mute audio" while the mic is on,
// "Unmute audio" while it is off, "Start video" while the camera is off.
const zoomMenuScript = `tell application "System Events"
	tell process "zoom.us"
		if not (exists menu bar item "Meeting" of menu bar 1) then return "NOMENU"
		set n to name of every menu item of menu 1 of menu bar item "Meeting" of menu bar 1
	end tell
end tell
set AppleScript's text item delimiters to character id 31
return n as text`

func (p *Poller) readZoom(ctx context.Context) Call {
	c := Call{App: "zoom", Joined: true}
	out, err := p.run(ctx, osascript, "-e", zoomMenuScript)
	switch {
	case err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded):
		// Cut off by the time limit: most likely waiting on macOS's question about controlling System Events, the
		// first read on a Mac. ASKING lets the key point at the question (audit 2026-12-08).
		c.Err = "ASKING"
		return c
	case err != nil:
		c.Err = refusal(out, err)
		return c
	}
	if strings.TrimSpace(string(out)) == "NOMENU" {
		c.Err = "NO MENU"
		return c
	}
	c.menu = strings.Split(strings.TrimSpace(string(out)), unitSep)
	for _, n := range c.menu {
		l := strings.ToLower(n)
		switch {
		case strings.HasPrefix(l, "unmute audio"):
			c.Mic = "off"
		case strings.HasPrefix(l, "mute audio"):
			c.Mic = "on"
		case strings.HasPrefix(l, "start video"):
			c.Cam = "off"
		case strings.HasPrefix(l, "stop video"):
			c.Cam = "on"
		case strings.HasPrefix(l, "stop share"):
			c.Share = "on"
		case strings.HasPrefix(l, "start share") || strings.HasPrefix(l, "share screen"):
			if c.Share == "" { // "Stop Share" says sharing, whichever comes first
				c.Share = "off"
			}
		case strings.HasPrefix(l, "lower hand"):
			c.Hand = "up"
		case strings.HasPrefix(l, "raise hand"):
			c.Hand = "down"
		case strings.HasPrefix(l, "leave meeting") || strings.HasPrefix(l, "end meeting"):
			c.Leave = true
		}
	}
	return c
}

// Control is a call control a key can press: mic, cam, hand, share or leave.
type Control string

const (
	Mic   Control = "mic"
	Cam   Control = "cam"
	Hand  Control = "hand"
	Share Control = "share" // zoom: starting opens Zoom's picker of what to show; stopping stops
	Leave Control = "leave"
)

// Press works a call control in the call State last saw. It re-reads the call afterwards (Refresh) so the key
// shows the new state within a second.
func (p *Poller) Press(ctx context.Context, ctl Control) error {
	c := p.State().Call
	defer p.Refresh("call")
	switch c.App {
	case "meet", "teams":
		if c.Browser == "Safari" {
			return p.pressSafari(ctx, ctl)
		}
		if p.calls == nil {
			return errors.New("NO EXTENSION")
		}
		return p.calls.Press(ctl)
	case "zoom":
		item := zoomItem(c.menu, ctl)
		if item == "" {
			return errors.New("NOT THERE")
		}
		script := `tell application "System Events" to tell process "zoom.us" to click menu item ` + asString(item) +
			` of menu 1 of menu bar item "Meeting" of menu bar 1`
		out, err := p.run(ctx, osascript, "-e", script)
		if err != nil {
			return errors.New(refusal(out, err))
		}
		return nil
	}
	return errors.New("NO CALL")
}

// zoomItem is the Meeting menu item that works ctl, by the names Zoom showed at the last read; "" when none does.
// Only names Zoom itself showed are ever clicked.
func zoomItem(menu []string, ctl Control) string {
	// Whole names, in order of preference: LEAVE takes "Leave meeting" over "End meeting", and never an item that
	// ends the meeting for everyone. It took the first item starting with "leave meeting" or "end meeting", so a
	// host's menu listing "End meeting for all" first would have ended the call for all (audit 2026-12-08).
	names := map[Control][]string{
		Mic:   {"mute audio", "unmute audio"},
		Cam:   {"start video", "stop video"},
		Hand:  {"raise hand", "lower hand"},
		Share: {"stop share", "start share", "share screen"},
		Leave: {"leave meeting", "end meeting"},
	}[ctl]
	for _, want := range names {
		for _, n := range menu {
			l := strings.TrimRight(strings.ToLower(strings.TrimSpace(n)), ".\u2026")
			if l == want && plainName.MatchString(n) {
				return n
			}
		}
	}
	return ""
}

// plainName is a menu name the deck will click: letters, spaces and a little punctuation, and the ellipsis Mac menus end
// an item that opens a window with ("Share Screen…").
var plainName = regexp.MustCompile(`^[A-Za-z][A-Za-z ./'-]{0,60}…?$`)

// AcceptPairing is the deck's hold on a pairing key: it pairs the browser waiting with code, through a CallSource
// that pairs (package bridge), and reads the call again so the key goes.
func (p *Poller) AcceptPairing(code string) error {
	defer p.Refresh("call")
	if a, ok := p.calls.(interface{ Accept(code string) error }); ok {
		return a.Accept(code)
	}
	return ErrNoPairing
}
