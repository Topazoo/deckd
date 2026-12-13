package layout

import (
	"slices"
	"strings"
	"testing"

	"github.com/topazoo/deckd/internal/config"
)

// The settings' place puts a key in the spot of one of deckd's on the home deckd lays out: every spot of it, "blank"
// the first empty one, and the first empty one too when its key is not on this home; code's replaces follow, and the
// settings win. A grid of your own is left as it is (customization review, E14).
func TestPlaceAndReplaces(t *testing.T) {
	t.Cleanup(func() { SetReplaces("test-ext", nil) })
	cfg := testCfg(t, config.Config{Place: map[string]string{"link:wiki": "plans", "link:docs": "blank", "app:Mail": "chats"}})
	SetReplaces("test-ext", map[string]string{"link:wiki": "usage", "link:board": "usage"})
	g := gridOf(Input{Cfg: cfg})
	if !slices.Equal(g[0], []string{"app:Mail", "app:Mail", "app:Mail", "allchats", "newchat"}) {
		t.Fatalf("every spot of chats: %q", g[0])
	}
	if !slices.Equal(g[1], []string{"aws", "commands", "link:wiki", "prs", "link:board"}) {
		t.Fatalf("wiki where plans was (the settings win over code), board where usage was: %q", g[1])
	}
	flat := strings.Join(slices.Concat(g...), " ")
	if strings.Contains(flat, "link:docs") {
		t.Fatalf("docs took a spot, but the default home with every tool on has no blank: %q", flat)
	}
	if p := strings.Join(CheckPlace(cfg), "\n"); !strings.Contains(p, `"link:docs" found no spot`) {
		t.Fatalf("check does not say docs found no spot: %q", p)
	}
	off := testCfg(t, config.Config{Tools: []string{"slack"}, Place: map[string]string{"link:docs": "blank", "link:wiki": "plans"}})
	g = gridOf(Input{Cfg: off})
	flat = strings.Join(slices.Concat(g...), " ")
	if !strings.Contains(flat, "link:docs") || !strings.Contains(flat, "link:wiki") {
		t.Fatalf("with tools off, blank spots take them (plans is off, so wiki takes an empty spot too): %q", flat)
	}
	mine := testCfg(t, config.Config{Place: map[string]string{"link:wiki": "plans"},
		Grid: [][]string{{"chats", "chats", "chats", "allchats", "newchat"}, {"aws", "commands", "plans", "prs", "usage"},
			{"slack", "browser", "mic", "camera", "more"}}})
	if g := gridOf(Input{Cfg: mine}); g[1][2] != "plans" {
		t.Fatalf("a grid of your own changed: %q", g[1])
	}
	if p := CheckPlace(mine); len(p) != 1 || !strings.Contains(p[0], "your grid lays out home") {
		t.Fatalf("check with a grid of your own: %q", p)
	}
	bad := testCfg(t, config.Config{Place: map[string]string{"no-such:tile": "plans", "link:wiki": "nowhere"}})
	got := strings.Join(CheckPlace(bad), "\n")
	for _, want := range []string{`no tile named "no-such:tile"`, `"link:wiki" takes the spot of "nowhere"`} {
		if !strings.Contains(got, want) {
			t.Errorf("check misses %q in:\n%s", want, got)
		}
	}
}
