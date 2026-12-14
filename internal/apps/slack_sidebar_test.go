package apps

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/topazoo/deckd/internal/config"
)

func TestSlackSidebarPrioritizesUnreadWithoutCountingDMs(t *testing.T) {
	cfg := config.Slack{Team: "T0123456", Channels: []config.SlackChannel{{ID: "C0123456", Name: "builds"}}}
	rows := []sidebarRow{
		{"D1111111", "Direct message with Ada, offline"},
		{"", "Channel: #builds, 2 mentions"},
		{"item:D2222222", "Kiran, active, 3 unread messages"},
		{"D2222222", "Kiran, unread"},
		{"C7777777", "another channel"},
		{"", "Direct messages, 8 unread"},
		{"G8888888", "Project group, 1 notification"},
		{"D3333333", "Robin, 0 unread messages"},
		{"D4444444", "Sam"},
	}
	got := slackItems(cfg, rows)
	want := [5]SlackItem{
		{ID: "D2222222", Name: "Kiran", Unread: true},
		{ID: "C0123456", Name: "builds", Unread: true},
		{ID: "G8888888", Name: "Project group", Unread: true},
		{ID: "D1111111", Name: "Ada"},
		{ID: "D3333333", Name: "Robin"},
	}
	if got != want {
		t.Fatalf("sidebar %#v, want %#v", got, want)
	}
	data, err := json.Marshal(Slack{Badge: "12", Running: true, Inbox: got})
	if err != nil || strings.Contains(string(data), "Kiran") || strings.Contains(string(data), "D2222222") {
		t.Fatalf("sidebar must not go to dumps %s, %v", data, err)
	}
}

func TestSlackSidebarRejectsUnusableRows(t *testing.T) {
	rows := []sidebarRow{
		{"", "not a configured channel, unread"},
		{"D1", "short id, unread"},
		{"D0123456", "Unread"},
		{"C7654321", "General, no unread messages"},
		{"U7654321", "not a conversation"},
	}
	if got := slackItems(config.Slack{Team: "T0123456"}, rows); got != [5]SlackItem{} {
		t.Fatalf("unexpected inbox %+v", got)
	}
	if got := slackItems(config.Slack{Team: "T0123456&x=other"}, []sidebarRow{{"D1234567", "Someone"}}); got != [5]SlackItem{} {
		t.Fatalf("bad team %+v", got)
	}
}

func TestSlackConsoleReadsOnlyWhenConfiguredAndVisible(t *testing.T) {
	f := &fake{rules: []rule{{match: "lsappinfo", out: "\"pid\"=0\n\"StatusLabel\"={ \"label\"=\"17\" }"}}}
	p := newPoller(f, "")
	p.cfg.Slack.Team = "T0123456"
	if p.wantsSlackSidebar() {
		t.Fatal("ordinary Slack key used Accessibility")
	}
	p.cfg.Grid = [][]string{{"consoleslack"}}
	if !p.wantsSlackSidebar() {
		t.Fatal("console did not request sidebar")
	}
	p.SetQuiet(func() bool { return true })
	if p.wantsSlackSidebar() {
		t.Fatal("quiet deck read sidebar")
	}
	p.st.Slack.Inbox[0] = SlackItem{ID: "D1234567", Name: "Ada"}
	if !p.readSlack(context.Background()) || p.State().Slack != (Slack{Running: true, Badge: "17"}) {
		t.Fatalf("lost badge or stale row %+v", p.State().Slack)
	}
}
