package easel

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

const SceneGuide = "Use metro for a 2–5 stop route, orbit for a hub and 2–4 spokes, spotlight for a subject and 1–2 facts, waterfall for 2–4 consecutive durations, compare for 2–4 alternatives with the same unit, trend for one timestamped sample, skyline for 2–3 child views. Omit kind for auto. For these scenes supply facts and optional icons without coordinates."

var sceneKinds = []string{"auto", "metro", "orbit", "spotlight", "waterfall", "compare", "trend", "skyline", "plan", "flow", "system", "list", "sketch"}

// Keep source nodes and links in the store, never generated pixels or marks.
// This makes a patch sufficient to update the graphic and all derived values.
var sceneNumber = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?)\s*([[:alpha:]µ%]+(?:/[[:alpha:]]+)?)?$`)

// Quantities is intentionally conservative. Do not invent unit conversions,
// parse a range as one number, or put unlike measurements on the same scale.
func Quantities(nodes []Node) ([]float64, string, bool) {
	if len(nodes) < 2 || len(nodes) > 4 {
		return nil, "", false
	}
	nums := make([]float64, len(nodes))
	unit := ""
	positive := false
	for i, n := range nodes {
		m := sceneNumber.FindStringSubmatch(strings.TrimSpace(n.Value))
		if m == nil || i > 0 && unit != m[2] {
			return nil, "", false
		}
		v, err := strconv.ParseFloat(m[1], 64)
		if err != nil {
			return nil, "", false
		}
		nums[i] = v
		unit = m[2]
		positive = positive || v > 0
	}
	return nums, unit, positive
}

// MetroRoute recognizes the ordered trunk followed by up to two optional
// one-stop spurs. It never discards a link or an edge caption to fit a scene.
func MetroRoute(b Board) (int, []int) {
	n := len(b.Nodes)
	if n < 2 || n > 6 || len(b.Edges) != n-1 {
		return 0, nil
	}
	parent := make(map[int]int, n-1)
	for _, e := range b.Edges {
		if e.Label != "" {
			return 0, nil
		}
		from, to := -1, -1
		for i, v := range b.Nodes {
			if v.ID == e.From {
				from = i
			}
			if v.ID == e.To {
				to = i
			}
		}
		if from < 0 || to <= 0 || from >= to || parent[to] != 0 {
			return 0, nil
		}
		parent[to] = from + 1
	}
	main := 1
	for main < n && parent[main] == main {
		main++
	}
	if main < 2 || main > 5 || n-main > 2 {
		return 0, nil
	}
	var spurs []int
	for i := main; i < n; i++ {
		s := parent[i] - 1
		if s < 0 || s >= main || len(spurs) > 0 && spurs[0] == s {
			return 0, nil
		}
		spurs = append(spurs, s)
	}
	return main, spurs
}
func isHub(b Board) bool {
	if len(b.Nodes) < 3 || len(b.Nodes) > 5 || len(b.Edges) != len(b.Nodes)-1 {
		return false
	}
	for _, e := range b.Edges {
		if e.From != b.Nodes[0].ID || e.Label != "" {
			return false
		}
	}
	return true
}
func cityIndex(nodes []Node) bool {
	if len(nodes) < 2 || len(nodes) > 3 {
		return false
	}
	for _, n := range nodes {
		if n.Child == nil || n.Value != "" || n.Sample != nil || n.Metric != nil {
			return false
		}
	}
	return true
}
func autoKind(b Board) string {
	switch {
	case len(b.Ink) > 0:
		return "sketch"
	case len(b.Edges) > 0:
		return "system"
	case len(b.Nodes) == 0 || b.Nodes[0].X != nil || len(b.Trace) > 0:
		return "list"
	case cityIndex(b.Nodes):
		return "skyline"
	case len(b.Nodes) == 1 && b.Nodes[0].Sample != nil && len(b.Nodes[0].Sample.Values) >= 3:
		return "trend"
	}
	if _, _, ok := Quantities(b.Nodes); ok {
		return "compare"
	}
	if len(b.Nodes) == 2 || len(b.Nodes) == 3 {
		return "spotlight"
	}
	return "list"
}
func validateScene(b Board) error {
	n := len(b.Nodes)
	switch b.Kind {
	case "list", "flow", "plan", "system", "sketch":
		return nil
	case "orbit":
		if !isHub(b) {
			return errors.New("orbit needs a hub followed by 2–4 spokes, omit edges or use system for a custom graph")
		}
	case "metro":
		if main, _ := MetroRoute(b); main == 0 {
			return errors.New("metro needs an ordered line of 2–5 stops and up to two one-stop spurs, use flow for other links")
		}
	case "compare", "waterfall":
		if _, _, ok := Quantities(b.Nodes); !ok {
			return errors.New("use 2–4 nonnegative numeric values with one common unit and a positive maximum, e.g. 80 ms and 600 ms")
		}
	case "skyline":
		if !cityIndex(b.Nodes) {
			return errors.New("skyline needs 2–3 destinations with child panels, put readings inside the children")
		}
	case "spotlight":
		if n < 2 || n > 3 {
			return errors.New("spotlight needs one subject and one or two related facts")
		}
	case "trend":
		if n != 1 || b.Nodes[0].Sample == nil || len(b.Nodes[0].Sample.Values) < 3 || b.Nodes[0].Child != nil {
			return errors.New("trend needs one node with a timestamped sample of 3–30 points and no child")
		}
	default:
		return errors.New("unknown drawing kind")
	}
	if len(b.Nodes) > 0 && b.Nodes[0].X != nil {
		return errors.New("omit x and y for illustrated panels")
	}
	if b.Kind != "metro" && b.Kind != "orbit" && (len(b.Trace) != 0 || len(b.Edges) != 0) {
		return errors.New("use metro, orbit or flow for linked nodes and traces")
	}
	return nil
}

// Scene selects the same rich presentation for ordinary model calls, without
// silently dropping a caption, inventing timings or moving hand-placed nodes.
func Scene(b Board) string {
	switch b.Kind {
	case "metro", "orbit", "skyline", "spotlight", "compare", "waterfall", "trend":
		return b.Kind
	case "flow", "system", "plan":
		if len(b.Nodes) == 0 || b.Nodes[0].X != nil {
			return ""
		}
		if isHub(b) && len(b.Trace) == 0 {
			return "orbit"
		}
		if main, _ := MetroRoute(b); main != 0 {
			return "metro"
		}
	case "list":
		if len(b.Trace) == 0 && len(b.Nodes) > 0 && b.Nodes[0].X == nil {
			if cityIndex(b.Nodes) {
				return "skyline"
			}
			if _, _, ok := Quantities(b.Nodes); ok {
				return "compare"
			}
		}
	}
	return ""
}
