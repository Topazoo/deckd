package apps

import (
	"context"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/config"
)

// The Dock badge of each app the deck has a key for, read as Slack's is; 1Password, whose key is a chat's signing
// prompt, is not read (customization review, S8).
func TestBadgesOfTheAppsWithKeys(t *testing.T) {
	f := &fake{rules: []rule{
		{match: "StatusLabel Mail", out: `"StatusLabel"={ "label"="4" }`},
		{match: "StatusLabel Messages", out: `"StatusLabel"={ "label"="•" }`},
		{match: "StatusLabel Calendar", out: `"StatusLabel"=[ NULL ]`},
		{match: "lsappinfo", out: ``},
	}}
	p := New(&config.Config{Apps: []string{"1Password", "Mail", "Messages", "Calendar", "Notes"}, Tools: config.KnownTools}, f.run,
		func() string { return "" }, nil)
	p.now = func() time.Time { return t0 }
	if !p.readBadges(context.Background()) {
		t.Fatal("the first read changed nothing")
	}
	want := map[string]Badge{"Mail": {Running: true, Label: "4"}, "Messages": {Running: true, Label: "•"},
		"Calendar": {Running: true}, "Notes": {}}
	got := p.State().Badges
	if len(got) != len(want) {
		t.Fatalf("badges %+v, want %+v", got, want)
	}
	for app, b := range want {
		if got[app] != b {
			t.Errorf("%s: %+v, want %+v", app, got[app], b)
		}
	}
	for _, c := range f.ran {
		if c == "/usr/bin/lsappinfo info -only StatusLabel 1Password" {
			t.Fatal("1Password's badge was read")
		}
	}
	if p.readBadges(context.Background()) {
		t.Fatal("the same badges again read as a change")
	}
	if got["Mail"].Count() != 4 || got["Messages"].Count() != 0 {
		t.Fatal("Count")
	}
}
