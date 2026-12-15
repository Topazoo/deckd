package layout

import (
	"math"
	"slices"
	"strconv"
)

// Series have stable positions and hues. Only explicit node state can
// switch a bar to the console's warning or blocked treatment.
func chartHue(a *easelArt, i int) string {
	return a.tone(i, [...]string{"cyan", "amber", "violet", "mint"}[i])
}

// Keep the exact input caption for each sample. Derived totals use compact
// suffixes and significant digits, never a zero forced by fixed decimals.
func chartAmount(a *easelArt, n float64, unit string) string {
	exact := strconv.FormatFloat(n, 'g', 12, 64)
	for _, s := range []string{exact + unit, exact} {
		if a.fit(s) {
			return s
		}
	}
	for precision := 4; precision >= 1; precision-- {
		if s := "~" + strconv.FormatFloat(n, 'g', precision, 64); a.fit(s) {
			return s
		}
	}
	return "—"
}

func chartPercent(f float64) string {
	switch {
	case f == 0:
		return "0%"
	case f >= 1:
		return "100%"
	case f < .01:
		return "<1%"
	case f > .99:
		return ">99%"
	}
	return strconv.FormatFloat(math.Round(1000*f)/10, 'f', -1, 64) + "%"
}

// A hollow stop is a measured zero. A tiny but positive span is a hairline,
// without moving any subsequent boundary to make space.
func chartSpan(a *easelArt, c string, lo, hi, y, h int, zero bool) {
	switch {
	case zero:
		a.ring(c, lo, y, 1)
	case lo == hi:
		a.line(c, lo, y-h, lo, y+h)
	default:
		a.box(c, lo, y-h, hi, y+h)
	}
}

func chartLegend(a *easelArt, i, col, row int, c string) {
	x := col*20 + 10
	a.place(i, col, row)
	a.text(c, x, 6+row*20, a.nodes[i].Label)
	a.text("white", x, 14+row*20, a.caption(i))
}

// A small share dial, clockwise from noon. Calculate both endpoints from
// fractions of the same total, so adjacent slices meet even after rounding.
func chartArc(a *easelArt, c string, cy int, from, to float64) {
	if to <= from {
		return
	}
	steps := int(math.Ceil((to - from) * 24))
	points := make([]int, 0, 2*(steps+1))
	for i := 0; i <= steps; i++ {
		theta := (from + (to-from)*float64(i)/float64(steps)) * math.Pi * 2
		x, y := 90+int(math.Round(8*math.Sin(theta))), cy-int(math.Round(8*math.Cos(theta)))
		n := len(points)
		if n == 0 || points[n-2] != x || points[n-1] != y {
			points = append(points, x, y)
		}
	}
	if len(points) >= 4 {
		a.path(c, points...)
	}
}

// Step boundaries are computed from the cumulative original samples.
// The first and last pixels coincide with the end ticks on the ruler.
func waterfallArt(a *easelArt, values []float64, unit string) {
	if len(values) < 2 || len(values) > 4 || len(values) != len(a.nodes) {
		return
	}
	peak := slices.Max(values)
	if peak <= 0 {
		return
	}
	sum := 0.
	for _, v := range values {
		sum += v / peak
	}
	total := peak * sum
	first := slices.Index(values, peak)
	const start, end = 23, 77
	a.text("white", 28, 3, chartAmount(a, 0, unit))
	a.text("slate", 50, 3, "Total")
	a.text("white", 70, 3, chartAmount(a, total, unit))
	a.line("slate", start, 6, end, 6)
	for _, x := range []int{start, 36, 50, 64, end} {
		a.line("slate", x, 5, x, 7)
	}
	heights := []int{11, 17, 23, 29}
	if len(values) == 3 {
		heights = []int{11, 17, 28}
	}
	if len(values) == 2 {
		heights = []int{13, 27}
	}
	prev := start
	cumulative := 0.
	for i, v := range values {
		c := chartHue(a, i)
		y := heights[i]
		cumulative += v / peak
		next := start + int(math.Round(cumulative/sum*(end-start)))
		if i > 0 {
			a.line("slate", prev, heights[i-1]+2, prev, y-2)
		}
		chartSpan(a, c, prev, next, y, 2, v == 0)
		row := y / 20
		col := 0
		if i%2 != 0 && len(values) > 2 {
			col = 4
		}
		chartLegend(a, i, col, row, c)
		if col == 0 {
			a.line(c, 19, y, 21, y)
		} else {
			a.line(c, 79, y, 81, y)
		}
		if len(values) == 2 {
			cy := row*20 + 10
			a.ring("slate", 90, cy, 8)
			chartArc(a, c, cy, 0, v/peak/sum)
			a.text("white", 90, cy, chartPercent(v/peak/sum))
		}
		if len(values) == 3 {
			chartArc(a, c, 30, (cumulative-v/peak)/sum, cumulative/sum)
		}
		prev = next
	}
	if len(values) == 3 {
		a.text("white", 90, 30, "3 steps")
	}
	// Show a useful takeaway even when the largest segment is too narrow
	// for lettering. Ties are not arbitrarily ranked.
	if len(values) == 2 {
		a.text("slate", 30, 36, "Start")
		a.arrow("slate", 43, 36, 57, 36)
		a.text("slate", 70, 36, "Finish")
	} else {
		tag := a.nodes[first].Label
		suffix := "of total"
		tint := chartHue(a, first)
		if slices.Contains(values[first+1:], peak) {
			tag, suffix, tint = "Largest", "each", "white"
		}
		a.text(tint, 30, 36, tag)
		a.text("white", 50, 36, chartPercent(1/sum))
		a.text("slate", 70, 36, suffix)
	}
}

