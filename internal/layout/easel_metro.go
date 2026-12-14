package layout

// The top row is the through line. Stops are spaced by topology, independent
// of the changing readings, so revising a caption never moves a tap target.
func metroArt(a *easelArt, main int, branches []int) {
	cols := [6][5]int{
		2: {0, 4}, 3: {0, 2, 4}, 4: {0, 2, 3, 4}, 5: {0, 1, 2, 3, 4},
	}[main]
	var interchange, terminal [5]bool
	for i := range main {
		a.place(i, cols[i], 0)
	}

	// Send a fork one cell towards the outside of the map when possible.
	// Never move across a neighbour, even when branches arrive out of order.
	for j, src := range branches {
		col := cols[src]
		dst := col
		if col == 1 {
			dst = 0
		}
		if col == 3 {
			dst = 4
		}
		for _, other := range branches {
			if src != other && cols[other] == dst {
				dst = col
			}
		}
		interchange[src], terminal[dst] = true, true
		a.place(main+j, dst, 1)
	}

	// End caps and directional chevrons stay within one LCD. A long run
	// gets a repeated arrow motif in each intervening cell.
	for i := 1; i < main; i++ {
		color := a.tone(i, "cyan")
		if !a.lit(i-1, i) {
			color = "slate"
		} else if color == "red" {
			color = "amber"
		}
		from, to := cols[i-1]*20+10, cols[i]*20+10
		a.line(color, from, 10, to, 10)
		if to-from == 20 {
			a.path(color, to-8, 8, to-6, 10, to-8, 12)
		}
		for x := from + 20; x < to; x += 20 {
			for _, offset := range []int{-6, -1, 4} {
				a.path(color, x+offset, 8, x+offset+2, 10, x+offset, 12)
			}
		}
	}
	a.path(a.tone(0, "cyan"), 3, 8, 3, 12, 3, 10, 10, 10)
	a.path(a.tone(main-1, "cyan"), 97, 8, 97, 12, 97, 10, 90, 10)
	for j, src := range branches {
		i := main + j
		x, target := 20*cols[src]+10, 20*(*a.nodes[i].X)+10
		side, color := 1, "violet"
		if target < 50 {
			side, color = -1, "mint"
		}
		color = a.tone(i, color)
		station := color
		if !a.lit(src, i) {
			color = "slate"
		}
		if x != target {
			// Cross the bezel corner diagonally, keeping the bend off adjacent keys.
			a.path(color, x, 10, x+4*side, 10, x+9*side, 15, x+9*side, 19, x+15*side, 25, target, 25)
		} else if a.caption(src) == "" {
			a.path(color, x, 10, x+6*side, 16, x+6*side, 21, x+2*side, 25, x, 25)
			side = -side
		} else {
			a.path(color, x, 10, x+4*side, 10, x+9*side, 15, x+9*side, 21, x+5*side, 25, x, 25)
			side = -side
		}
		a.path(station, target, 25, target+6*side, 25, target+6*side, 23, target+6*side, 27)
		metroStation(a, i, target, 25, station, false)
	}
	for i := range main {
		metroStation(a, i, 20*cols[i]+10, 10, a.tone(i, "cyan"), interchange[i])
	}
	metroSkyline(a, terminal)
}

func metroStation(a *easelArt, i, x, y int, color string, transfer bool) {
	n := a.nodes[i]
	focus := color != "slate"
	alert := focus && (n.State == "blocked" || n.State == "warning")
	r := 2
	if transfer || alert || focus && n.State == "active" {
		r = 3
	}
	a.dot("black", x, y, r)
	a.ring(color, x, y, r)
	if r == 3 && focus {
		a.dot("white", x, y, 1)
	}
	if alert {
		a.ring(color, x, y, 4)
	}
	title, caption := a.tone(i, "white"), color
	if y == 10 {
		if alert && color == "red" {
			caption = "amber"
		}
		a.text(title, x, 3, n.Label)
		a.text(caption, x, 17, a.caption(i))
	} else if s := a.caption(i); s != "" {
		a.text(title, x, 31, n.Label)
		a.text(caption, x, 37, s)
	} else {
		a.text(color, x, 34, n.Label)
	}
}

// A single low-contrast city silhouette fills unused stretches below the
// tracks. Keep each segment independent so a branch can replace any district.
func metroSkyline(a *easelArt, terminal [5]bool) {
	roofs := [5][]int{
		{2, 35, 2, 32, 5, 32, 5, 34, 8, 34, 8, 29, 11, 26, 14, 26, 14, 32, 17, 32, 17, 35},
		{2, 35, 2, 31, 5, 31, 5, 33, 8, 33, 8, 28, 12, 24, 12, 32, 15, 32, 15, 29, 18, 29, 18, 35},
		{2, 35, 2, 31, 5, 31, 5, 33, 7, 33, 7, 27, 9, 27, 9, 24, 11, 24, 11, 27, 13, 27, 13, 33, 15, 33, 15, 30, 18, 30, 18, 35},
		{2, 35, 2, 28, 5, 28, 5, 32, 7, 32, 7, 26, 10, 26, 12, 28, 12, 34, 14, 34, 14, 31, 17, 31, 17, 35},
		{2, 35, 2, 30, 5, 30, 5, 33, 7, 33, 7, 27, 11, 27, 11, 31, 14, 31, 14, 33, 17, 33, 17, 35},
	}
	lights := [5][]int{
		{10, 31, 10, 30, 12, 28}, {10, 29, 10, 33}, {10, 28, 10, 34}, {9, 28, 10, 29, 10, 32}, {9, 29, 9, 33},
	}
	// Two sentinel cells terminate the track at both physical edges.
	edges := [7]bool{true, false, false, false, false, false, true}
	copy(edges[1:6], terminal[:])
	for col := 0; col < 5; col++ {
		if terminal[col] {
			continue
		}
		x := col * 20
		left, right := x, x+20
		if edges[col] {
			left = x + 1
		}
		if edges[col+2] {
			right = x + 19
		}
		for _, path := range [][]int{roofs[col], lights[col]} {
			for i := 0; i < len(path); i += 2 {
				path[i] += x
			}
		}
		roof := append([]int{left, 35}, roofs[col]...)
		a.path("slate", append(roof, right, 35)...)
		a.path("blue", lights[col]...)
		if col == 2 {
			a.line("blue", x+10, 22, x+10, 24)
		}
		a.line("slate", left, 38, right, 38)
	}
}
