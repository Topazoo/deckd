package easel

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Omitting the purpose explicitly requests library-only publication.
// Density is a design hint, not a reason to lose a valid drawing on Home.
func ManualReason(b Board) string {
	if strings.TrimSpace(b.Purpose) == "" {
		return "add a purpose to display automatically"
	}
	return ""
}
func ClarityAdvice(b Board) string {
	if len(b.Nodes) > 6 || len(b.Edges) > 7 {
		return "move detail into child diagrams for easier reading"
	}
	if b.Kind == "sketch" {
		// A detailed panorama may have many strokes. Look for competing
		// captions on one LCD rather than counting ink on the whole deck.
		lines := make(map[[2]int]int)
		for _, m := range b.Ink {
			if len(m.Points) != 2 || m.Op != "text" && m.Op != "badge" && m.Op != "value" {
				continue
			}
			cell := [2]int{m.Points[0] / 20, m.Points[1] / 20}
			y := m.Points[1] % 20
			if prior, ok := lines[cell]; ok {
				if prior < 0 || y-prior < 6 && prior-y < 6 {
					return "give each key at most two short captions, spaced six units apart"
				}
				lines[cell] = -1
			} else {
				lines[cell] = y
			}
		}
	} else if len(b.Nodes) < 2 && b.Kind != "trend" {
		return "prefer chat for a single status"
	}
	seen := map[string]bool{}
	active := 0
	for _, n := range b.Nodes {
		label := strings.ToLower(strings.Join(strings.Fields(n.Label), " "))
		if seen[label] || len(strings.Fields(label)) > 2 || utf8.RuneCountInString(label) > 18 {
			return "use short distinct labels for easier reading"
		}
		seen[label] = true
		if n.State == "active" {
			active++
		}
	}
	if active > 1 {
		return "focus on a single active step for easier reading"
	}
	return ""
}

func MetricKey(path string, m Metric) string {
	raw, _ := json.Marshal(m)
	return fmt.Sprintf("%s@%x", path, sha256.Sum256(raw))
}
func (b Board) Metrics(yield func(string, Metric)) {
	var walk func(string, []Node)
	walk = func(path string, nodes []Node) {
		for _, n := range nodes {
			key := path + "/" + n.ID
			if n.Metric != nil {
				yield(MetricKey(key, *n.Metric), *n.Metric)
			}
			if n.Child != nil {
				walk(key, n.Child.Nodes)
			}
		}
	}
	walk(b.ID, b.Nodes)
}
