package layout

import (
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/calendar"
)

// A Meet meeting open in the browser that the deckd calls extension does not report gets one key, in the call's place
// on the call row: GO TO MEET, saying why the deck shows no mute, whose tap brings the tab forward to mute there.
// Without the extension the deck can neither read nor work Meet's controls, and 3 of 4 calls in a week showed nothing
// at all (audit 2026-12-08). It shows for an hour after the tab came to the meeting's address, so a tab left open after
// its call gives the row back, and not at all once the extension reports the tab.
func TestAMeetTabWithoutTheExtensionShowsGoToMeet(t *testing.T) {
	x := inp(t, snapOf(), NewMemory())
	x.Now = time.Date(2026, 12, 8, 10, 0, 0, 0, time.Local)
	tab := apps.Tab{App: "Dia", Window: "w1", ID: "t9", Title: "Meet - abc-defg-hij", URL: "https://meet.google.com/abc-defg-hij?authuser=0", Opened: x.Now.Add(-2 * time.Minute)}
	x.Apps.Browser.Tabs = []apps.Tab{{App: "Dia", Window: "w1", ID: "t1", URL: "https://example.com/", Opened: x.Now}, tab}
	keys := Layout(x)
	k := keys[11]
	if keys[14].Ident != "more" {
		t.Fatalf("MORE keeps its corner: %+v", keys[14].Face)
	}
	if k.Ident != "call:meettab" || k.Face.Name != "GO TO MEET" || k.Face.State != "NO DECK EXTENSION" || k.Tap == nil || k.Tap.Kind != "tab" || k.Tap.ID != "Dia/w1/t9" {
		t.Fatalf("two minutes in: %s %+v %+v", k.Ident, k.Face, k.Tap)
	}
	x.Apps.Extension = true // connected, and not reporting this tab
	if k := Layout(x)[11]; k.Ident != "call:meettab" || k.Face.State != "DECK CAN'T READ IT" {
		t.Fatalf("with the extension connected: %s %+v", k.Ident, k.Face)
	}
	x.Apps.Extension, x.Apps.ExtensionRefused = false, true // a copy without the pairing key keeps trying
	if k := Layout(x)[11]; k.Ident != "call:meettab" || k.Face.State != "OLD DECK EXTENSION" {
		t.Fatalf("with an extension that did not pair: %s %+v", k.Ident, k.Face)
	}
	x.Apps.ExtensionRefused = false
	x.Calendar = calendar.State{Enabled: true, At: x.Now.Add(-time.Hour), Events: []calendar.Event{
		{UID: "s", Title: "Standup", Start: x.Now, End: x.Now.Add(15 * time.Minute), Link: "https://meet.google.com/abc-defg-hij"},
	}}
	if k := Layout(x)[11]; k.Ident != "call:meettab" {
		t.Fatalf("at a meeting's start with its tab open, JOIN would open it twice: %s %+v", k.Ident, k.Face)
	}
	x.Calendar = calendar.State{}
	x.Apps.Browser.Tabs[1].Opened = x.Now.Add(-50 * time.Minute)
	if k := Layout(x)[11]; k.Ident != "call:meettab" {
		t.Fatalf("fifty minutes in: %s %+v", k.Ident, k.Face)
	}
	x.Apps.Browser.Tabs[1].Opened = x.Now.Add(-70 * time.Minute)
	if k := Layout(x)[11]; k.Ident != "browser" {
		t.Fatalf("seventy minutes in: %s %+v, want the browsers back", k.Ident, k.Face)
	}
	x.Apps.Browser.Tabs[1].Opened = x.Now.Add(-2 * time.Minute)
	x.Apps.Call = apps.Call{App: "meet", URL: "https://meet.google.com/abc-defg-hij"} // the extension reports it, in the waiting room
	if k := Layout(x)[11]; k.Ident == "call:meettab" {
		t.Fatalf("with the extension reporting: %+v", k.Face)
	}
}
