package apps

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
)

// Call is a video call in progress: Zoom (its meeting helper is running) or Google Meet (a meeting tab is open in
// Dia). Mic, Cam and Hand are "" when the deck cannot read them; Err then says why.
type Call struct {
	App    string    `json:"app"` // "zoom", "meet", or "" for no call
	Window string    `json:"window,omitempty"`
	Tab    string    `json:"tab,omitempty"` // meet: the meeting's tab
	URL    string    `json:"url,omitempty"` // meet: the meeting's link
	Joined bool      `json:"joined"`        // meet: in the call, not the waiting room
	Mic    string    `json:"mic"`           // "on", "off" or ""
	Cam    string    `json:"cam"`
	Hand   string    `json:"hand"`  // "up", "down" or "" (the app shows no such control)
	Leave  bool      `json:"leave"` // the deck can leave this call
	Err    string    `json:"err,omitempty"`
	Since  time.Time `json:"since"`
	menu   []string  // zoom: the Meeting menu's items as last read
}

// meetLink is a Google Meet meeting: three letters, four, three.
var meetLink = regexp.MustCompile(`^https://meet\.google\.com/[a-z]{3}-[a-z]{4}-[a-z]{3}(?:[/?#].*)?$`)

// readCall finds a call and reads its controls. A Zoom meeting wins over a Meet tab: a Meet tab may be left open
// after its call.
func (p *Poller) readCall(ctx context.Context, now time.Time) (changed, refused bool) {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	prev := p.State().Call
	var c Call
	if out, err := p.run(ctx, "/usr/bin/pgrep", "-x", "CptHost"); err == nil && strings.TrimSpace(string(out)) != "" {
		c = p.readZoom(ctx)
	} else if t, ok := p.meetTab(); ok {
		c = p.readMeet(ctx, t)
	}
	if c.App != "" {
		c.Since = now
		if prev.App == c.App && !prev.Since.IsZero() {
			c.Since = prev.Since
		}
	}
	refused = c.Err == "ALLOW" || c.Err == "ACCESSIBILITY" || c.Err == "JAVASCRIPT"
	p.mu.Lock()
	changed = prev.App != c.App || prev.Mic != c.Mic || prev.Cam != c.Cam || prev.Hand != c.Hand || prev.Err != c.Err || prev.Joined != c.Joined
	p.st.Call = c
	p.mu.Unlock()
	return changed, refused
}

func (p *Poller) meetTab() (Tab, bool) {
	d := p.State().Dia
	var best Tab
	found := false
	for _, t := range d.Tabs {
		if meetLink.MatchString(t.URL) && (!found || t.Seen.After(best.Seen)) {
			best, found = t, true
		}
	}
	return best, found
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
	if err != nil {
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

// meetRead reads Meet's own buttons. Their labels are English and carry the state ("Turn off microphone" while it
// is on). They are not a published interface: when Google renames them the read comes back empty, and the keys say
// they cannot tell instead of guessing.
const meetRead = `(function(){var b=function(p){return document.querySelector('button[aria-label^="'+p+'"]')};` +
	`var mic=b("Turn off microphone")?"on":(b("Turn on microphone")?"off":"");` +
	`var cam=b("Turn off camera")?"on":(b("Turn on camera")?"off":"");` +
	`var hand=b("Lower hand")?"up":(b("Raise hand")?"down":"");` +
	`return [b("Leave call")?"call":"lobby",mic,cam,hand].join(",");})()`

func (p *Poller) readMeet(ctx context.Context, t Tab) Call {
	c := Call{App: "meet", Window: t.Window, Tab: t.ID, URL: t.URL}
	out, err := p.run(ctx, osascript, "-e", meetScript(t.Window, t.ID, meetRead))
	if err != nil {
		c.Err = refusal(out, err)
		return c
	}
	f := strings.Split(strings.TrimSpace(string(out)), ",")
	if len(f) != 4 {
		c.Err = "FAILED"
		return c
	}
	c.Joined, c.Mic, c.Cam, c.Hand = f[0] == "call", f[1], f[2], f[3]
	c.Leave = c.Joined
	return c
}

func meetScript(window, tab, js string) string {
	return `tell application "Dia" to execute (first tab of (first window whose id is ` + asString(window) +
		`) whose id is ` + asString(tab) + `) javascript ` + asString(js)
}

// Control is a call control a key can press: mic, cam, hand or leave.
type Control string

const (
	Mic   Control = "mic"
	Cam   Control = "cam"
	Hand  Control = "hand"
	Leave Control = "leave"
)

// meetPress clicks one of Meet's buttons; "missing" when the button is not there.
var meetPress = map[Control]string{
	Mic:   `["Turn off microphone","Turn on microphone"]`,
	Cam:   `["Turn off camera","Turn on camera"]`,
	Hand:  `["Raise hand","Lower hand"]`,
	Leave: `["Leave call"]`,
}

// Press works a call control in the call State last saw. It re-reads the call afterwards (Refresh) so the key
// shows the new state within a second.
func (p *Poller) Press(ctx context.Context, ctl Control) error {
	c := p.State().Call
	defer p.Refresh("call")
	switch c.App {
	case "meet":
		labels, ok := meetPress[ctl]
		if !ok || !ValidTabID(c.Window) || !ValidTabID(c.Tab) {
			return errors.New("NO CONTROL")
		}
		js := `(function(){var l=` + labels + `;for(var i=0;i<l.length;i++){var e=document.querySelector('button[aria-label^="'+l[i]+'"]');if(e){e.click();return "ok"}}return "missing"})()`
		out, err := p.run(ctx, osascript, "-e", meetScript(c.Window, c.Tab, js))
		if err != nil {
			return errors.New(refusal(out, err))
		}
		if strings.TrimSpace(string(out)) != "ok" {
			return errors.New("NOT THERE")
		}
		return nil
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
	prefixes := map[Control][]string{
		Mic:   {"mute audio", "unmute audio"},
		Cam:   {"start video", "stop video"},
		Hand:  {"raise hand", "lower hand"},
		Leave: {"leave meeting", "end meeting"},
	}[ctl]
	for _, n := range menu {
		l := strings.ToLower(n)
		for _, pre := range prefixes {
			if strings.HasPrefix(l, pre) && plainName.MatchString(n) {
				return n
			}
		}
	}
	return ""
}

var plainName = regexp.MustCompile(`^[A-Za-z][A-Za-z ./'-]{0,60}$`)
