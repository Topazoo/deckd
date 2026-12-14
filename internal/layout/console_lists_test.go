package layout

import (
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/prinbox"
	"github.com/topazoo/deckd/internal/render"
)

func checkListCard(t *testing.T, k Key) {
	t.Helper()
	if k.Face.Name == "" || render.Advance(k.Face.Head, 22, 700) > 124 || render.Advance(k.Face.State, 22, 700) > 126 {
		t.Errorf("header/status doesn't fit: %q, %q, %q", k.Face.Head, k.Face.Name, k.Face.State)
	}
	ws := strings.Fields(k.Face.Name)
	if _, _, used, ok := render.Pack(ws, []float64{24}, 700, 124); !ok || used < len(ws) {
		t.Errorf("caption clipped: %q", k.Face.Name)
	}
	k.Face.Console = true
	if _, of := render.DrawAt(k.Face, render.DevicePixels); len(of) > 0 {
		t.Fatal(of)
	}
}

func TestConsoleListPRCards(t *testing.T) {
	for _, p := range []prinbox.PR{
		{Repo: "org/synthetic-image-processing-service", Number: 12345, Title: "feat: fix failed tile exports from panoramic scenes", Checks: "fail", Draft: true},
		{Repo: "org/api", Number: 78, Title: "chore(deps): bump checkout from 4.0 to 5.0", Checks: "pending"},
		{Repo: "org/ledger", Number: 1, Title: "fix: correct the report by date", Checks: "pass", Draft: true},
		{Repo: "org/service-emea", Number: 4, Title: "fix: orders for", Checks: "none", Draft: true},
		{Repo: "org/service-a", Number: 44, Title: "test: Keep order", Checks: "pending", Draft: true},
		{Repo: "org/a-very-long-repository-name", Number: 365, Title: "fix: add a new feature for reporting exports", Draft: true},
	} {
		k := inboxPRKey(p, true)
		checkListCard(t, k)
		if hold := inboxPRRefWidth(p, 102); render.Advance(hold, 22, 700) > 102 || !strings.HasSuffix(hold, "#"+itoa(p.Number)) {
			t.Errorf("number clipped beside hold hint: %q", hold)
		}
		if !strings.HasSuffix(k.Face.Head, "#"+itoa(p.Number)) || k.Face.Subject != p.Title || k.Tap.URL != p.URL() || k.Hold != nil {
			t.Fatalf("changed target: %+v", k)
		}
		if p.Number == 78 && k.Face.Name != "checkout 5.0" {
			t.Errorf("dependency caption %q", k.Face.Name)
		}
		if strings.HasSuffix(k.Face.Name, " for") || strings.Contains(k.Face.Name, "…") {
			t.Errorf("incomplete caption %q", k.Face.Name)
		}
	}
}

func TestConsoleListGitHubFirstPage(t *testing.T) {
	in := inboxInput(t, 5)
	s := in.Ext[prinbox.Key].(prinbox.Snapshot)
	s.Reviews.Rows = append(s.Reviews.Rows, s.Authored.Rows[0])
	title, freshness, keys := githubFront(in, s)
	if title != "GitHub" || freshness != "Just read" || keys[0].Face.State != "5 PRs" || keys[1].Face.State != "1 direct" {
		t.Errorf("front heading %q / %q", title, freshness)
	}
	if keys[12].Face.State == "Merge gates" || keys[12].Tap.View != "prs" {
		t.Error("tracked review summary missing")
	}
	seen := map[string]bool{}
	for _, k := range keys[3:8] {
		if k.Tap == nil || k.Tap.URL == "" || seen[k.Tap.URL] {
			t.Fatalf("duplicate or missing PR: %+v", k)
		}
		seen[k.Tap.URL] = true
	}
}

func TestConsoleListTabIdentityAndSections(t *testing.T) {
	tab := apps.Tab{App: "Dia", Window: "7", ID: "4", Pinned: true, Title: "fix: keep queue order by SOMEONE · Pull Request #781 · org/queue", URL: "https://github.com/org/queue/pull/781/changes?view=split#details"}
	key := boundTab(tab)
	checkListCard(t, key)
	if key.Face.Head != "queue #781" || key.Face.Name != "keep queue order" || !strings.Contains(key.Face.State, "Diff") || key.Tap.TabURL != tab.URL || key.Tap.ID != tab.Ref() {
		t.Errorf("unexpected diff %q %q %q", key.Face.Head, key.Face.Name, key.Face.State)
	}
	tab.URL = "https://github.com/org/queue/pull/781/checks"
	if next := boundTab(tab); next.Ident == key.Ident || !strings.Contains(next.Face.State, "CI") {
		t.Fatal("same tab navigated to checks without changing identity")
	}
	for _, u := range []string{"https://github.com/org/repo/pull/new", "https://github.com/org/repo/pull/0", "https://example.github.com/org/repo/pull/74", "https://github.com/org/repo/docs/pull/74", "https://github.com/org/repo/pull/47a"} {
		if matchesGroup(apps.Tab{URL: u}, "Pull requests") {
			t.Error("misclassified", u)
		}
	}
	if !matchesGroup(apps.Tab{URL: "https://teams.live.com/meet"}, "Meetings") {
		t.Error("missing Teams live")
	}
}

