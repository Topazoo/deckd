package apps

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/config"
)

// fake answers commands by their first matching rule and records every script it was given.
type fake struct {
	mu    sync.Mutex // reads run on their own goroutines
	rules []rule
	ran   []string
}

type rule struct {
	match string // a substring of the joined command
	out   string
	err   error
}

func (f *fake) run(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := name + " " + strings.Join(args, " ")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ran = append(f.ran, cmd)
	for _, r := range f.rules {
		if strings.Contains(cmd, r.match) {
			return []byte(r.out), r.err
		}
	}
	return nil, errors.New("exit status 1")
}

var t0 = time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)

func tabs(recs ...string) string { return strings.Join(recs, recordSep) + recordSep }
func tabRec(window, id, active, pinned, url, title string) string {
	return strings.Join([]string{window, id, active, pinned, url, title}, unitSep)
}

func newPoller(f *fake, front string) *Poller {
	p := New(&config.Config{Browser: "Dia", Tools: config.KnownTools}, f.run, func() string { return front }, nil)
	p.now = func() time.Time { return t0 }
	return p
}

func TestTabsAndTheOneInFront(t *testing.T) {
	f := &fake{rules: []rule{{match: "osascript", out: tabs(
		tabRec("w1", "t1", "false", "true", "https://mail.google.com/mail/u/0/", "Inbox"),
		tabRec("w1", "t2", "true", "false", "https://github.com/ledgerly/api/pull/42", "feat: thing by someone · Pull Request #42"),
		tabRec("w2", "t3", "true", "false", "missing value", "New Tab"),
	)}}}
	p := newPoller(f, "Dia")
	changed, refused := p.readTabs(context.Background(), "Dia", true, t0)
	if !changed || refused {
		t.Fatalf("changed %v refused %v", changed, refused)
	}
	d := p.State().Browser
	if !d.Running() || len(d.Tabs) != 3 || d.Tabs[0].App != "Dia" || d.Tabs[0].Ref() != "Dia/w1/t1" {
		t.Fatalf("dia %+v", d)
	}
	if !d.Tabs[1].Front || d.Tabs[2].Front || !d.Tabs[1].Seen.Equal(t0) || !d.Tabs[0].Pinned || d.Tabs[2].URL != "" {
		t.Fatalf("tabs %+v", d.Tabs)
	}
	if tab, ok := TabFor(d, "https://github.com/ledgerly/api/pull/42/"); !ok || tab.ID != "t2" {
		t.Fatalf("TabFor: %+v %v", tab, ok)
	}
	if _, ok := TabFor(d, "https://github.com/ledgerly/api/pull/43"); ok {
		t.Fatal("TabFor found another PR")
	}
	// The browser behind another app: no tab is in front, and the one seen keeps when it was seen.
	p.now = func() time.Time { return t0.Add(time.Minute) }
	p.readTabs(context.Background(), "Dia", false, t0.Add(time.Minute))
	d = p.State().Browser
	if d.Tabs[1].Front || !d.Tabs[1].Seen.Equal(t0) {
		t.Fatalf("behind: %+v", d.Tabs[1])
	}
}

func TestRefusedKeepsTheLastTabs(t *testing.T) {
	f := &fake{rules: []rule{{match: "osascript", out: tabs(tabRec("w1", "t1", "true", "false", "https://a.example/", "A"))}}}
	p := newPoller(f, "")
	p.readTabs(context.Background(), "Dia", false, t0)
	f.rules = []rule{{match: "osascript", out: "execution error: Not authorized to send Apple events to Dia. (-1743)", err: errors.New("exit status 1")}}
	_, refused := p.readTabs(context.Background(), "Dia", false, t0)
	d := p.State().Browser
	if !refused || d.Browsers[0].Err != "ALLOW" || len(d.Tabs) != 1 || len(d.Refused()) != 1 {
		t.Fatalf("refused %v dia %+v", refused, d)
	}
}