// All independent samples share the same zero line. A pair gets a wider
// horizontal scale and a bracket showing the absolute gap. Larger sets
// preserve input order in columns, with the name above and value below.
func compareArt(a *easelArt, values []float64, unit string) {
	if len(values) < 2 || len(values) > 4 || len(a.nodes) != len(values) {
		return
	}
	peak, low := slices.Max(values), slices.Min(values)
	if peak <= 0 {
		return
	}
	gapUnit := unit
	if unit == "%" {
		gapUnit = "pp"
	}
	if len(values) == 2 {
		const start, end = 22, 78
		for i, v := range values {
			c := chartHue(a, i)
			y := 10 + 20*i
			chartLegend(a, i, 0, i, c)
			hi := start + int(math.Round(v/peak*(end-start)))
			a.line("slate", start, y, end, y)
			for _, x := range []int{start, 36, 50, 64, end} {
				a.line("slate", x, y-1, x, y+1)
			}
			chartSpan(a, c, start, hi, y, 3, v == 0)
			a.line("white", start, y-4, start, y+4)
		}
		if lo := start + int(math.Round(low/peak*(end-start))); lo < end {
			a.path("violet", lo, 17, lo, 22, end, 22, end, 17)
		}
	} else {
		const bottom, top = 31, 9
		a.text("white", 10, 5, chartAmount(a, peak, unit))
		a.text("slate", 10, 35, chartAmount(a, 0, unit))
		a.line("slate", 10, top, 10, bottom)
		// Carry the two minor ticks through all the columns. Each dash
		// ends before a bezel and is covered by the actual measurement.
		for _, y := range []int{14, 26} {
			for i := range values {
				x := 30 + i*20
				for _, dx := range []int{-8, -4, 3, 7} {
					a.line("slate", x+dx, y, x+dx+1, y)
				}
			}
		}
		for _, y := range []int{top, 14, 26, bottom} {
			a.line("slate", 8, y, 12, y)
		}
		a.line("slate", 10, bottom, len(values)*20+18, bottom)
		for i, v := range values {
			c := chartHue(a, i)
			col := i + 1
			x := col*20 + 10
			a.place(i, col, 0)
			a.text("white", x, 4, a.nodes[i].Label)
			a.text(c, x, 36, a.caption(i))
			h := int(math.Round(v / peak * (bottom - top)))

			a.line("slate", x-3, top, x+3, top)
			switch {
			case v == 0:
				a.ring(c, x, bottom, 1)
			case h == 0:
				a.line(c, x-5, bottom, x+5, bottom)
			default:
				a.box(c, x-5, bottom-h, x+5, bottom)
			}
		}
	}
	if len(values) < 4 {
		a.text("slate", 90, 5, "Gap")
		a.text("white", 90, 14, chartAmount(a, peak-low, gapUnit))
		a.text("slate", 90, 25, "Min / max")
		a.text("white", 90, 34, chartPercent(low/peak))
	}
}
