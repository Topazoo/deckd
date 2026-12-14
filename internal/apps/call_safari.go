package apps

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"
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

// callPhrases are the labels of a call page's buttons: on is a label that offers to turn the control off (so it is
// on now), off one that offers to turn it on. Meet's mic, camera and leave labels are the ones Safari showed in a Meet
// call on 2026-12-11, and a Meet label may go on after them (a shortcut). Teams's have not been seen in Safari: they
// are the calls extension's (calls.js), which finds each button by its id first. Safari's Accessibility shows only
// labels, of every button on the page, and other Teams buttons begin with the same words (Mute all, Mute and a
// person's name, Lower all hands), so a Teams label must be whole: one of these, with at most a shortcut in brackets
// after it.
type callPhrases struct {
	micOn, micOff, camOn, camOff, handUp, handDown []string
	leave                                          []string
	whole                                          bool
}

var callPages = map[string]callPhrases{
	"meet": {micOn: []string{"Turn off microphone"}, micOff: []string{"Turn on microphone"},
		camOn: []string{"Turn off camera"}, camOff: []string{"Turn on camera"},
		handUp: []string{"Lower hand"}, handDown: []string{"Raise hand"}, leave: []string{"Leave call"}},
	"teams": {micOn: []string{"Mute", "Mute mic", "Mute microphone"}, micOff: []string{"Unmute", "Unmute mic", "Unmute microphone"},
		camOn: []string{"Turn camera off"}, camOff: []string{"Turn camera on"},
		handUp: []string{"Lower", "Lower hand", "Lower your hand"}, handDown: []string{"Raise", "Raise hand", "Raise your hand"},
		leave: []string{"Leave", "Hang up"}, whole: true},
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

// wholeLabel says whether label is phrase, in any case, with at most a shortcut in brackets after it:
// "Mute (Ctrl+Shift+M)" is Mute; "Mute all" and "Mute" with a person's name are not.
func wholeLabel(label, phrase string) bool {
	if !begins(label, phrase) {
		return false
	}
	rest := strings.TrimSpace(label[len(phrase):])
	return rest == "" || strings.HasPrefix(rest, "(") && strings.HasSuffix(rest, ")")
}

// forEveryone says whether a button acts on the whole call rather than on you: its words name all of it
// (Mute all, Lower all hands, End call for everyone). The deck never reads or presses those.
func forEveryone(label string) bool {
	for _, w := range strings.FieldsFunc(strings.ToLower(label), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if w == "all" || w == "everyone" || w == "everybody" {
			return true
		}
	}
	return false
}

// names says whether label is one of phrases on the page ph: whole on a page that needs it, else by its first words.
func (ph callPhrases) names(label string, phrases []string) bool {
	if forEveryone(label) {
		return false
	}
	for _, p := range phrases {
		if ph.whole && wholeLabel(label, p) || !ph.whole && begins(label, p) {
			return true
		}
	}
	return false
}

// callFromLabels reads a call from its page's button labels: each control from the first label that names it, and
// joined while the page offers to leave (a waiting room does not).
func callFromLabels(app string, labels []string) Call {
	ph := callPages[app]
	c := Call{App: app}
	for _, l := range labels {
		switch {
		case c.Mic == "" && ph.names(l, ph.micOff):
			c.Mic = "off"
		case c.Mic == "" && ph.names(l, ph.micOn):
			c.Mic = "on"
		case c.Cam == "" && ph.names(l, ph.camOff):
			c.Cam = "off"
		case c.Cam == "" && ph.names(l, ph.camOn):
			c.Cam = "on"
		case c.Hand == "" && ph.names(l, ph.handUp):
			c.Hand = "up"
		case c.Hand == "" && ph.names(l, ph.handDown):
			c.Hand = "down"
		}
		if ph.names(l, ph.leave) {
			c.Leave = true
		}
	}
	c.Joined = c.Leave
	if c.Joined {
		_, c.Share = shareButton(app, labels)
	}
	return c
}

// shareButton requires one unambiguous whole label. A generic Share action
// could belong to a chat attachment, and a participant's controls are off limits.
func shareButton(app string, labels []string) (label, state string) {
	var start, stop string
	switch app {
	case "meet":
		start, stop = "Present now", "Stop presenting"
	case "teams":
		start, stop = "Share content", "Stop sharing"
	default:
		return "", ""
	}
	for _, l := range labels {
		if forEveryone(l) {
			continue
		}
		switch {
		case wholeLabel(l, start):
			state = "off"
		case wholeLabel(l, stop):
			state = "on"
		default:
			continue
		}
		if label != "" {
			return "", ""
		}
		label = l
	}
	return label, state
}

// labelFor is the label, as the page showed it, of the button that works ctl: the one that names it. "" when the
// page shows none. Leaving takes only a label that is the
// page's own leave words, never one that ends the call for everyone. On a page whose labels must be whole (Teams), two
// different labels that both name ctl press nothing: the deck cannot tell which is yours.
func labelFor(app string, labels []string, ctl Control) string {
	ph := callPages[app]
	var phrases []string
	switch ctl {
	case Mic:
		phrases = append(append(phrases, ph.micOff...), ph.micOn...)
	case Cam:
		phrases = append(append(phrases, ph.camOff...), ph.camOn...)
	case Hand:
		phrases = append(append(phrases, ph.handUp...), ph.handDown...)
	case Share:
		label, _ := shareButton(app, labels)
		return label
	case Leave:
		phrases = ph.leave
	}
	found := ""
	for _, l := range labels {
		if !ph.names(l, phrases) {
			continue
		}
		switch {
		case found == "":
			found = l
			if !ph.whole {
				return found
			}
		case l != found:
			return ""
		}
	}
	return found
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

// Read every active Safari window before choosing a call. A duplicate
// window title cannot safely address a single Accessibility element.
func (p *Poller) readSafariCall(ctx context.Context, st State) (Call, bool) {
	if p.ax == nil {
		return Call{}, false
	}
	// Browser errors keep the last tab list. Never use a stale title to
	// address a different Accessibility window after a browser failure.
	for _, r := range st.Browser.Browsers {
		if r.App == "Safari" {
			age := p.now().Sub(r.At)
			if r.Err != "" || !r.Running || age < 0 || age > 35*time.Second {
				return Call{}, false
			}
		}
	}
	if _, _, ok := safariCallTab(st.Browser.Tabs); !ok {
		return Call{}, false
	}
	pid, ok := p.safariPid(ctx)
	if !ok {
		return Call{}, false
	}
	titles := map[string]int{}
	for _, t := range st.Browser.Tabs {
		if t.App == "Safari" && t.Active {
			titles[t.Title]++
		}
	}
	var selected Call
	for _, t := range st.Browser.Tabs {
		if t.App != "Safari" || !t.Active || t.Title == "" {
			continue
		}
		app := callAppAt(t.URL)
		if app == "" {
			continue
		}
		labels, err := p.ax(pid, t.Title)
		if err != nil && !errors.Is(err, ErrAccessibility) {
			continue
		}
		c := callFromLabels(app, labels)
		if errors.Is(err, ErrAccessibility) {
			c = Call{App: app, Err: "ACCESSIBILITY"}
		}
		if c.Joined && titles[t.Title] != 1 {
			return MultipleCalls(), true
		}
		c.URL, c.Browser, c.Target = t.URL, "Safari", strconv.Itoa(pid)+":"+t.Ref()
		selected = combineCalls(selected, c)
		if selected.Ambiguous {
			return selected, true
		}
	}
	return selected, selected.App != ""
}

// Resolve exactly the previously observed window and tab before each press.
func (p *Poller) pressSafari(ctx context.Context, c Call, ctl Control) error {
	pid, ok := p.safariPid(ctx)
	if !ok || p.ax == nil || p.axPress == nil {
		return errors.New("NOT THERE")
	}
	var t Tab
	tabs := p.State().Browser.Tabs
	for _, row := range tabs {
		if row.App == "Safari" && row.Active && row.URL == c.URL && strconv.Itoa(pid)+":"+row.Ref() == c.Target {
			t = row
			break
		}
	}
	if t.Title == "" {
		return errors.New("CALL CHANGED")
	}
	for _, row := range tabs {
		if row.App == "Safari" && row.Active && row.Title == t.Title && row.Ref() != t.Ref() {
			return errors.New("CALL CHANGED")
		}
	}
	app := c.App
	labels, err := p.ax(pid, t.Title)
	if err == nil {
		label := labelFor(app, labels, ctl)
		if label == "" {
			return errors.New("NOT THERE")
		}
		if now := callFromLabels(app, labels); !now.Joined || now.StateOf(ctl) != c.StateOf(ctl) {
			return errors.New("CALL CHANGED")
		}
		count := 0
		for _, l := range labels {
			if l == label {
				count++
			}
		}
		if count != 1 {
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
