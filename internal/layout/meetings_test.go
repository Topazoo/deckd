package layout

import (
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/calendar"
	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/face"
)

// Meetings: MORE's MEETINGS key and page, and the JOIN key in the call's place on the call row around a meeting's
// start, with MORE in its corner throughout.
func TestMeetings(t *testing.T) {
	x := inp(t, snapOf(), NewMemory())
	start := time.Date(2026, 12, 8, 10, 0, 0, 0, time.Local)
	x.Calendar = calendar.State{Enabled: true, At: start.Add(-time.Hour), Events: []calendar.Event{
		{UID: "s", Title: "Standup", Start: start, End: start.Add(15 * time.Minute), Link: "https://meet.google.com/abc-defg-hij"},
		{UID: "r", Title: "Review", Start: start.Add(2 * time.Hour), End: start.Add(3 * time.Hour)},
	}}
	at := func(d time.Duration) [N]Key {
		x.Now = start.Add(d)
		return Layout(x)
	}
	if k := at(-10 * time.Minute); k[11].Ident != "browser" || k[14].Ident != "more" {
		t.Fatalf("ten minutes before: the browsers and MORE stay: %s %s", k[11].Ident, k[14].Ident)
	}
	keys := at(-3 * time.Minute)
	k := keys[11]
	if k.Face.Name != "JOIN STANDUP" || k.Face.State != "STARTS IN 3M" || k.Face.Lane != face.Turn || k.Tap == nil || k.Tap.URL != "https://meet.google.com/abc-defg-hij" {
		t.Fatalf("three minutes before: JOIN in the call's place, beside MIC and CAMERA: %+v %+v", k.Face, k.Tap)
	}
	if keys[14].Ident != "more" {
		t.Fatalf("three minutes before: MORE keeps its corner: %+v", keys[14].Face)
	}
	if k := at(5 * time.Minute)[11]; k.Face.State != "STARTED 5M AGO" {
		t.Fatalf("five minutes in: %+v", k.Face)
	}
	x.Apps.MacMic = apps.MacMic{Known: true, Volume: 0}
	if k := at(-2 * time.Minute); k[11].Face.State != "STARTS IN 2M" || k[12].Face.Name != "MAC MIC MUTED" {
		t.Fatalf("with MIC on home, MIC says the Mac is muted and JOIN keeps its time: %+v / %+v", k[12].Face, k[11].Face)
	}
	cfg := x.Cfg
	x.Cfg = testCfg(t, config.Config{Grid: gridWithoutMic})
	if k := at(-2 * time.Minute); k[13].Face.Name != "JOIN STANDUP" || k[13].Face.State != "MAC MIC MUTED" || k[14].Ident != "more" {
		t.Fatalf("without MIC on home, JOIN says the Mac mic is muted, which only MORE shows: %+v / %s", k[13].Face, k[14].Ident)
	}
	x.Cfg = cfg
	x.Apps.MacMic = apps.MacMic{}
	if k := at(11 * time.Minute)[11]; k.Ident != "browser" {
		t.Fatalf("eleven minutes in, not joined: the browsers come back: %+v", k.Face)
	}
	x.Apps.Call = apps.Call{App: "meet", Joined: true, Mic: "on", Cam: "on"}
	if k := at(time.Minute)[11]; k.Ident != "call:page" || k.Face.Name != "MEET CALL" {
		t.Fatalf("in the call: the call's key in the same place: %+v", k.Face)
	}
	x.Apps.Call = apps.Call{}

	x.View = View{Name: "more"}
	var mk Key
	for _, k := range at(-time.Hour) {
		if k.Ident == "more:meetings" {
			mk = k
		}
	}
	if mk.Face.State != "NEXT 10AM" || mk.Tap == nil || mk.Tap.View != "meetings" {
		t.Fatalf("MORE's MEETINGS key: %+v %+v", mk.Face, mk.Tap)
	}
	x.View = View{Name: "meetings"}
	p := at(-30 * time.Minute)
	if p[2].Face.Name != "STANDUP" || p[2].Face.State != "IN 30M" || p[2].Tap == nil || p[2].Tap.Kind != "url" {
		t.Fatalf("the page: the next meeting, its link a press away: %+v %+v", p[2].Face, p[2].Tap)
	}
	if p[3].Face.Name != "REVIEW" || p[3].Face.State != "12PM" || p[3].Tap != nil {
		t.Fatalf("a meeting with no link: its time, nothing to press: %+v %+v", p[3].Face, p[3].Tap)
	}
}

// The JOIN key says when the meeting starts in words that read once: in the last minute before the start it said
// "STARTS STARTS NOW", because the start words already began with STARTS.
func TestJoinKeyWordsAroundTheStart(t *testing.T) {
	x := inp(t, snapOf(), NewMemory())
	start := time.Date(2026, 12, 8, 10, 0, 0, 0, time.Local)
	x.Calendar = calendar.State{Enabled: true, At: start.Add(-time.Hour), Events: []calendar.Event{
		{UID: "s", Title: "Standup", Start: start, End: start.Add(15 * time.Minute), Link: "https://meet.google.com/abc-defg-hij"},
	}}
	for _, c := range []struct {
		at   time.Duration
		want string
	}{
		{-3 * time.Minute, "STARTS IN 3M"},
		{-30 * time.Second, "STARTS NOW"},
		{30 * time.Second, "STARTS NOW"},
		{2 * time.Minute, "STARTED 2M AGO"},
	} {
		x.Now = start.Add(c.at)
		if k := Layout(x)[11]; k.Face.Name != "JOIN STANDUP" || k.Face.State != c.want {
			t.Errorf("%v from the start: %q %q, want JOIN STANDUP %q", c.at, k.Face.Name, k.Face.State, c.want)
		}
	}
}
