package layout

import (
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/engine/github"
	"github.com/topazoo/deckd/internal/engine/live"
)

// When no GitHub read has worked since the deck started, PRS says so: it read 0 PRS TO MERGE, dimmed, as if there
// were nothing to merge (audit 2026-12-08). Before any PR is named, and after a good read, it counts as before.
func TestPRSSaysWhenItHasNoGitHubData(t *testing.T) {
	s := live.Snapshot{At: t0, Sources: map[string]live.SourceSnap{}, PRs: map[string]github.PR{}}
	s.Sources["github"] = live.SourceSnap{OK: false, Error: "1 of 1 GitHub reads failed: HTTP 502"}
	k := prsKey(inp(t, s, NewMemory()))
	if k.Face.State != "NO GITHUB DATA" || k.Face.Name == "0" {
		t.Errorf("no read worked: %+v", k.Face)
	}
	s.Sources["github"] = live.SourceSnap{}
	if k := prsKey(inp(t, s, NewMemory())); k.Face.Name != "0" {
		t.Errorf("nothing named yet: %+v", k.Face)
	}
	s.Sources["github"] = live.SourceSnap{At: t0.Add(-time.Minute), OK: false, Error: "HTTP 502"}
	if k := prsKey(inp(t, s, NewMemory())); k.Face.Name != "0" {
		t.Errorf("after a good read: %+v", k.Face)
	}
}
