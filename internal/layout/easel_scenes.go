package layout

import (
	"math"
	"slices"
	"time"

	"github.com/topazoo/deckd/internal/easel"
)

// Materialize only the open panel. The original board still owns values,
// navigation and consent. Long labels use the standard wrapping renderer.
func illustratedPanel(b easel.Board, scene string, now time.Time) (easel.Board, string) {
	if scene == "" {
		return b, ""
	}
	a := &easelArt{nodes: b.Nodes, trace: b.Trace}
	for i, n := range a.nodes {
		if !a.fit(n.Label) || scene != "trend" && !a.fit(a.caption(i)) {
			return plainPanel(b), "shorten labels or values to fit one key"
		}
	}
	switch scene {
	case "metro":
		main, branches := easel.MetroRoute(b)
		if main == 0 {
			return plainPanel(b), "use a line with up to two branches"
		}
		metroArt(a, main, branches)
	case "orbit":
		orbitArt(a)
	case "spotlight":
		spotlightArt(a)
	case "skyline":
		skylineArt(a)
	case "waterfall", "compare":
		v, u, ok := easel.Quantities(a.nodes)
		if !ok {
			return plainPanel(b), "use same-unit numeric values"
		}
		if scene == "compare" {
			compareArt(a, v, u)
		} else {
			waterfallArt(a, v, u)
		}
	case "trend":
		trendArt(a, now)
	}
	b.Kind = "sketch"
	b.Ink = a.ink
	b.Nodes = a.nodes
	b.Edges = nil
	b.Trace = nil
	return b, ""
}

func plainPanel(b easel.Board) easel.Board {
	if len(b.Edges) == 0 {
		b.Kind = "list"
	} else {
		b.Kind = "flow"
	}
	return b
}

// One uninterrupted horizon, interactive destinations below. The scene
// varies with subject count and state. No invented dashboard figures.
func skylineArt(a *easelArt) {
	sun := "orange"
	for i, n := range a.nodes {
		if n.State == "blocked" || n.State == "warning" {
			sun = a.tone(i, sun)
			break
		}
	}
	a.dot(sun, 50, 10, 8)
	a.path("black", 41, 10, 59, 10, 59, 12, 41, 12, 41, 14, 59, 14, 59, 16, 41, 16)
	a.path("violet", 0, 12, 4, 12, 4, 15, 8, 15, 8, 9, 12, 9, 12, 15, 15, 15, 15, 13, 19, 13, 19, 16, 23, 16, 23, 10, 27, 10, 27, 15, 31, 15, 31, 17, 35, 17, 35, 11, 40, 11, 40, 16, 44, 16, 44, 18, 47, 18)
	a.path("violet", 53, 18, 57, 18, 57, 14, 61, 14, 61, 16, 65, 16, 65, 12, 69, 12, 69, 16, 73, 16, 73, 11, 78, 11, 78, 15, 82, 15, 82, 8, 86, 8, 86, 15, 89, 15, 89, 11, 94, 11, 94, 16, 97, 16, 97, 14, 99, 14)
	a.path("cyan", 0, 17, 2, 17, 2, 6, 5, 6, 5, 17, 10, 17, 10, 4, 13, 2, 13, 0, 13, 19, 17, 19, 17, 16, 20, 16, 20, 18, 24, 18, 24, 14, 27, 14, 27, 18, 29, 18, 29, 7, 31, 5, 31, 1, 31, 5, 33, 7, 33, 19, 38, 19, 38, 15, 41, 15, 41, 19, 59, 19)
	a.path("cyan", 59, 19, 59, 17, 64, 17, 64, 6, 66, 6, 66, 3, 68, 3, 68, 0, 68, 19, 72, 19, 72, 8, 76, 8, 76, 18, 81, 18, 81, 13, 84, 13, 84, 18, 87, 18, 87, 6, 91, 3, 91, 0, 91, 18, 94, 18, 94, 9, 97, 9, 97, 18, 99, 18)
	for i, x := range []int{3, 31, 66, 89} {
		a.path([]string{"amber", "orange"}[i%2], x, 8, x, 14, x, 12, x+1, 12, x, 12, x, 10, x+1, 10)
	}
	a.path("cyan", 9, 39, 43, 20, 57, 20, 91, 39)
	a.path("blue", 0, 26, 34, 20, 1, 39)
	a.path("blue", 99, 26, 66, 20, 99, 39)
	a.path("violet", 0, 22, 99, 22, 99, 25, 0, 25, 0, 29, 99, 29, 99, 35, 0, 35)
	a.path(sun, 23, 39, 47, 20, 53, 20, 77, 39)
	for i, n := range a.nodes {
		col := i * 2
		if len(a.nodes) == 2 {
			col = 1 + i*2
		}
		c := a.tone(i, []string{"cyan", "amber", "violet"}[i])
		x := 10 + 20*col
		a.box("black", x-9, 26, x+9, 37)
		a.rect(c, x-9, 26, x+9, 37)
		a.text(c, x, 32, n.Label)
		a.place(i, col, 1)
	}
}

