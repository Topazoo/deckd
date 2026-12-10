package apps

import (
	"context"
	"testing"
	"time"
)

// Each tab carries when the deck first saw it at its address (the query left out): the Meet tab key shows for a while
// after a tab came to a meeting's address, whenever the tab itself was opened.
func TestATabKeepsWhenItCameToItsAddress(t *testing.T) {
	f := &fake{rules: []rule{{match: "osascript", out: tabs(
		tabRec("w1", "t9", "true", "false", "https://meet.google.com/landing", "Meet"),
	)}}}
	p := newPoller(f, "Dia")
	p.readTabs(context.Background(), "Dia", true, t0)
	f.rules[0].out = tabs(tabRec("w1", "t9", "true", "false", "https://meet.google.com/abc-defg-hij?authuser=0", "Meet - abc-defg-hij"))
	p.readTabs(context.Background(), "Dia", true, t0.Add(time.Minute))
	f.rules[0].out = tabs(tabRec("w1", "t9", "true", "false", "https://meet.google.com/abc-defg-hij?authuser=1", "Meet - abc-defg-hij"))
	p.readTabs(context.Background(), "Dia", true, t0.Add(5*time.Minute))
	if got := p.State().Browser.Tabs[0].Opened; !got.Equal(t0.Add(time.Minute)) {
		t.Fatalf("opened %v, want when it came to the meeting's address", got)
	}
}
