package apps

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestMultipleCallsAreNotAPriorityContest(t *testing.T) {
	ctx := context.Background()
	f := &fake{rules: []rule{{match: "pgrep -x CptHost", out: "4242"}, {match: "System Events", out: "Mute Audio" + unitSep + "Leave Meeting"}}}
	p := newPoller(f, "")
	src := &fakeCalls{c: Call{App: "meet", URL: "https://meet.google.com/abc-defg-hij"}}
	p.SetCalls(src)
	p.readCall(ctx, t0)
	first := p.State().Call
	if first.App != "zoom" || first.Multiple() {
		t.Fatal("lobby displaced a joined call")
	}
	src.c.Joined = true
	if err := p.PressFor(ctx, first, Mic); !errors.Is(err, ErrMultipleCalls) {
		t.Fatalf("second meeting arrived mid-press: %v", err)
	}
	p.readCall(ctx, t0.Add(time.Second))
	c := p.State().Call
	if !c.Ambiguous || c.App != "" || c.Mic != "" || c.Leave || c.Joined || c.Target != "" {
		t.Fatalf("target still actionable %+v", c)
	}
	for _, ctl := range []Control{Mic, Cam, Share, Hand, Focus, Leave} {
		if err := p.Press(ctx, ctl); !errors.Is(err, ErrMultipleCalls) {
			t.Errorf("pressed %s: %v", ctl, err)
		}
	}
	if err := p.VerifyNoCall(ctx); !errors.Is(err, ErrMultipleCalls) {
		t.Fatal(err)
	}
	if len(src.pressed) > 0 || strings.Contains(strings.Join(f.ran, " "), "click menu") {
		t.Fatal("pressed despite ambiguous calls")
	}
	src.c.Joined = false
	p.readCall(ctx, t0.Add(2*time.Second))
	if c := p.State().Call; c.ID() == first.ID() || c.App != "zoom" {
		t.Fatal("a pending press survived overlap")
	}
	first = p.State().Call
	f.rules[0].out = "5555"
	if err := p.PressFor(ctx, first, Leave); err == nil {
		t.Fatal("a new Zoom process inherited Leave")
	}
	f.rules[1].out = "NOMENU"
	src.c.Joined = true
	p.readCall(ctx, t0.Add(3*time.Second))
	if c := p.State().Call; c.App != "meet" || c.Multiple() {
		t.Fatal("Zoom without a meeting menu displaced the joined call")
	}
}

func TestSafariJoinedWindowBeatsLobbyAndDuplicateCallsBlock(t *testing.T) {
	p := newPoller(&fake{rules: []rule{{match: "pgrep -x Safari", out: "4242"}}}, "Safari")
	p.st.Browser.Tabs = []Tab{
		{App: "Safari", Window: "11", ID: "1", Active: true, Front: true, Title: "Lobby", URL: "https://meet.google.com/abc-defg-hij"},
		{App: "Safari", Window: "22", ID: "1", Active: true, Title: "Standup", URL: "https://teams.microsoft.com/v2/"},
	}
	joined := false
	p.SetAccessibility(func(_ int, title string) ([]string, error) {
		if title == "Lobby" {
			if joined {
				return []string{"Leave call"}, nil
			}
			return []string{"Turn on microphone"}, nil
		}
		return []string{"Leave", "Unmute"}, nil
	}, func(int, string, string) error { t.Fatal("ambiguous Safari press"); return nil })
	ctx := context.Background()
	p.readCall(ctx, t0)
	c := p.State().Call
	if c.App != "teams" || !c.Joined || c.Multiple() {
		t.Fatalf("%+v", c)
	}
	joined = true
	if err := p.PressFor(ctx, c, Leave); !errors.Is(err, ErrMultipleCalls) {
		t.Fatal(err)
	}
	p.readCall(ctx, t0.Add(time.Second))
	if !p.State().Call.Ambiguous {
		t.Fatal("missed two active windows")
	}
}
