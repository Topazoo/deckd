package apps

import (
	"context"
	"errors"
	"testing"
)

// A call page's buttons say its state: Meet's as Safari showed them in a call on 2026-12-11, the same with the mic
// and camera off and the hand offered, a waiting room (no way to leave: not joined), and Teams's.
func TestACallFromItsButtons(t *testing.T) {
	for _, c := range []struct {
		name, app string
		labels    []string
		want      Call
	}{
		{"meet as Safari showed it", "meet", []string{"Turn off camera", "Turn off microphone", "Leave call", "More options"},
			Call{App: "meet", Mic: "on", Cam: "on", Leave: true, Joined: true}},
		{"meet, mic and camera off", "meet", []string{"Turn on microphone (⌘ + d)", "Turn on camera (⌘ + e)", "Raise hand (ctrl + ⌘ + h)", "Leave call"},
			Call{App: "meet", Mic: "off", Cam: "off", Hand: "down", Leave: true, Joined: true}},
		{"meet's waiting room", "meet", []string{"Turn off microphone", "Turn off camera", "Join now"},
			Call{App: "meet", Mic: "on", Cam: "on"}},
		{"teams", "teams", []string{"Mute (Ctrl+Shift+M)", "Turn camera off", "Lower your hand", "Leave"},
			Call{App: "teams", Mic: "on", Cam: "on", Hand: "up", Leave: true, Joined: true}},
		{"teams muted: Muted is not Mute", "teams", []string{"Muted by the organizer", "Unmute", "Hang up"},
			Call{App: "teams", Mic: "off", Leave: true, Joined: true}},
		{"no call buttons", "meet", []string{"More options", "Chat with everyone"}, Call{App: "meet"}},
	} {
		got := callFromLabels(c.app, c.labels)
		if got.App != c.want.App || got.Mic != c.want.Mic || got.Cam != c.want.Cam || got.Hand != c.want.Hand ||
			got.Leave != c.want.Leave || got.Joined != c.want.Joined {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

// A press takes the button that names its control, by the label the page shows; leaving never takes the button that
// ends the call for everyone, and share is never pressed in a browser.
func TestTheButtonAPressTakes(t *testing.T) {
	labels := []string{"End call for everyone", "Turn off microphone", "Turn on camera", "Leave call"}
	for ctl, want := range map[Control]string{Mic: "Turn off microphone", Cam: "Turn on camera", Leave: "Leave call", Hand: "", Share: ""} {
		if got := labelFor("meet", labels, ctl); got != want {
			t.Errorf("%s: %q, want %q", ctl, got, want)
		}
	}
}

// On a Teams page, Safari's Accessibility shows every button's label, and the organizer's and the participants' buttons
// begin with the same words as yours. The deck reads and presses only whole labels there (a shortcut in brackets
// may follow), never a button for everyone, and presses nothing when two different labels name the same control.
func TestTeamsInSafariTakesOnlyYourOwnButtons(t *testing.T) {
	for _, c := range []struct {
		name   string
		labels []string
		ctl    Control
		want   string
	}{
		{"mute all comes first", []string{"Mute all", "Unmute"}, Mic, "Unmute"},
		{"a person's mute comes first", []string{"Mute Jordan Avery", "Mute (Ctrl+Shift+M)"}, Mic, "Mute (Ctrl+Shift+M)"},
		{"only the organizer's", []string{"Mute all", "Mute Jordan Avery"}, Mic, ""},
		{"lower all hands comes first", []string{"Lower all hands", "Raise your hand"}, Hand, "Raise your hand"},
		{"two of yours, differently worded", []string{"Mute", "Unmute mic"}, Mic, ""},
		{"the same label twice", []string{"Mute", "Mute"}, Mic, "Mute"},
		{"leave, not end for everyone", []string{"End meeting for everyone", "Leave (Ctrl+Shift+H)"}, Leave, "Leave (Ctrl+Shift+H)"},
		{"leave and end", []string{"Leave and end meeting"}, Leave, ""},
		{"camera", []string{"Turn camera on (Ctrl+Shift+O)"}, Cam, "Turn camera on (Ctrl+Shift+O)"},
	} {
		if got := labelFor("teams", c.labels, c.ctl); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	// Reading: the first whole label of yours, skipping the others'.
	got := callFromLabels("teams", []string{"Mute all", "Lower all hands", "Mute Jordan Avery", "Unmute", "Raise hand", "Leave"})
	if got.Mic != "off" || got.Hand != "down" || !got.Joined {
		t.Errorf("read past the organizer's buttons: %+v", got)
	}
	if got := callFromLabels("teams", []string{"Mute all", "Leave and end meeting"}); got.Mic != "" || got.Leave {
		t.Errorf("only buttons for everyone: %+v", got)
	}
	// Meet's labels, seen in Safari, go on after their words (a shortcut) and keep doing so; a button for everyone is
	// skipped there too.
	if got := labelFor("meet", []string{"Mute everyone", "Turn on microphone (⌘ + d)"}, Mic); got != "Turn on microphone (⌘ + d)" {
		t.Errorf("meet: %q", got)
	}
	// Meet's labels go by their first words, so a host's control that begins with yours is skipped by what it names.
	host := []string{"Turn off microphone for everyone", "Lower hand for all", "Turn on microphone", "Raise hand", "Leave call"}
	if got := labelFor("meet", host, Mic); got != "Turn on microphone" {
		t.Errorf("meet host controls, mic: %q", got)
	}
	if got := labelFor("meet", host, Hand); got != "Raise hand" {
		t.Errorf("meet host controls, hand: %q", got)
	}
	if got := callFromLabels("meet", host); got.Mic != "off" || got.Hand != "down" {
		t.Errorf("meet host controls read: %+v", got)
	}
}

// The call tab is a Safari tab on show in its window at a Meet meeting or on Teams: not another browser's, not one
// behind another tab (Safari does not show those to Accessibility), not Meet's landing page.
func TestTheSafariCallTab(t *testing.T) {
	meet := "https://meet.google.com/abc-defg-hij"
	tabs := []Tab{
		{App: "Google Chrome", Active: true, URL: meet, Title: "Meet - abc-defg-hij"},
		{App: "Safari", Active: false, URL: meet, Title: "Meet - abc-defg-hij"},
		{App: "Safari", Active: true, URL: "https://meet.google.com/", Title: "Google Meet"},
	}
	if _, _, ok := safariCallTab(tabs); ok {
		t.Fatal("found a call tab among none on show in Safari")
	}
	tabs = append(tabs, Tab{App: "Safari", Active: true, URL: meet + "?authuser=0", Title: "Meet - abc-defg-hij"})
	if tab, app, ok := safariCallTab(tabs); !ok || app != "meet" || tab.URL != meet+"?authuser=0" {
		t.Fatalf("meet: %+v %q %v", tab, app, ok)
	}
	if _, app, ok := safariCallTab([]Tab{{App: "Safari", Active: true, URL: "https://teams.microsoft.com/v2/", Title: "Call | Microsoft Teams"}}); !ok || app != "teams" {
		t.Fatalf("teams: %q %v", app, ok)
	}
}

// fakeSafari is Safari's page as Accessibility would give it: its labels for the window titled title, and the
// labels pressed.
type fakeSafari struct {
	title   string
	labels  []string
	err     error
	pressed []string
}

func (f *fakeSafari) read(pid int, title string) ([]string, error) {
	switch {
	case f.err != nil:
		return nil, f.err
	case pid != 4242 || title != f.title:
		return nil, errNoAXWindow
	}
	return f.labels, nil
}

func (f *fakeSafari) press(pid int, title, label string) error {
	f.pressed = append(f.pressed, label)
	return nil
}

// A Meet call on show in Safari is the deck's call: read from its page, its mic and camera pressed by their buttons.
// The extension's call, or Zoom's, comes first; deckd not allowed Accessibility says so as for Zoom.
func TestACallInSafari(t *testing.T) {
	meet := "https://meet.google.com/abc-defg-hij"
	f := &fake{rules: []rule{{match: "pgrep -x Safari", out: "4242\n"}}}
	p := newPoller(f, "Safari")
	s := &fakeSafari{title: "Meet - abc-defg-hij", labels: []string{"Turn off camera", "Turn off microphone", "Leave call"}}
	p.SetAccessibility(s.read, s.press)
	p.mu.Lock()
	p.st.Browser = Tabs{Tabs: []Tab{{App: "Safari", Window: "w1", ID: "1", Active: true, URL: meet, Title: "Meet - abc-defg-hij"}}}
	p.mu.Unlock()
	ctx := context.Background()

	p.readCall(ctx, t0)
	c := p.State().Call
	if c.App != "meet" || c.Browser != "Safari" || !c.Joined || c.Mic != "on" || c.Cam != "on" || !c.Leave || c.URL != meet {
		t.Fatalf("the call: %+v", c)
	}
	if err := p.Press(ctx, Mic); err != nil || len(s.pressed) != 1 || s.pressed[0] != "Turn off microphone" {
		t.Fatalf("mic: %v, pressed %q", err, s.pressed)
	}
	if err := p.Press(ctx, Share); err == nil || err.Error() != "NOT THERE" {
		t.Fatalf("share in Safari: %v", err)
	}

	s.err = ErrAccessibility
	p.readCall(ctx, t0)
	if c := p.State().Call; c.App != "meet" || c.Err != "ACCESSIBILITY" || c.Browser != "Safari" {
		t.Fatalf("Accessibility off: %+v", c)
	}
	if err := p.Press(ctx, Mic); !errors.Is(err, ErrAccessibility) {
		t.Fatalf("a press with Accessibility off: %v", err)
	}

	s.err = nil
	p.SetCalls(&fakeCalls{c: Call{App: "meet", URL: "https://meet.google.com/xyz-wxyz-xyz", Joined: true, Mic: "off"}})
	p.readCall(ctx, t0)
	if c := p.State().Call; c.Browser != "" || c.Mic != "off" {
		t.Fatalf("the extension's call comes first: %+v", c)
	}

	p.SetCalls(nil)
	p.mu.Lock()
	p.st.Browser.Tabs[0].Active = false // another tab on show in that window
	p.mu.Unlock()
	p.readCall(ctx, t0)
	if c := p.State().Call; c.App != "" {
		t.Fatalf("a call tab behind another: %+v", c)
	}
}
