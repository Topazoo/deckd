package render

import (
	"image"

	xdraw "golang.org/x/image/draw"

	"github.com/topazoo/deckd/internal/face"
)

// iconPicture draws a Tile key's picture where its icon would go: the frame on show, whole, scaled to fit the s x s
// square at x, y with its shape kept. A picture scaled up two times or more keeps its pixels square, so pixel art
// stays sharp; any other is smoothed. Nothing shows while it loads, and a red cross when it cannot be shown.
func (d *drawer) iconPicture(k face.Key, x, y, s float64) {
	var pic image.Image
	ready, why := false, ""
	if p := pictureSource.Load(); p != nil {
		pic, ready, why = (*p)(k)
	} else {
		why = "NO PICTURES HERE"
	}
	if !ready || pic == nil {
		if why != "" {
			d.c.icon("x-circle", x, y, s, tRedInk)
		}
		return
	}
	b := pic.Bounds()
	if b.Dx() <= 0 || b.Dy() <= 0 {
		return
	}
	scale := min(s/float64(b.Dx()), s/float64(b.Dy()))
	w, h := float64(b.Dx())*scale, float64(b.Dy())*scale
	x0, y0 := int(x+(s-w)/2+0.5), int(y+(s-h)/2+0.5)
	dst := image.Rect(x0, y0, x0+int(w+0.5), y0+int(h+0.5))
	var scaler xdraw.Scaler = xdraw.CatmullRom
	if scale >= 2 {
		scaler = xdraw.NearestNeighbor
	}
	scaler.Scale(d.c.img, dst, pic, b, xdraw.Over, nil)
}
