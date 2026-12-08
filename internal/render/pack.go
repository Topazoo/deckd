package render

// Pack fits words, in order, into at most 2 lines at the largest size that holds all of them, dropping trailing
// words until it fits: pack() in ui/label.mjs, with the same results. Words are joined with one space, so an empty
// word leaves a double space, as in the JS. used is how many words went in; ok is false when not even the first
// word fits alone at any size.
func Pack(words []string, sizes []float64, weight int, maxWidth float64) (lines []string, size float64, used int, ok bool) {
	for n := len(words); n >= 1; n-- {
		take := words[:n]
		for _, sz := range sizes {
			var ls []string
			cur := ""
			fits := true
			for _, w := range take {
				cand := w
				if cur != "" {
					cand = cur + " " + w
				}
				if Advance(cand, sz, weight) <= maxWidth {
					cur = cand
				} else {
					if cur != "" {
						ls = append(ls, cur)
					}
					cur = w
					if Advance(w, sz, weight) > maxWidth {
						fits = false
						break
					}
				}
				if len(ls) > 2 { // three lines started: this size cannot work (the JS reaches the same answer later)
					fits = false
					break
				}
			}
			if cur != "" {
				ls = append(ls, cur)
			}
			if fits && len(ls) <= 2 {
				return ls, sz, n, true
			}
		}
	}
	return nil, 0, 0, false
}
