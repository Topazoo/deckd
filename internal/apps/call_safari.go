package apps

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"unicode"
)

// Meet and Teams calls in Safari, read and pressed through macOS Accessibility: the permission the Stream Deck app
// already has to work Zoom's menus. Chrome, Dia and other Chromium browsers load the deckd calls extension from a
// folder; Safari runs extensions only from an app built with Xcode, which stays on only when signed through Apple's
// paid program, so deckd reads Safari's page itself (note 142). Safari shows Accessibility only the tab on show in each
// window: a call is read while its tab shows in its window; a call tab behind another tab is GO TO MEET, as for a
// browser the extension does not report.

// ErrAccessibility is deckd not allowed to use Accessibility: the Stream Deck app is not on in System Settings,
// Privacy & Security, Accessibility.
var ErrAccessibility = errors.New("ACCESSIBILITY")

// errNoAXWindow is no window with the title asked for: the tab is not the one on show, or the window closed.
var errNoAXWindow = errors.New("no such window")

// callPhrases are what a call page's buttons begin with: on is a label that offers to turn the control off (so it
// is on now), off one that offers to turn it on. Meet's mic, camera and leave labels are the ones Safari showed in a
// Meet call on 2026-12-11; the hand, and all of Teams's, are the calls extension's (calls.js), not seen in Safari yet.
type callPhrases struct {
	micOn, micOff, camOn, camOff, handUp, handDown string
	leave                                          []string
}

var callPages = map[string]callPhrases{
	"meet": {micOn: "Turn off microphone", micOff: "Turn on microphone", camOn: "Turn off camera", camOff: "Turn on camera",
		handUp: "Lower hand", handDown: "Raise hand", leave: []string{"Leave call"}},
	"teams": {micOn: "Mute", micOff: "Unmute", camOn: "Turn camera off", camOff: "Turn camera on",
		handUp: "Lower", handDown: "Raise", leave: []string{"Leave", "Hang up"}},
}

// begins says whether label begins with the words phrase, in any case: the next character, if any, is not a letter,
// so "Mute" is not "Muted" and "Raise" is not "Raised".
func begins(label, phrase string) bool {
	if phrase == "" || len(label) < len(phrase) || !strings.EqualFold(label[:len(phrase)], phrase) {
		return false
	}
	rest := label[len(phrase):]
	return rest == "" || !unicode.IsLetter([]rune(rest)[0])
}

// callFromLabels reads a call from its page's button labels: each control from the first label that names it, and
// joined while the page offers to leave (a waiting room does not).
func callFromLabels(app string, labels []string) Call {
	ph := callPages[app]
	c := Call{App: app}
	for _, l := range labels {
		switch {
		case c.Mic == "" && begins(l, ph.micOff):
			c.Mic = "off"
		case c.Mic == "" && begins(l, ph.micOn):
			c.Mic = "on"
		case c.Cam == "" && begins(l, ph.camOff):
			c.Cam = "off"
		case c.Cam == "" && begins(l, ph.camOn):
			c.Cam = "on"
		case c.Hand == "" && begins(l, ph.handUp):
			c.Hand = "up"
		case c.Hand == "" && begins(l, ph.handDown):
			c.Hand = "down"
		}
		for _, p := range ph.leave {
			if begins(l, p) {
				c.Leave = true
			}
		}
	}
	c.Joined = c.Leave
	return c
}

// labelFor is the label, as the page showed it, of the button that works ctl: the one that names it. "" when the
// page shows none, and always for share, which the deck works only in Zoom. Leaving takes only a label that begins
// with the page's own leave words, never one that ends the call for everyone.
func labelFor(app string, labels []string, ctl Control) string {
	ph := callPages[app]
	var phrases []string
	switch ctl {
	case Mic:
		phrases = []string{ph.micOff, ph.micOn}
	case Cam:
		phrases = []string{ph.camOff, ph.camOn}
	case Hand:
		phrases = []string{ph.handUp, ph.handDown}
	case Leave:
		phrases = ph.leave
	}
	for _, l := range labels {
		for _, p := range phrases {
			if begins(l, p) {
				return l
			}
		}
	}
	return ""
}

// safariCallTab is the Safari tab on show in its window at a Meet meeting or a Teams page, with its app: a tab in front
// first, then the one seen last.
func safariCallTab(tabs []Tab) (Tab, string, bool) {
	var best Tab
	app := ""
	for _, t := range tabs {
		if t.App != "Safari" || !t.Active {
			continue
		}
		a := callAppAt(t.URL)
		if a == "" {
			continue
		}
		if app == "" || (t.Front && !best.Front) || (t.Front == best.Front && t.Seen.After(best.Seen)) {
			best, app = t, a
		}
	}
	return best, app, app != ""
}

// callAppAt is the call app a page's address belongs to: meet for a Meet meeting (not Meet's landing page), teams
// for Teams on the web; "" for anything else.
func callAppAt(address string) string {
	if MeetLink.MatchString(address) {
		return "meet"
	}
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" {
		return ""
	}
	switch strings.ToLower(u.Hostname()) {
	case "teams.microsoft.com", "teams.live.com", "teams.cloud.microsoft":
		return "teams"
	}
	return ""
}

// safariPid is Safari's process id; ok is false when it is not running.
func (p *Poller) safariPid(ctx context.Context) (int, bool) {
	out, err := p.run(ctx, "/usr/bin/pgrep", "-x", "Safari")
	if err != nil {
		return 0, false
	}
	f := strings.Fields(string(out))
	if len(f) == 0 {
		return 0, false
	}
	pid, err := strconv.Atoi(f[0])
	return pid, err == nil && pid > 0
}

// readSafariCall reads a Meet or Teams call on show in Safari, through Accessibility. ok is false with no such call,
// or when this build cannot read Safari; a deckd Accessibility is not on for says so in Err, as Zoom's does.
func (p *Poller) readSafariCall(ctx context.Context, st State) (Call, bool) {
	t, app, ok := safariCallTab(st.Browser.Tabs)
	if !ok || p.ax == nil {
		return Call{}, false
	}
	pid, ok := p.safariPid(ctx)
	if !ok {
		return Call{}, false
	}
	labels, err := p.ax(pid, t.Title)
	switch {
	case errors.Is(err, ErrAccessibility):
		return Call{App: app, URL: t.URL, Browser: "Safari", Err: "ACCESSIBILITY"}, true
	case err != nil:
		return Call{}, false
	}
	c := callFromLabels(app, labels)
	c.URL, c.Browser = t.URL, "Safari"
	return c, true
}

// pressSafari works ctl in the Safari call: it reads the page again and presses the button that names ctl now, by the
// exact label the page shows, so it presses only what is there.
func (p *Poller) pressSafari(ctx context.Context, ctl Control) error {
	t, app, ok := safariCallTab(p.State().Browser.Tabs)
	if !ok || p.ax == nil || p.axPress == nil {
		return errors.New("NOT THERE")
	}
	pid, ok := p.safariPid(ctx)
	if !ok {
		return errors.New("NOT THERE")
	}
	labels, err := p.ax(pid, t.Title)
	if err == nil {
		label := labelFor(app, labels, ctl)
		if label == "" {
			return errors.New("NOT THERE")
		}
		err = p.axPress(pid, t.Title, label)
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrAccessibility):
		return ErrAccessibility
	}
	return errors.New("NOT THERE")
}

// SetAccessibility replaces how the poller reads and presses a browser page's buttons (axLabels, axPress): for tests.
func (p *Poller) SetAccessibility(read func(pid int, title string) ([]string, error), press func(pid int, title, label string) error) {
	p.ax, p.axPress = read, press
}
