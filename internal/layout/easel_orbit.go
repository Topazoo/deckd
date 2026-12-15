package layout

// Portrait and caption share a column. Keep both lines well inside one LCD.
// The dot belongs to the illustrated key, never a wire or a decorative star.
func artLegend(a *easelArt, i, x, y int, tint string) {
	if caption := a.caption(i); caption != "" {
		a.text("white", x, y-4, a.nodes[i].Label)
		a.text(tint, x, y+4, caption)
	} else {
		a.text(tint, x, y, a.nodes[i].Label)
	}
}

// One unbroken spoke per satellite. The lower orbit passes under the nearer
// satellites so adding a node never makes it look like an intermediate hop.
func orbitArt(a *easelArt) {
	hub := a.tone(0, "amber")
	a.place(0, 2, 0)
	a.ring(hub, 50, 10, 8)
	a.glyph(0, 50, 10, hub)
	artLegend(a, 0, 50, 30, hub)
	for side, dir := range []int{-1, 1} {
		x := func(d int) int { return 50 + dir*d }
		outer, inner := 1+side, 3+side
		satellite := a.tone(outer, []string{"cyan", "violet"}[side])
		a.place(outer, x(40)/20, 1)
		a.ring("slate", x(40), 30, 8)
		a.glyph(outer, x(40), 30, satellite)
		artLegend(a, outer, x(40), 10, satellite)
		a.path(satellite, x(6), 16, x(13), 18, x(20), 19, x(25), 21, x(29), 23, x(33), 26)
		a.dot(satellite, x(26), 22, 1)
		a.line(satellite, x(46), 22, x(48), 24)
		a.line(satellite, x(46), 38, x(48), 36)
		a.path("blue", x(6), 2, x(9), 5, x(10), 9)
		if inner < len(a.nodes) {
			c := a.tone(inner, []string{"violet", "cyan"}[side])
			a.place(inner, x(20)/20, 0)
			a.ring("slate", x(20), 9, 7)
			a.line(c, x(8), 10, x(13), 9)
			a.glyph(inner, x(20), 9, c)
			artLegend(a, inner, x(20), 30, c)
		} else {
			// A pair of off-axis radar arcs fill the unused inner orbit.
			a.path("blue", x(6), 2, x(14), 3, x(22), 6, x(28), 11, x(29), 16)
			a.path("slate", x(10), 7, x(16), 8, x(21), 10, x(25), 14)
			a.dot("cyan", x(22), 6, 1)
			a.path("blue", x(32), 33, x(27), 35, x(20), 37, x(12), 38)
			a.path("slate", x(29), 29, x(23), 32, x(16), 33)
			a.dot("cyan", x(23), 36, 1)
		}
	}
}

// The expression follows the subject state. Eyes, antenna lights and
// captions all sit clear of the seams between displays.
func spotlightArt(a *easelArt) {
	color := a.tone(0, "cyan")
	state := a.nodes[0].State
	// With a single supporting fact the subject gets the left pedestal.
	// With two, its name and value occupy the chest of the portrait.
	for side, col := range []int{0, 4} {
		i := side + len(a.nodes) - 2
		c := a.tone(i, []string{"amber", "mint"}[side])
		if i == 0 {
			c = color
		}
		x := col*20 + 10
		a.place(i, col, 0)
		a.glyph(i, x, 10, c)
		a.path(c, x-8, 7, x-8, 4, x-5, 2, x-2, 2)
		a.path(c, x+8, 13, x+8, 16, x+5, 18, x+2, 18)
		artLegend(a, i, x, 30, c)
	}
	if len(a.nodes) == 3 {
		a.place(0, 2, 1)
		artLegend(a, 0, 50, 30, color)
	} else {
		a.path(color, 41, 30, 45, 30, 47, 26, 49, 34, 52, 25, 54, 30, 59, 30)
	}
	// Head, smoked visor, and chin.
	a.path(color, 26, 14, 26, 9, 31, 4, 69, 4, 74, 9, 74, 18, 69, 23, 60, 23, 57, 20, 43, 20, 40, 23, 31, 23, 26, 18, 26, 14)
	a.path("blue", 30, 14, 30, 10, 33, 7, 67, 7, 70, 10, 70, 14, 67, 17, 33, 17, 30, 14)
	for _, dir := range []int{-1, 1} {
		x := func(d int) int { return 50 + dir*d }
		a.path("violet", x(21), 6, x(21), 3, x(19), 1, x(16), 1)
		a.dot("amber", x(16), 1, 1)
		a.rect("violet", min(x(29), x(26)), 11, max(x(29), x(26)), 17)
		a.line("orange", x(17), 19, x(14), 19)
		switch state {
		case "done":
			a.path(color, x(12), 13, x(14), 11, x(16), 11, x(18), 13)
		case "warning":
			a.line(color, x(13), 9, x(17), 11)
			a.dot(color, x(15), 14, 1)
		case "blocked":
			a.path(color, x(12), 10, x(17), 14)
			a.path(color, x(12), 14, x(17), 10)
		default:
			a.box(color, min(x(16), x(13)), 10, max(x(16), x(13)), 14)
		}
		// Shoulder plates and hollow chevrons follow the neck line.
		a.line("blue", x(14), 23, x(14), 26)
		a.path(color, x(29), 38, x(29), 32, x(24), 27, x(19), 26, x(14), 29, x(11), 29)
		a.path("violet", x(24), 38, x(24), 34, x(21), 31, x(16), 34, x(11), 34)
		a.line("blue", x(19), 37, x(15), 37)
	}
	switch state {
	case "done":
		a.path("white", 44, 10, 47, 14, 53, 14, 56, 10)
	case "blocked", "warning":
		a.path("white", 46, 14, 48, 12, 52, 12, 54, 14)
	default:
		a.path("white", 46, 12, 48, 14, 52, 14, 54, 12)
	}
}
