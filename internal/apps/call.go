package apps

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Call is a video call in progress: Zoom (its meeting helper is running), or Meet or Teams in a browser (the browser
// extension reports a call tab, or deckd reads Safari's). Mic, Cam and Hand are "" when the deck cannot read them;
// Err then says why.
type Call struct {
	Ambiguous bool      `json:"ambiguous,omitempty"` // multiple joined calls, no selected controls
	Target    string    `json:"-"`                   // local source instance, never an address or receipt field
	App       string    `json:"app"`                 // "zoom", "meet", "teams", or "" for no call
	Browser   string    `json:"browser,omitempty"`   // "Safari" for a call deckd reads there itself; "" for the extension's
	URL       string    `json:"url,omitempty"`       // meet: the meeting's link
	Joined    bool      `json:"joined"`              // meet: in the call, not the waiting room
	Mic       string    `json:"mic"`                 // "on", "off" or ""
	Cam       string    `json:"cam"`
	Hand      string    `json:"hand"`            // "up", "down" or "" (the app shows no such control)
	Share     string    `json:"share"`           // "on" while sharing, "off" when a picker is available, "" if unknown
	Focus     bool      `json:"focus,omitempty"` // the paired extension can focus the exact call tab
	Leave     bool      `json:"leave"`           // the deck can leave this call
	Err       string    `json:"err,omitempty"`
	Since     time.Time `json:"since"`
	menu      []string  // zoom: the Meeting menu's items as last read
}

// MeetLink is a Google Meet meeting: three letters, four, three.
var MeetLink = regexp.MustCompile(`^https://meet\.google\.com/[a-z]{3}-[a-z]{4}-[a-z]{3}(?:[/?#].*)?$`)

var ErrMultipleCalls = errors.New("MULTIPLE CALLS")

const (
	ReloadExtension = "RELOAD EXT"
	ReloadTab       = "RELOAD TAB"
)

// NeedsReload means the paired browser or its page can report presence
// but cannot enforce the current per-session checks.
func (c Call) NeedsReload() bool { return c.Err == ReloadExtension || c.Err == ReloadTab }

// Multiple accepts both the structured state and the older error-only marker.
func (c Call) Multiple() bool { return c.Ambiguous || c.Err == ErrMultipleCalls.Error() }

// MultipleCalls contains no target or actionable capabilities.
func MultipleCalls() Call { return Call{Ambiguous: true, Err: ErrMultipleCalls.Error()} }

// A lobby supplies navigation only when no provider reports a joined call.
// Multiple joined sources are never ranked by provider or heartbeat timing.
func combineCalls(a, b Call) Call {
	if a.Multiple() || b.Multiple() || a.Joined && b.Joined {
		return MultipleCalls()
	}
	if a.App == "" || b.Joined {
		return b
	}
	return a
}

func (p *Poller) observeCall(ctx context.Context, st State) Call {
	var c Call
	if out, err := p.run(ctx, "/usr/bin/pgrep", "-x", "CptHost"); err == nil && strings.TrimSpace(string(out)) != "" {
		c = p.readZoom(ctx)
		c.Target = "zoom:" + strings.TrimSpace(string(out))
	}
	if p.calls != nil {
		if m, ok := p.calls.Call(); ok || m.Multiple() {
			c = combineCalls(c, m)
		}
	}
	if c.App == "" && !c.Multiple() {
		if src, ok := p.calls.(interface{ ReloadNeeded() string }); ok {
			c.Err = src.ReloadNeeded()
		}
	}
	if !c.Ambiguous {
		if safari, ok := p.readSafariCall(ctx, st); ok {
			c = combineCalls(c, safari)
		}
	}
	return c
}

func (c Call) sameTarget(other Call) bool {
	return c.App != "" && !c.Ambiguous && !other.Ambiguous && c.App == other.App && c.Joined == other.Joined &&
		c.Browser == other.Browser && c.Target == other.Target && c.URL == other.URL
}

func (p *Poller) readCall(ctx context.Context, now time.Time) (changed, refused bool) {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	st := p.State()
	prev := st.Call
	c := p.observeCall(ctx, st)
	if c.App != "" {
		c.Since = now
		if c.sameTarget(prev) && !prev.Since.IsZero() {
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
	changed = prev.Ambiguous != c.Ambiguous || prev.Target != c.Target || prev.App != c.App || prev.Browser != c.Browser || prev.URL != c.URL || prev.Mic != c.Mic || prev.Cam != c.Cam || prev.Hand != c.Hand ||
		prev.Share != c.Share || prev.Focus != c.Focus || prev.Err != c.Err || prev.Joined != c.Joined || prev.Leave != c.Leave || st.Extension != ext ||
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

// CallTab finds a unique matching tab, refusing duplicate room addresses.
func (p *Poller) CallTab() (Tab, bool) { return p.CallTabFor(p.State().Call) }

func (p *Poller) CallTabFor(c Call) (Tab, bool) {
	st := p.State()
	if c.NeedsReload() || st.Call.NeedsReload() || c.ID() != st.Call.ID() || c.Multiple() || st.Call.Multiple() || c.App != "meet" && c.App != "teams" {
		return Tab{}, false
	}
	want := pagePath(c.URL)
	var found Tab
	for _, t := range st.Browser.Tabs {
		if c.Browser != "" && (c.Browser != t.App || t.URL != c.URL || !t.Active || !strings.HasSuffix(c.Target, ":"+t.Ref())) {
			continue
		}
		if want == "" || pagePath(t.URL) != want {
			continue
		}
		if found.App != "" {
			return Tab{}, false
		}
		found = t
	}
	return found, found.App != ""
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
		c.Joined = false
		c.Err = "NO MENU"
		return c
	}
	c.menu = strings.Split(strings.TrimSpace(string(out)), unitSep)
	// Read from the same whole menu item we can click. "Stop Share for All" does not
	// establish that this Mac is sharing, and "End Meeting for All" isn't a leave control.
	read := func(ctl Control, prefix, yes, no string) string {
		item := zoomItem(c.menu, ctl)
		if item == "" {
			return ""
		}
		if strings.HasPrefix(strings.ToLower(item), prefix) {
			return yes
		}
		return no
	}
	c.Mic = read(Mic, "mute", "on", "off")
	c.Cam = read(Cam, "stop", "on", "off")
	c.Hand = read(Hand, "lower", "up", "down")
	c.Share = read(Share, "stop", "on", "off")
	c.Leave = zoomItem(c.menu, Leave) != ""
	return c
}

// Control is a call control a key can press.
type Control string

const (
	Mic   Control = "mic"
	Cam   Control = "cam"
	Hand  Control = "hand"
	Share Control = "share" // starting opens a picker; the user chooses what to show
	Leave Control = "leave"
	Focus Control = "focus" // focus a paired browser's selected tab
)

// ID changes on a new call, including a different room on the same provider.
// The key guard and the action can use it without putting the link in a receipt.
func (c Call) ID() string {
	digest := sha256.Sum256([]byte(c.Browser + "\x00" + c.Target + "\x00" + c.URL))
	return fmt.Sprintf("%s:%s:%x", c.App, c.Since.UTC().Format(time.RFC3339Nano), digest[:8])
}

// StateOf is the last observed value of a reversible control. Empty means unread.
func (c Call) StateOf(ctl Control) string {
	switch ctl {
	case Mic:
		return c.Mic
	case Cam:
		return c.Cam
	case Hand:
		return c.Hand
	case Share:
		return c.Share
	}
	return ""
}

// Press works a call control in the call State last saw. It re-reads the call afterwards (Refresh) so the key
// shows the new state within a second.
func (p *Poller) Press(ctx context.Context, ctl Control) error {
	return p.PressFor(ctx, p.State().Call, ctl)
}

// VerifyNoCall protects a standalone action from an intervening call.
func (p *Poller) VerifyNoCall(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	st := p.State()
	for _, c := range []Call{st.Call, p.observeCall(ctx, st), p.State().Call} {
		if c.Multiple() {
			return ErrMultipleCalls
		}
		if c.NeedsReload() {
			return errors.New(c.Err)
		}
		if c.Joined {
			return errors.New("CALL CHANGED")
		}
	}
	return ctx.Err()
}

// VerifyCall rechecks a joined target across all providers at dispatch time.
func (p *Poller) VerifyCall(ctx context.Context, c Call) error {
	_, err := p.verifyTarget(ctx, c, false)
	return err
}

func (p *Poller) verifyTarget(ctx context.Context, c Call, allowLobby bool) (Call, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	st := p.State()
	if c.Multiple() || st.Call.Multiple() {
		return Call{}, ErrMultipleCalls
	}
	if st.Call.NeedsReload() {
		return Call{}, errors.New(st.Call.Err)
	}
	if c.NeedsReload() {
		return Call{}, errors.New(c.Err)
	}
	if c.ID() != st.Call.ID() || !c.sameTarget(st.Call) {
		return Call{}, errors.New("CALL CHANGED")
	}
	if c.Err == "ACCESSIBILITY" && !allowLobby {
		return Call{}, ErrAccessibility
	}
	if !c.Joined && !allowLobby {
		return Call{}, errors.New("NO CALL")
	}
	current := p.observeCall(ctx, st)
	if current.Multiple() {
		return Call{}, ErrMultipleCalls
	}
	if current.NeedsReload() {
		return Call{}, errors.New(current.Err)
	}
	if ctx.Err() != nil || !current.sameTarget(c) || p.State().Call.ID() != c.ID() {
		return Call{}, errors.New("CALL CHANGED")
	}
	return current, nil
}

// PressFor refuses to apply a press meant for an earlier call or control state.
func (p *Poller) PressFor(ctx context.Context, c Call, ctl Control) error {
	defer p.Refresh("call")
	now, err := p.verifyTarget(ctx, c, ctl == Focus)
	if err != nil {
		return err
	}
	if ctl != Focus && ctl != Leave && c.StateOf(ctl) == "" {
		return errors.New("NOT THERE")
	}
	if now.StateOf(ctl) != c.StateOf(ctl) || ctl == Leave && (!now.Leave || !c.Leave) || ctl == Focus && (!now.Focus || !c.Focus) {
		return errors.New("CALL CHANGED")
	}
	switch c.App {
	case "meet", "teams":
		if c.Browser == "Safari" {
			return p.pressSafari(ctx, c, ctl)
		}
		if p.calls == nil {
			return errors.New("NO EXTENSION")
		}
		if src, ok := p.calls.(interface{ PressFor(Call, Control) error }); ok {
			return src.PressFor(c, ctl)
		}
		if p.cfg != nil && p.cfg.Console {
			return errors.New("NO TARGET")
		}
		return p.calls.Press(ctl)
	case "zoom":
		item := zoomItem(now.menu, ctl)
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
	// Whole names, in order of preference: LEAVE accepts only "Leave meeting", never an item that
	// ends the meeting for everyone. It took the first item starting with "leave meeting" or "end meeting", so a
	// host's menu listing "End meeting for all" first would have ended the call for all (audit 2026-12-08).
	names := map[Control][]string{
		Mic:   {"mute audio", "unmute audio"},
		Cam:   {"start video", "stop video"},
		Hand:  {"raise hand", "lower hand"},
		Share: {"stop share", "start share", "share screen"},
		Leave: {"leave meeting"},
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
