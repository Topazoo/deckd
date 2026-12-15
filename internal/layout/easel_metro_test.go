package layout

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/topazoo/deckd/internal/easel"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/preview"
)

// Check all branch positions in either input order, including the worst-case
// ink budget where every station calls for a highlighted failure halo.
func TestEaselMetroTopology(t *testing.T) {
	for main := 2; main <= 5; main++ {
		forks := [][]int{nil}
		for i := range main {
			forks = append(forks, []int{i})
			if main == 5 {
				continue
			}
			for j := range main {
				if i != j {
					forks = append(forks, []int{i, j})
				}
			}
		}
		for _, branch := range forks {
			a := &easelArt{nodes: make([]easel.Node, main+len(branch))}
			for i := range a.nodes {
				a.nodes[i] = easel.Node{ID: itoa(i + 1), Label: "Stop " + itoa(i+1), State: "blocked", Value: "200 ms"}
			}
			metroArt(a, main, branch)
			n := 0
			for _, m := range a.ink {
				n += len(m.Points) / 2
			}
			if len(a.ink) > 64 || n > 256 {
				t.Fatalf("main %d, forks %v: %d marks, %d points", main, branch, len(a.ink), n)
			}
			if _, err := easel.Validate(easel.Board{Kind: "sketch", ID: "test", Title: "Route", Nodes: a.nodes, Ink: a.ink}); err != nil {
				t.Fatalf("main %d, forks %v: %v", main, branch, err)
			}
			prev := -1
			for i, node := range a.nodes {
				if node.X == nil || node.Y == nil || i < main && (*node.Y != 0 || *node.X <= prev) || i >= main && *node.Y != 1 {
					t.Fatalf("station %d not in order", i)
				}
				prev = *node.X
			}
		}
	}
}

func TestEaselMetroEvidence(t *testing.T) {
	for _, trace := range [][]string{nil, {"mail"}, {"api", "login"}, {"api", "queue", "worker", "mail"}} {
		a := &easelArt{trace: trace, nodes: []easel.Node{
			{ID: "api", Label: "API"}, {ID: "queue", Label: "Queue", State: "blocked", Value: "600 ms"},
			{ID: "worker", Label: "Worker"}, {ID: "alerts", Label: "Alerts"},
			{ID: "login", Label: "Login", State: "done"}, {ID: "mail", Label: "Mail"},
		}}
		metroArt(a, 4, []int{0, 2})
		labels := map[string]string{}
		for _, m := range a.ink {
			if m.Op == "text" {
				labels[m.Text] = m.Color
			}
		}
		for _, n := range a.nodes {
			if labels[n.Label] == "" {
				t.Errorf("missing %s", n.Label)
			}
		}
		want := "amber"
		if len(trace) == 1 || len(trace) == 2 {
			want = "slate"
		}
		if labels["600 ms"] != want {
			t.Error("missing queue evidence")
		}
		if len(trace) == 1 && (labels["Worker"] != "slate" || labels["Mail"] != "violet") {
			t.Error("isolated terminal focus lost")
		}
		if len(trace) == 2 && (labels["Queue"] != "slate" || labels["600 ms"] != "slate" || labels["Login"] != "mint") {
			t.Error("branch focus lost")
		}
		if len(trace) == 4 && (labels["Alerts"] != "slate" || labels["Queue"] != "red" || labels["Mail"] != "violet") {
			t.Error("main focus lost")
		}
		if dir := os.Getenv("DECKD_METRO_PROOF"); dir != "" {
			fs := make([]face.Key, 10)
			for i := range fs {
				fs[i] = face.Key{Console: true, Kind: face.Flat, Icon: "easel-sketch", Ink: a.ink, Col: i % 5, Row: i / 5}
			}
			for _, n := range a.nodes {
				fs[*n.X+5*(*n.Y)].Name = n.Label
			}
			img, overflow := preview.Grid(fs, 5)
			if len(overflow) > 0 {
				t.Fatal(overflow)
			}
			if err := os.WriteFile(filepath.Join(dir, "metro-"+itoa(len(trace))+".png"), preview.PNG(img), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}