func TestBadTabIDsAreDropped(t *testing.T) {
	got := parseTabs(tabs(tabRec("w1", `t1" & do shell script "x`, "true", "false", "https://a.example/", "A"), tabRec("w1", "t2", "false", "false", "https://b.example/", "B")))
	if len(got) != 1 || got[0].ID != "t2" {
		t.Fatalf("parsed %+v", got)
	}
	if err := FocusTab(context.Background(), (&fake{}).run, "Dia", "w1", `x" & quit`); err == nil {
		t.Fatal("FocusTab took an id with a quote")
	}
	// Ids reach the script as arguments, never as script text.
	f := &fake{rules: []rule{{match: "osascript", out: "ok"}}}
	if err := FocusTab(context.Background(), f.run, "Google Chrome", "7", "1234"); err != nil {
		t.Fatal(err)
	}
	if last := f.ran[0]; !strings.HasSuffix(last, " 7 1234") || !strings.Contains(last, "set active tab index of w to i") {
		t.Fatalf("chrome focus ran %q", last)
	}
	if err := FocusTab(context.Background(), f.run, "Netscape", "7", "1234"); err == nil {
		t.Fatal("focused a tab in a browser the deck does not know")
	}
}

func TestZoomCallReadFromItsMenu(t *testing.T) {
	f := &fake{rules: []rule{
		{match: "pgrep", out: "4242\n"},
		{match: "System Events", out: strings.Join([]string{"Mute audio", "Start video", "missing value", "Raise Hand", "Leave Meeting"}, unitSep)},
	}}
	p := newPoller(f, "")
	p.readCall(context.Background(), t0)
	c := p.State().Call
	if c.App != "zoom" || c.Mic != "on" || c.Cam != "off" || c.Hand != "down" || !c.Leave || !c.Since.Equal(t0) {
		t.Fatalf("zoom %+v", c)
	}
	if err := p.Press(context.Background(), Mic); err != nil {
		t.Fatal(err)
	}
	last := f.ran[len(f.ran)-1]
	if !strings.Contains(last, `click menu item "Mute audio" of menu 1 of menu bar item "Meeting"`) {
		t.Fatalf("pressed with %q", last)
	}
}

func TestZoomWithoutAccessibilitySaysSo(t *testing.T) {
	f := &fake{rules: []rule{
		{match: "pgrep", out: "4242\n"},
		{match: "System Events", out: "osascript is not allowed assistive access. (-25211)", err: errors.New("exit status 1")},
	}}
	p := newPoller(f, "")
	_, refused := p.readCall(context.Background(), t0)
	if c := p.State().Call; c.App != "zoom" || c.Err != "ACCESSIBILITY" || c.Mic != "" || !refused {
		t.Fatalf("zoom %+v refused %v", c, refused)
	}
}

// A call in a browser tab comes from a call source (the browser extension, package bridge); a press goes back to it,
// and the call's tab is found by the meeting's address.
type fakeCalls struct {
	c       Call
	pressed []Control
}

func (f *fakeCalls) Call() (Call, bool)      { return f.c, f.c.App != "" }
func (f *fakeCalls) Press(ctl Control) error { f.pressed = append(f.pressed, ctl); return nil }
func (f *fakeCalls) Connected() bool         { return true }

func TestACallFromTheBrowserExtension(t *testing.T) {
	f := &fake{rules: []rule{
		{match: "pgrep", err: errors.New("exit status 1")},
		{match: "osascript", out: tabs(tabRec("w1", "t9", "true", "false", "https://meet.google.com/abc-defg-hij?authuser=0", "Meet: standup"))},
	}}
	p := newPoller(f, "Dia")
	src := &fakeCalls{c: Call{App: "meet", URL: "https://meet.google.com/abc-defg-hij", Joined: true, Mic: "off", Cam: "on", Hand: "down", Leave: true}}
	p.SetCalls(src)
	p.readTabs(context.Background(), "Dia", true, t0)
	p.readCall(context.Background(), t0)
	if c := p.State().Call; c.App != "meet" || !c.Joined || c.Mic != "off" || !c.Since.Equal(t0) {
		t.Fatalf("meet %+v", c)
	}
	if tab, ok := p.CallTab(); !ok || tab.ID != "t9" {
		t.Fatalf("the call's tab: %+v %v", tab, ok)
	}
	if err := p.Press(context.Background(), Cam); err != nil || len(src.pressed) != 1 || src.pressed[0] != Cam {
		t.Fatalf("press: %v %v", err, src.pressed)
	}
}