// Draw observations in their actual order. The single marked key opens
// the full timestamp and measurement range. Stale data is always explicit.
func trendArt(a *easelArt, now time.Time) {
	sample := a.nodes[0].Sample
	v := sample.Values
	low, high := slices.Min(v), slices.Max(v)
	color := "cyan"
	status := measurementStatus(easel.Series{Values: v, At: sample.At}, now, false)
	if status != "" {
		color = "slate"
	}
	points := make([]int, 0, len(v)*2)
	for i, y := range v {
		x := 3 + int(math.Round(float64(i)*94/float64(len(v)-1)))
		row := 15
		if high > low {
			row = 4 + int(math.Round(22*(high-y)/(high-low)))
		}
		points = append(points, x, row)
	}
	for y := 4; y <= 26; y += 11 {
		for x := 1; x < 99; x += 10 {
			a.line("slate", x, y, x+1, y)
		}
	}
	a.path(color, points...)
	if low != high && status == "" {
		i := slices.Index(v, high)
		a.ring("amber", points[2*i], points[2*i+1], 2)
	}
	end := points[len(points)-1]
	a.dot(color, 97, end, 1)
	a.place(0, 4, end/20)
	latest := metricNumber(v[len(v)-1], sample.Unit)
	timeLabel := sample.At.Local().Format("15:04")
	if status != "" {
		timeLabel = status
	}
	for i, label := range []string{a.nodes[0].Label, metricNumber(v[0], sample.Unit), "to", latest, timeLabel} {
		tint := []string{"white", "slate", "white", color, "white"}[i]
		if i == 4 && status != "" {
			tint = "amber"
		}
		if !a.fit(label) {
			label = "Details"
		}
		a.text(tint, 10+20*i, 35, label)
	}
}

// PrepareEasel applies the same typography and data checks for previews,
// publication feedback, and actual key layout. b must be a validated panel.
func PrepareEasel(b easel.Board, s easel.Snapshot, now time.Time) (easel.Board, string, string) {
	b.Nodes = slices.Clone(b.Nodes)
	for i, n := range b.Nodes {
		b.Nodes[i].Value = easelValue(n, b.ID+"/"+n.ID, s, now)
	}
	if b.Kind == "sketch" {
		note := easel.ClarityAdvice(b)
		b.Ink = expandSymbols(b.Ink, b.Nodes)
		return b, "sketch", note
	}
	scene := easel.Scene(b)
	out, note := illustratedPanel(b, scene, now)
	if scene == "" || note != "" {
		scene = out.Kind
	}
	if note == "" {
		note = easel.ClarityAdvice(b)
	}
	return out, scene, note
}

func expandSymbols(ink []easel.Mark, nodes []easel.Node) []easel.Mark {
	if !slices.ContainsFunc(ink, func(m easel.Mark) bool {
		return m.Op == "glyph" || m.Op == "badge" || m.Op == "station" || m.Op == "value"
	}) {
		return ink
	}
	a := easelArt{}
	for _, m := range ink {
		x, y, c := m.Points[0], m.Points[1], m.Color
		if c == "" {
			c = "cyan"
		}
		switch m.Op {
		case "glyph":
			a.symbol(m.Text, x, y, c)
		case "station":
			a.dot("black", x, y, 3)
			a.ring(c, x, y, 3)
			a.dot("white", x, y, 1)
		case "badge":
			a.box("black", x-9, y-5, x+9, y+5)
			a.rect(c, x-9, y-5, x+9, y+5)
			a.text(c, x, y, m.Text)
		case "value":
			// Resolve on each frame so patches, sample freshness and live
			// measurements change the label without modifying stored artwork.
			for _, n := range nodes {
				if n.ID == m.Text {
					a.text(m.Color, x, y, firstNonEmpty(n.Value, "—"))
					break
				}
			}
		default:
			a.ink = append(a.ink, m)
		}
	}
	return a.ink
}
