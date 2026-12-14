package apps

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestMeetingShareUsesOnlyOneRecognizedControl(t *testing.T) {
	for _, tc := range []struct{ app, start, stop string }{
		{"meet", "Present now", "Stop presenting"},
		{"teams", "Share content (Ctrl+Shift+E)", "Stop sharing"},
	} {
		leave := map[string]string{"meet": "Leave call", "teams": "Leave"}[tc.app]
		for _, s := range []struct {
			labels []string
			want   string
		}{
			{[]string{tc.start}, ""},
			{[]string{leave, tc.start}, "off"},
			{[]string{leave, tc.stop}, "on"},
			{[]string{leave, tc.start, tc.stop}, ""},
			{[]string{leave, tc.stop, tc.stop}, ""},
			{[]string{leave, "Share", "Stop presenting for everyone", "Share content with others"}, ""},
		} {
			if got := callFromLabels(tc.app, s.labels); got.Share != s.want {
				t.Errorf("%s %v: share %q, want %q", tc.app, s.labels, got.Share, s.want)
			}
		}
	}

	// Ignore administrative Zoom menu entries, even when the beginning
	// of the label matches a personal action.
	f := &fake{rules: []rule{{match: "pgrep", out: "4242\n"}, {match: "System Events", out: strings.Join([]string{
		"Mute Audio for Everyone", "Stop Video for All", "Lower Hand for All", "Stop Share for All", "End Meeting for All",
	}, unitSep)}}}
	p := newPoller(f, "")
	p.readCall(context.Background(), t0)
	if c := p.State().Call; c.Share != "" || c.Leave || c.Mic != "" || c.Cam != "" || c.Hand != "" {
		t.Fatalf("host-only controls reported: %+v", c)
	}
}

func TestMeetingLobbyCannotDisplaceSafariOrReverseASharePress(t *testing.T) {
	ctx := context.Background()
	f := &fake{rules: []rule{{match: "pgrep -x Safari", out: "4242\n"}}}
	p := newPoller(f, "Safari")
	s := &fakeSafari{title: "Meet", labels: []string{"Leave call", "Present now"}}
	p.SetAccessibility(s.read, s.press)
	p.st.Browser = Tabs{Tabs: []Tab{{App: "Safari", Window: "1", ID: "1", Active: true, URL: "https://meet.google.com/abc-defg-hij", Title: "Meet"}}}
	src := &fakeCalls{c: Call{App: "teams", URL: "https://teams.microsoft.com/v2/"}}
	p.SetCalls(src)
	p.readCall(ctx, t0)
	c := p.State().Call
	if c.App != "meet" || c.Browser != "Safari" || !c.Joined || c.Share != "off" {
		t.Fatalf("lobby won: %+v", c)
	}
	if err := p.PressFor(ctx, c, Share); err != nil || len(s.pressed) != 1 || s.pressed[0] != "Present now" {
		t.Fatalf("share %v, %v", s.pressed, err)
	}
	s.labels[1] = "Stop presenting"
	if err := p.PressFor(ctx, c, Share); err == nil || len(s.pressed) != 1 {
		t.Fatal("press intended to present could stop sharing")
	}
	p.readCall(ctx, t0.Add(time.Minute))
	if got := p.State().Call; got.ID() != c.ID() || got.Share != "on" {
		t.Fatalf("wrong identity after sharing %+v", got)
	}
	p.st.Browser.Tabs[0].URL = "https://meet.google.com/xyz-defg-hij"
	p.readCall(ctx, t0.Add(2*time.Minute))
	if got := p.State().Call; got.ID() == c.ID() {
		t.Fatal("call ID survived a room change")
	}
	if err := p.PressFor(ctx, c, Leave); err == nil || len(s.pressed) != 1 {
		t.Fatal("leave reached the other meeting")
	}
}