func TestNoCallWithoutZoomOrAMeetingTab(t *testing.T) {
	f := &fake{rules: []rule{
		{match: "pgrep", err: errors.New("exit status 1")},
		{match: "osascript", out: tabs(tabRec("w1", "t1", "true", "false", "https://meet.google.com/landing", "Meet"))},
	}}
	p := newPoller(f, "Dia")
	p.readTabs(context.Background(), "Dia", true, t0)
	p.readCall(context.Background(), t0)
	if c := p.State().Call; c.App != "" {
		t.Fatalf("call %+v", c)
	}
}

func TestSlackBadge(t *testing.T) {
	for out, want := range map[string]Slack{
		`"StatusLabel"={ "label"="3" }`: {Running: true, Badge: "3"},
		`"StatusLabel"={ "label"="•" }`: {Running: true, Badge: "•"},
		`"StatusLabel"=[ NULL ]`:        {Running: true},
		``:                              {},
	} {
		p := newPoller(&fake{rules: []rule{{match: "lsappinfo", out: out}}}, "")
		p.readSlack(context.Background())
		if got := p.State().Slack; got != want {
			t.Errorf("%q: %+v, want %+v", out, got, want)
		}
	}
	if (Slack{Badge: "12"}).Mentions() != 12 || (Slack{Badge: "•"}).Mentions() != 0 {
		t.Fatal("Mentions")
	}
}

func TestRoleRefusalWords(t *testing.T) {
	for out, want := range map[string]string{
		"An error occurred (ForbiddenException) when calling the GetRoleCredentials operation: No access": "NO ACCESS",
		"Error when retrieving token from sso: Token has expired and refresh failed":                      "SIGNED OUT",
		"Could not connect to the endpoint URL":                                                           "CAN'T CHECK",
	} {
		if got := roleRefusal(out); got != want {
			t.Errorf("%q: %q, want %q", out, got, want)
		}
	}
}

func TestAppleScriptQuoting(t *testing.T) {
	if got := asString(`a "b" \c`); got != `"a \"b\" \\c"` {
		t.Fatalf("asString: %s", got)
	}
	if zoomItem([]string{`Mute audio" & quit`}, Mic) != "" {
		t.Fatal("zoomItem took a name with a quote")
	}
}

func TestMacMicReads(t *testing.T) {
	for out, want := range map[string]MacMic{"27\n": {Volume: 27, Known: true}, "0\n": {Volume: 0, Known: true}, "missing value\n": {}, "140\n": {}} {
		got, _ := ReadMic(context.Background(), func(ctx context.Context, name string, args ...string) ([]byte, error) { return []byte(out), nil })
		if got != want {
			t.Errorf("%q: %+v, want %+v", out, got, want)
		}
	}
	if _, err := SetMic(context.Background(), func(ctx context.Context, name string, args ...string) ([]byte, error) { return []byte("27\n"), nil }, 0); err == nil {
		t.Error("a level that did not change read as set")
	}
}

// refusingCalls is a call source whose extension tried to connect without the pairing key.
type refusingCalls struct{ fakeCalls }

func (refusingCalls) Connected() bool { return false }
func (refusingCalls) Refused() bool   { return true }

// A call source that can say an extension failed to pair (package bridge) sets ExtensionRefused, so a Meet tab's key
// can say to update the extension rather than that there is none.
func TestAnExtensionThatDidNotPairIsShown(t *testing.T) {
	f := &fake{rules: []rule{
		{match: "pgrep", err: errors.New("exit status 1")},
		{match: "osascript", out: tabs(tabRec("w1", "t9", "true", "false", "https://meet.google.com/abc-defg-hij", "Meet: standup"))},
	}}
	p := newPoller(f, "Dia")
	p.SetCalls(&refusingCalls{})
	p.readTabs(context.Background(), "Dia", true, t0)
	p.readCall(context.Background(), t0)
	if st := p.State(); !st.ExtensionRefused || st.Extension {
		t.Fatalf("extension %v, refused %v", st.Extension, st.ExtensionRefused)
	}
}
