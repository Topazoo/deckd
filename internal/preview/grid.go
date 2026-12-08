// Package preview draws the deck without a Stream Deck: the keys composed into one picture, as the device shows them.
package preview

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"

	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/render"
)

// Layout of the picture: key size, the gap between keys, the margin around them.
const (
	Key    = 144
	Gap    = 18
	Margin = 28
)

var bg = color.NRGBA{0x1c, 0x1d, 0x20, 0xff}

// Grid draws faces (row by row) into one picture with cols columns.
func Grid(faces []face.Key, cols int) (*image.RGBA, []face.Overflow) {
	var all []face.Overflow
	imgs := make([]image.Image, len(faces))
	for i, f := range faces {
		b, of := render.Draw(f)
		all = append(all, of...)
		if k, err := png.Decode(bytes.NewReader(b)); err == nil {
			imgs[i] = k
		}
	}
	return Compose(imgs, cols), all
}

// Compose lays key pictures (row by row, nil for a key with none) into one picture with cols columns, each with the
// rounded corners the device's bezel gives it.
func Compose(keys []image.Image, cols int) *image.RGBA {
	rows := (len(keys) + cols - 1) / cols
	w := 2*Margin + cols*Key + (cols-1)*Gap
	h := 2*Margin + rows*Key + (rows-1)*Gap
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), &image.Uniform{bg}, image.Point{}, draw.Src)
	for i, k := range keys {
		x := Margin + (i%cols)*(Key+Gap)
		y := Margin + (i/cols)*(Key+Gap)
		if k == nil {
			k = image.NewRGBA(image.Rect(0, 0, Key, Key)) // an unlit key: black
		}
		b := k.Bounds()
		for py := 0; py < Key; py++ {
			for px := 0; px < Key; px++ {
				cov := cornerCover(float64(px)+0.5, float64(py)+0.5, Key, Radius)
				if cov <= 0 {
					continue
				}
				r, g, bl, _ := k.At(b.Min.X+px*b.Dx()/Key, b.Min.Y+py*b.Dy()/Key).RGBA()
				mix := func(c uint32, back uint8) uint8 { return uint8(float64(c>>8)*cov + float64(back)*(1-cov) + 0.5) }
				img.Set(x+px, y+py, color.NRGBA{mix(r, bg.R), mix(g, bg.G), mix(bl, bg.B), 0xff})
			}
		}
	}
	return img
}

// Radius is the corner radius the device's bezel gives each key, in key pixels.
const Radius = 18.0

// cornerCover is how much of a pixel at (x, y) lies inside a size x size square with corners of radius r.
func cornerCover(x, y, size, r float64) float64 {
	cx, cy := math.Min(math.Max(x, r), size-r), math.Min(math.Max(y, r), size-r)
	d := math.Hypot(x-cx, y-cy)
	return math.Max(0, math.Min(1, r-d+0.5))
}

// PNG encodes a picture.
func PNG(img image.Image) []byte {
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}
