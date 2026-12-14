package layout

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/render"
)

func slackTestInput(t *testing.T, n int) Input {
	t.Helper()
	in := inp(t, snapOf(), NewMemory())
	in.View.Name = "consoleslack"
	in.Cfg.Console = true
	in.Cfg.Slack.Team = "T0123456"
	for i := range n {
		in.Cfg.Slack.Channels = append(in.Cfg.Slack.Channels, config.SlackChannel{Name: fmt.Sprintf("project-and-support-escalations-%d", i), ID: fmt.Sprintf("C%07d", i)})
	}
	in.Apps.Slack = apps.Slack{Running: true, Badge: "15"}
	return in
}

func TestSlackConsoleBadgeAndPage(t *testing.T) {
	in := slackTestInput(t, 0)
	k := consoleSlack(in)
	if k.Face.Kind != face.Count || k.Face.Name != "15" || k.Face.State != "alerts" || k.Face.Lane != face.Turn || k.Tap.View != "consoleslack" {
		t.Fatalf("aggregate badge: %+v", k)
	}
	for s, want := range map[apps.Slack]string{{}: "Not open", {Running: true}: "No badge", {Running: true, Badge: "•"}: "New posts", {Running: true, Badge: "1"}: "1 alert"} {
		if got, _ := slackBadge(s); got != want {
			t.Errorf("%+v: got %q, want %q", s, got, want)
		}
	}
	keys := Layout(in)
	if keys[1].Face.State != "15 alerts" || keys[2].Tap.Text != "dms" || keys[3].Tap.Text != "threads" || keys[4].Tap.Text != "activity" || keys[10].Tap.Text != "unreads" {
		t.Fatalf("missing direct Slack routes %+v", keys)
	}
	if keys[2].Face.State != "Recent" || strings.Contains(keys[2].Face.State, "15") {
		t.Fatalf("DM route invented an unread count: %+v", keys[2].Face)
	}
	for i, filter := range []string{"is%3Asaved", "has%3Apin"} {
		a := keys[11+i].Tap
		payload, ok := strings.CutPrefix(a.URL, "https://app.slack.com/client/T0123456/search/search-")
		q, err := base64.StdEncoding.DecodeString(payload)
		if a.Kind != "url" || !ok || err != nil || !strings.Contains(string(q), filter) {
			t.Errorf("bad Slack search: %+v", a)
		}
	}
}

func TestSlackConsoleAlwaysFillsThePageAndKeepsViewsFixed(t *testing.T) {
	for _, n := range []int{-1, 0, 1, 5, 6, 13} {
		in := slackTestInput(t, n)
		if n < 0 {
			in.Cfg.Slack.Team = ""
		}
		covered := map[string]bool{}
		for page := range max(1, (n+4)/5) {
			in.View.Page = page
			keys := Layout(in)
			seen := map[string]bool{}
			for i, k := range keys {
				if k.Face.Kind == face.Blank || k.Ident == "" || seen[k.Ident] || i != 1 && k.Tap == nil {
					t.Fatalf("page %d of %d conversations, key %d unusable: %+v", page, n, i, k)
				}
				seen[k.Ident] = true
				if k.Tap != nil && k.Tap.Kind == "slack" && k.Tap.ID != "" {
					covered[k.Tap.ID] = true
				}
				if _, over := render.Draw(k.Face); len(over) > 0 {
					t.Fatalf("key %d, %q: %+v", i, k.Ident, over)
				}
			}
			if keys[2].Tap.Text != "dms" || keys[10].Tap.Text != "unreads" || keys[13].Tap.Text != "search" {
				t.Fatalf("views moved on page %d", page)
			}
			if n > 5 && (keys[14].Tap.Kind != "page" || keys[14].Tap.Page != (page+1)%((n+4)/5)) {
				t.Fatalf("paging: %+v", keys[14])
			}
		}
		if len(covered) != max(n, 0) {
			t.Fatalf("saw %d/%d channels", len(covered), n)
		}
	}
}

func TestSlackConsoleUnreadAndLinkedMessagesComeBeforePins(t *testing.T) {
	in := slackTestInput(t, 5)
	in.Apps.Slack.Inbox[0] = apps.SlackItem{ID: "D1111111", Name: "Sam", Unread: true}
	in.Apps.Slack.Inbox[1] = apps.SlackItem{ID: "C0000001", Name: "project", Unread: true}
	const url = "https://example.slack.com/archives/C0000004/p1234567890123456"
	in.Snap.Sessions = []live.SessionSnap{{Links: []live.LinkSnap{
		{Kind: "slack", URL: url, At: in.Now.Add(-time.Hour)},
		{Kind: "slack", URL: strings.Replace(url, "C0000004", "C0000003", 1), At: in.Now.Add(-48 * time.Hour)},
		{Kind: "slack", URL: strings.Replace(url, "C0000004", "C1234567", 1), At: in.Now},
		{Kind: "slack", URL: strings.Replace(url, "slack.com", "slack.com.invalid", 1), At: in.Now},
	}}}
	k := Layout(in)
	if k[5].Face.State != "Unread DM" || k[5].Tap.ID != "D1111111" || strings.Contains(k[5].Tap.Label, "Sam") || k[5].Face.Lane != face.Turn {
		t.Fatalf("read-only DM: %+v", k[5])
	}
	if k[6].Face.State != "Unread" || k[7].Tap.URL != url || k[7].Face.Lane != face.Quiet || !strings.HasPrefix(k[7].Face.State, "Linked") || k[8].Tap.ID != "C0000000" || k[9].Tap.ID != "C0000002" {
		t.Fatalf("sidebar, then recent links, then channels, once each: %+v", k[5:10])
	}
}

func TestSlackConsoleIgnoresStaleAndCrossWorkspaceData(t *testing.T) {
	in := slackTestInput(t, 1)
	in.Apps.Slack.Observed = in.Now.Add(-time.Minute)
	in.Apps.Slack.Inbox[0] = apps.SlackItem{ID: "D1111111", Name: "Sam", Unread: true}
	in.Apps.Browser = apps.Tabs{
		Browsers: []apps.BrowserRead{{App: "Dia", Running: true, At: in.Now}, {App: "Safari", Running: true, At: in.Now.Add(-time.Minute)}},
		Tabs: []apps.Tab{
			{App: "Dia", URL: "https://app.slack.com/client/T1234567/D1234567", Title: "Elsewhere (DM)", Seen: in.Now},
			{App: "Dia", URL: "https://app.slack.com/client/T0123456/D2222222", Title: "Stale (DM)", Seen: in.Now.Add(-25 * time.Hour)},
			{App: "Safari", URL: "https://app.slack.com/client/T0123456/D3333333", Title: "Old (DM)", Seen: in.Now},
			{App: "Dia", URL: "https://app.slack.com/client/T0123456/D4444444", Title: "(20) Lou (DM) - Example - Slack", Seen: in.Now.Add(-time.Hour)},
			{App: "Dia", URL: "https://app.slack.com/client/T0123456/D5555555", Title: "Other tab", Seen: in.Now.Add(-time.Minute)},
		},
	}
	k := Layout(in)
	if consoleSlack(in).Face.State != "Checking" || k[1].Face.State != "Checking" || k[5].Tap.ID != "D4444444" || k[5].Face.Name != "Lou" || k[5].Face.Lane != face.Quiet || k[6].Tap.ID != "C0000000" {
		t.Fatalf("mixed stale or foreign conversations: %+v %+v %+v", k[1], k[5], k[6])
	}
}
