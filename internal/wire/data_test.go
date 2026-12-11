package wire

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/calendar"
	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/layout"
)

// What an extension reads says what the deck's own keys say: a usage limit whose reset time has passed is left out, AWS
// is signed in until its sign-in ends, a call counts once past its waiting room, a tab goes by the id the deck's tab
// action takes, declined and all-day meetings are left out, and the Mac's mic is muted only when its level was read.
func TestStateHasWhatEachKeyReads(t *testing.T) {
	now := time.Date(2026, 3, 4, 10, 30, 0, 0, time.UTC)
	five, week := 31, 97
	in := layout.Input{Now: now, AwakeUntil: now.Add(2 * time.Hour),
		Snap: live.Snapshot{SSO: now.Add(3 * time.Hour),
			Usage: &live.Usage{Five: &five, FiveResetsAt: now.Add(time.Hour), Pct: week, ResetsAt: now.Add(-time.Minute)}},
		Apps: apps.State{
			Call:    apps.Call{App: "meet", URL: "https://meet.google.com/abc-defg-hij", Joined: true, Mic: "off", Cam: "on", Hand: "down", Leave: true, Since: now.Add(-12 * time.Minute)},
			Granola: apps.Granola{Installed: true, Known: true, Recording: true, Since: now.Add(-11 * time.Minute)},
			Slack:   apps.Slack{Running: true, Badge: "3"},
			Browser: apps.Tabs{Tabs: []apps.Tab{{App: "Dia", Window: "w1", ID: "t9", Title: "Meet", URL: "https://meet.google.com/abc-defg-hij", Front: true}}},
			MacMic:  apps.MacMic{Known: true, Volume: 0},
		},
		Calendar: calendar.State{Enabled: true, Events: []calendar.Event{
			{Title: "Standup", Start: now.Add(time.Hour), End: now.Add(75 * time.Minute), Link: "https://meet.google.com/x"},
			{Title: "Holiday", Start: now, End: now.Add(24 * time.Hour), AllDay: true},
			{Title: "Declined", Start: now, End: now.Add(time.Hour), Declined: true},
		}},
	}
	s := stateOf(in)
	if u := s.Usage; u == nil || u.FiveHour == nil || *u.FiveHour != 31 || u.Week != nil || !u.WeekResets.Equal(now.Add(-time.Minute)) {
		t.Errorf("usage %+v: the weekly limit reset a minute ago, so it is left out", u)
	}
	if a := s.AWS; a == nil || !a.SignedIn || !a.Until.Equal(now.Add(3*time.Hour)) || a.Unsure {
		t.Errorf("aws %+v", a)
	}
	if c := s.Call; c == nil || c.App != "meet" || !c.InCall || c.Mic != "off" || c.Camera != "on" || c.Hand != "down" ||
		!c.CanLeave || c.Link != "https://meet.google.com/abc-defg-hij" || !c.Since.Equal(now.Add(-12*time.Minute)) {
		t.Errorf("call %+v", c)
	}
	if g := s.Granola; g == nil || !g.Installed || !g.CanTell || !g.Recording {
		t.Errorf("granola %+v", g)
	}
	if sl := s.Slack; sl == nil || !sl.Running || sl.Badge != "3" {
		t.Errorf("slack %+v", sl)
	}
	if len(s.Tabs) != 1 || s.Tabs[0].ID != "Dia/w1/t9" || s.Tabs[0].Browser != "Dia" || !s.Tabs[0].Front {
		t.Errorf("tabs %+v: a tab goes by the id the deck's tab action takes", s.Tabs)
	}
	if len(s.Meetings) != 1 || s.Meetings[0].Title != "Standup" || s.Meetings[0].Link != "https://meet.google.com/x" {
		t.Errorf("meetings %+v: declined and all-day meetings left out", s.Meetings)
	}
	if m := s.Mac; m == nil || !m.MicKnown || !m.MicMuted || !m.AwakeUntil.Equal(now.Add(2*time.Hour)) {
		t.Errorf("mac %+v", m)
	}

	// Nothing read yet: no figures, signed out, no call, a mic level not read is not muted, not kept awake.
	s = stateOf(layout.Input{Now: now})
	if s.Usage == nil || s.Usage.FiveHour != nil || s.Usage.Week != nil || s.AWS.SignedIn || s.Call.InCall || s.Mac.MicMuted ||
		!s.Mac.AwakeUntil.IsZero() || len(s.Commands) != 0 || len(s.Tabs) != 0 {
		t.Errorf("nothing read: %+v %+v %+v %+v", s.Usage, s.AWS, s.Call, s.Mac)
	}
	in.Snap.SSO, in.Snap.SSOUnsure = now.Add(-time.Minute), true
	if a := stateOf(in).AWS; a.SignedIn || !a.Unsure {
		t.Errorf("aws ended and unsure: %+v", a)
	}

	// In JSON: times as RFC 3339, and a time never set left out rather than written as year one.
	b, err := json.Marshal(stateOf(layout.Input{Now: now}))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "0001-01-01") {
		t.Errorf("a zero time in JSON: %s", b)
	}
}

// A command goes by the same id while its chat offers it, and another command, or the same one from another chat, by
// another.
func TestCommandIDs(t *testing.T) {
	a, b, c := CommandID("aa01", "ls"), CommandID("aa01", "ls -la"), CommandID("bb02", "ls")
	if a != CommandID("aa01", "ls") || a == b || a == c || len(a) != 16 {
		t.Fatalf("%s %s %s", a, b, c)
	}
	if CommandID("aa0", "1ls") == a { // the chat's id and the command do not run together
		t.Fatal("aa0 + 1ls is aa01 + ls")
	}
}
