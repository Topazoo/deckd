package render

import (
	"image"
	"image/color"
)

// ExtensionIcon draws the deckd calls browser extension's icon, px pixels square: a microphone on the deck's amber
// key, drawn as the deck draws a key that waits on you, on transparent. From 128 px up the key keeps an eighth of the
// size clear around it (16 px at 128, as the Chrome Web Store asks of its icon); the toolbar's smaller icons keep a
// sixteenth, so the key fills as much of their few pixels as it can.
func ExtensionIcon(px int) *image.NRGBA {
	s := float64(px)
	m := s / 16
	if px >= 128 {
		m = s / 8
	}
	key := s - 2*m
	c := newCanvasSize(px, px)
	for y := 0; y < px; y++ { // the lit key's colours, top to bottom of the key
		t := min(max((float64(y)+0.5-m)/key, 0), 1)
		mix := func(a, b uint8) uint8 { return uint8(float64(a) + (float64(b)-float64(a))*t + 0.5) }
		c.fillRect(0, float64(y), s, 1, color.NRGBA{R: mix(litTop.R, litBottom.R), G: mix(litTop.G, litBottom.G), B: mix(litTop.B, litBottom.B), A: 0xff})
	}
	g := 0.6 * key
	c.icon("microphone", (s-g)/2, (s-g)/2, g, tInkDark)
	shape := newCanvasSize(px, px) // the key's outline in white on black: its red is how much of each pixel it covers
	var p path
	p.roundRect(m, m, key, key, 0.128*key, 0.128*key, false) // the deck key's corners: 18.5 px of 144
	shape.fill(&p, color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff})
	out := image.NewNRGBA(image.Rect(0, 0, px, px))
	for i := 0; i < px*px; i++ {
		copy(out.Pix[4*i:4*i+3], c.img.Pix[4*i:4*i+3])
		out.Pix[4*i+3] = shape.img.Pix[4*i]
	}
	return out
}
