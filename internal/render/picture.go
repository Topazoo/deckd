package render

import (
	"image"
	"image/draw"
	"strings"
	"sync/atomic"

	"github.com/topazoo/deckd/internal/face"
)

// PictureSource gives a Picture key its keySize x keySize part of its image, at the key's place in its block and at
// the key's Phase (seconds into the image's animation). ready is false while the image is still on its way, and why
// says why it cannot be shown at all ("" when it is only loading).
type PictureSource func(k face.Key) (part image.Image, ready bool, why string)

var pictureSource atomic.Pointer[PictureSource]

// SetPictures sets where Picture keys get their images from (the gallery's, in deckd); nil for none.
func SetPictures(p PictureSource) {
	if p == nil {
		pictureSource.Store(nil)
		return
	}
	pictureSource.Store(&p)
}

// picture draws a Picture key: its part of the image, or, on the key in the middle of the block, LOADING or why the
// image cannot be shown; the other keys of the block stay black meanwhile.
func (d *drawer) picture(k face.Key) {
	d.c.fillRect(0, 0, keySize, keySize, colBlack)
	var part image.Image
	ready, why := false, ""
	if p := pictureSource.Load(); p != nil {
		part, ready, why = (*p)(k)
	} else {
		why = "NO PICTURES HERE"
	}
	if ready && part != nil {
		draw.Draw(d.c.img, d.c.img.Bounds(), part, part.Bounds().Min, draw.Src)
		return
	}
	if wide, tall := blockOfKey(k); k.Col != wide/2 || k.Row != tall/2 { // the middle key speaks for the block
		return
	}
	if why == "" {
		d.center("LOADING", 80, 20, colInk2, fontLabel, wordsW, "picture")
		return
	}
	d.center("CAN'T SHOW IT", 66, 20, tRedInk, fontLabel, wordsW, "picture")
	d.center(strings.ToUpper(why), 92, 15, colInk2, fontLabel, wordsW, "picture why")
}

// blockOfKey is the block of keys a Picture key's image stands across: Wide x Tall when it has them, else the
// gallery's Span square (pictures.BlockOf, which render does not import).
func blockOfKey(k face.Key) (wide, tall int) {
	if k.Wide > 0 || k.Tall > 0 {
		return max(k.Wide, 1), max(k.Tall, 1)
	}
	return max(k.Span, 1), max(k.Span, 1)
}
