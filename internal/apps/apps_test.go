package apps

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/config"
)

// fake answers commands by their first matching rule and records every script it was given.
type fake struct {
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
	p := New(&config.Config{}, f.run, func() string { return front }, nil)
	p.now = func() time.Time { return t0 }
	return p
}

func TestDiaTabsAndTheOneInFront(t *testing.T) {
	f := &fake{rules: []rule{{match: "osascript", out: tabs(
		tabRec("w1", "t1", "false", "true", "https://mail.google.com/mail/u/0/", "Inbox"),
		tabRec("w1", "t2", "true", "false", "https://github.com/ledgerly/api/pull/42", "feat: thing by someone · Pull Request #42"),
		tabRec("w2", "t3", "true", "false", "missing value", "New Tab"),
	)}}}
	p := newPoller(f, "Dia")
	changed, refused := p.readDia(context.Background(), true, t0)
	if !changed || refused {
		t.Fatalf("changed %v refused %v", changed, refused)
	}
	d := p.State().Dia
	if !d.Running || len(d.Tabs) != 3 {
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
	// Dia behind another app: no tab is in front, and the one seen keeps when it was seen.
	p.now = func() time.Time { return t0.Add(time.Minute) }
	p.readDia(context.Background(), false, t0.Add(time.Minute))
	d = p.State().Dia
	if d.Tabs[1].Front || !d.Tabs[1].Seen.Equal(t0) {
		t.Fatalf("behind: %+v", d.Tabs[1])
	}
}

func TestDiaRefusedKeepsTheLastTabs(t *testing.T) {
	f := &fake{rules: []rule{{match: "osascript", out: tabs(tabRec("w1", "t1", "true", "false", "https://a.example/", "A"))}}}
	p := newPoller(f, "")
	p.readDia(context.Background(), false, t0)
	f.rules = []rule{{match: "osascript", out: "execution error: Not authorized to send Apple events to Dia. (-1743)", err: errors.New("exit status 1")}}
	_, refused := p.readDia(context.Background(), false, t0)
	d := p.State().Dia
	if !refused || d.Err != "ALLOW" || len(d.Tabs) != 1 {
		t.Fatalf("refused %v dia %+v", refused, d)
	}
}

func TestBadTabIDsAreDropped(t *testing.T) {
	got := parseTabs(tabs(tabRec("w1", `t1" & do shell script "x`, "true", "false", "https://a.example/", "A"), tabRec("w1", "t2", "false", "false", "https://b.example/", "B")))
	if len(got) != 1 || got[0].ID != "t2" {
		t.Fatalf("parsed %+v", got)
	}
	if err := FocusTab(context.Background(), (&fake{}).run, "w1", `x" & quit`); err == nil {
		t.Fatal("FocusTab took an id with a quote")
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

func TestMeetCallReadAndPressedInItsTab(t *testing.T) {
	f := &fake{rules: []rule{
		{match: "pgrep", err: errors.New("exit status 1")},
		{match: "javascript", out: "call,off,on,down\n"},
		{match: "osascript", out: tabs(tabRec("w1", "t9", "true", "false", "https://meet.google.com/abc-defg-hij?authuser=0", "Meet: standup"))},
	}}
	p := newPoller(f, "Dia")
	p.readDia(context.Background(), true, t0)
	p.readCall(context.Background(), t0)
	c := p.State().Call
	if c.App != "meet" || !c.Joined || c.Mic != "off" || c.Cam != "on" || c.Hand != "down" || c.Tab != "t9" || !c.Leave {
		t.Fatalf("meet %+v", c)
	}
	f.rules = append([]rule{{match: "javascript", out: "ok"}}, f.rules...)
	if err := p.Press(context.Background(), Cam); err != nil {
		t.Fatal(err)
	}
	last := f.ran[len(f.ran)-1]
	if !strings.Contains(last, `whose id is "t9"`) || !strings.Contains(last, `Turn off camera`) {
		t.Fatalf("pressed with %q", last)
	}
}

func TestMeetWithJavaScriptOffSaysSo(t *testing.T) {
	f := &fake{rules: []rule{
		{match: "pgrep", err: errors.New("exit status 1")},
		{match: "javascript", out: "execution error: Executing JavaScript through AppleScript is turned off. To turn it on, from the menu bar, go to View > Developer > Allow JavaScript from Apple Events.", err: errors.New("exit status 1")},
		{match: "osascript", out: tabs(tabRec("w1", "t9", "true", "false", "https://meet.google.com/abc-defg-hij", "Meet"))},
	}}
	p := newPoller(f, "Dia")
	p.readDia(context.Background(), true, t0)
	p.readCall(context.Background(), t0)
	if c := p.State().Call; c.App != "meet" || c.Err != "JAVASCRIPT" {
		t.Fatalf("meet %+v", c)
	}
}

func TestNoCallWithoutZoomOrAMeetingTab(t *testing.T) {
	f := &fake{rules: []rule{
		{match: "pgrep", err: errors.New("exit status 1")},
		{match: "osascript", out: tabs(tabRec("w1", "t1", "true", "false", "https://meet.google.com/landing", "Meet"))},
	}}
	p := newPoller(f, "Dia")
	p.readDia(context.Background(), true, t0)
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