func TestConsoleListBrowserCoverage(t *testing.T) {
	in := inboxInput(t, 0)
	in.Cfg.Browsers = []string{"Dia", "Safari", "Google Chrome"}
	in.Cfg.Docs = []config.Link{{Name: "Doc", URL: "https://docs.example.org/"}}
	in.Apps.Browser = apps.Tabs{Browsers: []apps.BrowserRead{
		{App: "Dia", At: in.Now, Running: true},
		{App: "Safari", At: in.Now, Err: "ALLOW"},
		{App: "Google Chrome", At: in.Now, Err: "ALLOW"},
	}, Tabs: []apps.Tab{
		{App: "Dia", Window: "1", ID: "7", URL: "https://docs.example.org/guide", Title: "Product guide | Work", Pinned: true},
		{App: "Dia", Window: "1", ID: "8", URL: "https://docs.example.org/guide", Title: "Product guide | Work", Seen: in.Now.Add(-time.Minute)},
	}}
	_, _, keys := browserDirectory(in)
	var access, previews int
	for _, k := range keys {
		if k.Tap == nil {
			continue
		}
		switch k.Tap.Kind {
		case "settings":
			access++
		case "tab":
			previews++
		case "view":
			if k.Tap.ID == "Docs" && (k.Face.State != "2+ tabs" || k.Face.Name != "Doc tabs") {
				t.Errorf("doc category: %+v", k)
			}
			if k.Tap.View == "docs" && k.Face.State != "1 link" {
				t.Errorf("doc links: %+v", k)
			}
		}
	}
	if access != 1 || previews != 1 {
		t.Errorf("got %d settings and %d previews", access, previews)
	}
	in.View.ID = "Dia"
	_, state, keys := browserDirectory(in)
	if state != "2 tabs" || len(keys) != 2 || keys[0].Tap.ID == keys[1].Tap.ID {
		t.Errorf("lost distinct physical tabs, got %q and %d keys", state, len(keys))
	}
}

func TestConsoleListSlackEvidence(t *testing.T) {
	in := slackTestInput(t, 2)
	in.Apps.Slack.Inbox[0] = apps.SlackItem{ID: "D1111111", Name: "Sam", Unread: true}
	in.Apps.Slack.Inbox[1] = apps.SlackItem{ID: "C1111111", Name: "team-support", Unread: true}
	in.Apps.Slack.Inbox[2] = in.Apps.Slack.Inbox[0]
	_, _, keys := consoleSlackPage(in)
	if keys[0].Face.State != "1+ unread" || keys[8].Face.State != "2+ chats" {
		t.Fatalf("badge was reused as a count: %q %q", keys[0].Face.State, keys[8].Face.State)
	}
	if keys[3].Face.Lane != face.Turn || keys[4].Face.Lane != face.Turn {
		t.Fatal("unread evidence lost")
	}
	if keys[5].Face.Name == keys[6].Face.Name || !strings.HasSuffix(keys[5].Face.Name, "0") || !strings.HasSuffix(keys[6].Face.Name, "1") {
		t.Errorf("ambiguous channel names: %q, %q", keys[5].Face.Name, keys[6].Face.Name)
	}
	in.Apps.Slack.Observed = in.Now.Add(-time.Minute)
	_, _, keys = consoleSlackPage(in)
	if keys[0].Face.State != "Recent" || keys[8].Face.State != "" {
		t.Fatal("stale sample claimed an unread count")
	}
}

func TestConsoleListDistinctTabs(t *testing.T) {
	tab := apps.Tab{App: "Dia", Window: "1", ID: "7", URL: "https://docs.example.org/guide", Title: "Onboarding | Work"}
	items := []Key{boundTab(tab)}
	tab.ID = "8"
	items = append(items, boundTab(tab))
	distinguishTabs(items)
	for i, k := range items {
		checkListCard(t, k)
		if !strings.HasSuffix(k.Face.Head, itoa(i+1)+"/2") || k.Tap.ID != "Dia/1/"+itoa(i+7) {
			t.Fatalf("duplicate tab target lost: %+v", k)
		}
	}
	tab.Title = "feat: Group by card · Pull Request #11"
	tab.URL = "https://github.com/org/web/pull/11"
	if k := boundTab(tab); k.Face.Name != "Group by card" {
		t.Errorf("lost subject: %q", k.Face.Name)
	}
}
