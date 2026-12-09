package layout

import (
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/render"
)

// An artifact's address is only an id: 74 of 79 artifact links in a week came with no title, and their keys drew an
// age and nothing else (audit 2026-12-08). One with no title is named by the chat it came from.
func TestAnArtifactWithNoTitleIsNamedByItsChat(t *testing.T) {
	c := chat("aa01", "smores", "turn", "YOUR TURN", time.Minute)
	c.Links = []live.LinkSnap{
		{URL: "https://claude.ai/artifact/1qXq8HzyXoJibrDt9VuaY6", Kind: "artifact", At: t0.Add(-2 * time.Hour)},
		{URL: "https://claude.ai/artifact/SizUWCBoQA8MKxEpuWvQas", Kind: "artifact", At: t0.Add(-3 * time.Hour), Title: "Q4 plan"},
	}
	long := chat("bb02", "warehouse-billing-review", "turn", "YOUR TURN", time.Minute)
	long.Links = []live.LinkSnap{{URL: "https://claude.ai/artifact/XVi4JLVEzF8ffWqhzifP6k", Kind: "artifact", At: t0.Add(-4 * time.Hour)}}
	shortened := chat("dd04", "reconcile-the-quarterly-settlement-files-against-every-network-feed", "turn", "YOUR TURN", time.Minute)
	shortened.Links = []live.LinkSnap{{URL: "https://claude.ai/artifact/Wq3eRt5yU7iO9pA1sD2fG4", Kind: "artifact", At: t0.Add(-6 * time.Hour)}}
	huge := chat("cc03", "internationalisation-reconciliations", "turn", "YOUR TURN", time.Minute)
	huge.Links = []live.LinkSnap{{URL: "https://claude.ai/artifact/Zr7kQpL2mN8vX4cB6dF1gH", Kind: "artifact", At: t0.Add(-5 * time.Hour)}}
	x := inp(t, snapOf(c, long, shortened, huge), NewMemory())
	x.View = View{Name: "artifacts"}
	want := map[string]string{
		"artifact:https://claude.ai/artifact/1qXq8HzyXoJibrDt9VuaY6": "FROM smores",
		"artifact:https://claude.ai/artifact/SizUWCBoQA8MKxEpuWvQas": "Q4 plan",
		"artifact:https://claude.ai/artifact/XVi4JLVEzF8ffWqhzifP6k": "FROM warehouse billing review",
		"artifact:https://claude.ai/artifact/Wq3eRt5yU7iO9pA1sD2fG4": "FROM reconcile quarterly", // its chat's short name
		"artifact:https://claude.ai/artifact/Zr7kQpL2mN8vX4cB6dF1gH": "FROM internati",           // as its chat's key shows it
	}
	if n := linkName(live.LinkSnap{URL: "https://claude.ai/artifact/Zr7kQpL2mN8vX4cB6dF1gH", Kind: "artifact"}); n != "artifact" {
		t.Errorf("an untitled artifact's own name: %q, want artifact, never its id", n)
	}
	found := 0
	for _, k := range artifactsPage(x) {
		w, ok := want[k.Ident]
		if !ok {
			continue
		}
		found++
		if k.Face.Name != w {
			t.Errorf("%s: named %q, want %q", k.Ident, k.Face.Name, w)
		}
		if _, over := render.Draw(k.Face); len(over) > 0 {
			t.Errorf("%s: draws with words left out: %+v", k.Ident, over)
		}
	}
	if found != len(want) {
		t.Fatalf("%d of %d artifact keys on the page", found, len(want))
	}
}
