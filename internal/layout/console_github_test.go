package layout

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/prinbox"
	"github.com/topazoo/deckd/internal/render"
)

func inboxInput(t *testing.T, n int) Input {
	t.Helper()
	in := inp(t, snapOf(), NewMemory())
	in.Cfg.Console = true
	in.View = View{Name: prinbox.Key}
	s := prinbox.Snapshot{Authored: prinbox.List{At: t0}, Reviews: prinbox.List{At: t0}}
	for i := 0; i < n; i++ {
		s.Authored.Rows = append(s.Authored.Rows, prinbox.PR{
			Repo: "org/api", Number: i + 1, Title: fmt.Sprintf("fix: save report %d", i+1),
			Checks: []string{"fail", "pending", "pass", "none", ""}[i%5],
		})
	}
	in.Ext = map[string]any{prinbox.Key: s}
	return in
}

func TestConsoleGitHubAccountAndTrackedScopes(t *testing.T) {
	in := inboxInput(t, 5)
	s := in.Ext[prinbox.Key].(prinbox.Snapshot)
	s.Authored.Rows[0].Draft = true
	s.Authored.Rows[1].Review = "REVIEW_REQUIRED"
	s.Authored.Rows[2].Review = "APPROVED"
	s.Authored.Rows[3].Review = "CHANGES_REQUESTED"
	s.Reviews.Rows = []prinbox.PR{{Repo: "other/web", Number: 55, Title: "Add settings", Checks: "pass"}}
	in.Ext[prinbox.Key] = s
	tracked := pr("org/api#77")
	chat := chat("chat-123", "API", "work", "WORKING", time.Minute)
	chat.PRs = []string{tracked.Key}
	in.Snap = snapOf(chat)
	in.Snap.PRs[tracked.Key] = tracked
	tile, ok := tile(prinbox.Key)
	if !ok {
		t.Fatal("GitHub tile is not registered")
	}
	home := tile.Keys(in, 1)[0]
	if home.Face.Badge != "5" || home.Face.Lane != face.Stall || home.Tap.View != prinbox.Key || home.Hold != nil {
		t.Fatalf("home = %+v", home)
	}
	menu := Layout(in)
	for i, k := range menu {
		if k.Face.Kind == face.Blank || i != 1 && k.Tap == nil {
			t.Errorf("menu key %d lacks content or navigation", i)
		}
	}
	if menu[0].Tap.Kind != "back" || menu[4].Tap.View != "prs" || menu[14].Tap.View != "plans" || menu[3].Face.State != "1 direct" {
		t.Fatal("missing Back, review requests, tracked PRs or plans")
	}
	for i, number := range map[int]int{3: 55, 5: 1, 6: 2, 7: 3, 8: 4, 9: 5, 10: 1, 11: 2, 12: 4, 13: 3} {
		in.View = View{Name: menu[i].Tap.View, ID: menu[i].Tap.ID}
		keys := Layout(in)
		row := keys[2]
		repo := "org/api"
		if i == 3 {
			repo = "other/web"
		}
		if keys[1].Face.State != "1 PR" || row.Tap == nil || row.Tap.Kind != "url" || row.Hold != nil ||
			row.Tap.URL != fmt.Sprintf("https://github.com/%s/pull/%d", repo, number) ||
			!strings.Contains(row.Face.Head, "#"+itoa(number)) || row.Face.State == "" || row.Face.Subject == "" {
			t.Errorf("filter %d = %+v", i, row)
		}
	}
	in.View = View{Name: menu[4].Tap.View}
	row := Layout(in)[2]
	if row.Tap == nil || row.Tap.View != "pr" || row.Tap.ID != tracked.Key {
		t.Fatalf("chat PRs bypassed tracked details: %+v", row)
	}
}

func TestConsoleGitHubPaginatesLongAccounts(t *testing.T) {
	in := inboxInput(t, 117)
	in.View.ID = "open"
	seen := make(map[string]bool)
	for part := 0; part < 10; part++ {
		keys := Layout(in)
		for _, k := range keys {
			if !strings.HasPrefix(k.Ident, "github:pr:") {
				continue
			}
			if seen[k.Tap.URL] {
				t.Fatalf("duplicate item %s", k.Tap.URL)
			}
			seen[k.Tap.URL] = true
		}
		next := keys[N-1]
		if next.Tap == nil || next.Tap.Kind != "page" || next.Ident != "page:consolegithub:next" {
			t.Fatalf("part %d missing Next", part)
		}
		in.View.Page = next.Tap.Page
	}
	if len(seen) != 117 || in.View.Page != 0 {
		t.Fatalf("saw %d PRs, next page %d", len(seen), in.View.Page)
	}
}

func TestConsoleGitHubStalePartialEmptyAndOffline(t *testing.T) {
	in := inboxInput(t, 0)
	for _, tt := range []struct {
		list         prinbox.List
		state, badge string
	}{
		{prinbox.List{}, "Reading", ""},
		{prinbox.List{Unavailable: true}, "No data", ""},
		{prinbox.List{At: t0, Partial: true}, "Partial", ""},
		{prinbox.List{At: t0.Add(-time.Hour)}, "Stale", ""},
		{prinbox.List{At: t0}, "0 open", "0"},
	} {
		in.Ext[prinbox.Key] = prinbox.Snapshot{Authored: tt.list, Reviews: prinbox.List{At: t0}}
		home := consoleGitHubKey(in)
		if home.Face.State != tt.state || home.Face.Badge != tt.badge || home.Tap == nil {
			t.Errorf("home for %+v = %+v", tt.list, home)
		}
	}
	in = inboxInput(t, 1)
	in.Now = in.Now.Add(time.Hour)
	in.View.ID = "fail"
	keys := Layout(in)
	if !strings.Contains(keys[1].Face.State, "Stale") || keys[2].Face.State != "Last seen" || keys[2].Face.Lane != face.Quiet {
		t.Fatal("stale CI still shown as a live failure")
	}
}

func TestConsoleGitHubKeepsTheNumberBesideTheArrow(t *testing.T) {
	p := prinbox.PR{Repo: "org/very-long-repository-name", Number: 12345, Checks: "pass", Title: "feat: add sorting"}
	k := inboxPRKey(p, true)
	if !strings.HasSuffix(k.Face.Head, "#12345") || render.Advance(k.Face.Head, 17, 700) > 101 || k.Face.Name != "add sorting" {
		t.Fatalf("PR heading lost its number or title: %+v", k.Face)
	}
}
