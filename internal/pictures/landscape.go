package pictures

import (
	"image"
	"math"
)

func fitFrame(src, dst image.Point) image.Rectangle {
	scale := math.Min(float64(dst.X)/float64(src.X), float64(dst.Y)/float64(src.Y))
	w, h := max(1, int(math.Round(float64(src.X)*scale))), max(1, int(math.Round(float64(src.Y)*scale)))
	x, y := (dst.X-w)/2, (dst.Y-h)/2
	return image.Rect(x, y, x+w, y+h)
}

// fillLandscape leaves the fitted picture, including its transparency, alone.
// Extend the colors of its two halves into the unused space and fade towards
// the bezel. One composited frame is shared by all ten or fifteen keys.
func fillLandscape(dst *image.RGBA, at image.Rectangle) {
	if at == dst.Bounds() {
		return
	}
	vertical := at.Dy() == dst.Bounds().Dy()
	// Work from the outer edge towards the picture. Transposing the axes
	// handles letterboxing above and below a very wide picture.
	width, height, lo, hi := dst.Bounds().Dx(), dst.Bounds().Dy(), at.Min.X, at.Max.X
	across, along := 4, dst.Stride
	if !vertical {
		width, height, lo, hi = height, width, at.Min.Y, at.Max.Y
		across, along = along, across
	}
	for side, n := range []int{lo, width - hi} {
		if n == 0 {
			continue
		}
		// Eight soft color stops, each averaging an 8 by 8 grid from the
		// corresponding part of the frame. Sampling cost is fixed for any GIF.
		const stops = 8
		var ramp [stops][3]int
		for i := range stops {
			for x := range 8 {
				u := lo + (side*16+x*2+1)*(hi-lo)/32
				for y := range 8 {
					v := (i*16 + y*2 + 1) * height / (stops * 16)
					pix := dst.Pix[u*across+v*along:]
					for ch := range 3 {
						ramp[i][ch] += int(pix[ch])
					}
				}
			}
		}

		// Interpolate once per line. Integer steps keep the inner loop cheap
		// even on a 60 Hz animation with wide side margins.
		start, step := 0, across
		if side == 1 {
			start, step = (width-1)*across, -across
		}
		for y := range height {
			at := y * (stops - 1) * 256 / (height - 1)
			i := min(at>>8, stops-2)
			frac := at - i*256
			var delta [3]int
			for ch, floor := range [...]int{4, 12, 18} {
				a, b := ramp[i][ch], ramp[i+1][ch]
				// The tint is 40 percent of the sampled mean, plus a subtle blue
				// gradient so even very dark images leave a visible margin.
				delta[ch] = ((a*(256-frac)+b*frac)/160 + floor*256) / n
			}
			r, g, b := 5*256, 10*256, 22*256
			off := start + y*along
			for range n {
				r += delta[0]
				g += delta[1]
				b += delta[2]
				p := dst.Pix[off : off+3]
				p[0], p[1], p[2] = byte((r>>8)&255), byte((g>>8)&255), byte((b>>8)&255)
				off += step
			}
		}
	}
}
