package layout

import (
	"slices"
	"testing"

	"github.com/topazoo/deckd/internal/easel"
)

// Check all supported arrangements, including the maximum-stroke glyphs.
// A hand-drawn scene still has to fit the same limits as a raw sketch.
func TestOrbitAndSpotlightArt(t *testing.T) {
	for _, scene := range []struct {
		name string
		draw func(*easelArt)
		taps [][]int
	}{
		{"orbit", orbitArt, [][]int{{2, 5, 9}, {2, 5, 9, 1}, {2, 5, 9, 1, 3}}},
		{"spotlight", spotlightArt, [][]int{{0, 4}, {7, 0, 4}}},
	} {
		t.Run(scene.name, func(t *testing.T) {
			for _, targets := range scene.taps {
				for _, icon := range []string{"", "agent", "api", "cloud", "test", "queue", "branch", "deploy", "web"} {
					nodes := []easel.Node{
						{ID: "job", Label: "Worker", Value: "600 ms", State: "active"},
						{ID: "warn", Label: "Alerts", State: "warning"},
						{ID: "mail", Label: "Mail", State: "blocked"},
						{ID: "log", Label: "Audit", State: "done"},
						{ID: "sync", Label: "Sync"},
					}[:len(targets)]
					for i := range nodes {
						nodes[i].Icon = icon
					}
					a := &easelArt{nodes: nodes}
					scene.draw(a)
					if _, err := easel.Validate(easel.Board{ID: "test", Title: scene.name, Kind: "sketch", Nodes: a.nodes, Ink: a.ink}); err != nil {
						t.Fatalf("%d %s: %v", len(targets), icon, err)
					}
					labels := map[string]int{}
					for _, mark := range a.ink {
						if mark.Op == "text" {
							labels[mark.Text]++
						}
					}
					for i, k := range targets {
						n := a.nodes[i]
						if n.X == nil || n.Y == nil || *n.X != k%5 || *n.Y != k/5 {
							t.Fatalf("incorrect hotspot for %s with %d nodes", n.ID, len(targets))
						}
						if labels[n.Label] != 1 || a.caption(i) != "" && labels[a.caption(i)] != 1 {
							t.Fatalf("missing or duplicated label or caption for %s", n.ID)
						}
					}
				}
			}
		})
	}
}

func TestSpotlightExpressionFollowsSubject(t *testing.T) {
	// Fixed values prevent changes in caption text from disguising a
	// missing change of expression.
	var expressions [][]int
	for _, state := range []string{"active", "done", "blocked"} {
		a := &easelArt{nodes: []easel.Node{{Label: "Bot", State: state, Value: "42"}, {Label: "Work"}}}
		spotlightArt(a)
		var expression []int
		for _, m := range a.ink {
			if m.Op == "path" && m.Color == "white" {
				expression = m.Points
			}
		}
		if len(expression) == 0 {
			t.Fatalf("no expression in %s", state)
		}
		for _, other := range expressions {
			if slices.Equal(expression, other) {
				t.Fatalf("unchanged expression in %s", state)
			}
		}
		expressions = append(expressions, expression)
	}
}
