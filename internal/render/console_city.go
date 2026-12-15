package render

import (
	"image"
	"image/draw"
	"math"
	"sync"

	"github.com/topazoo/deckd/internal/face"
	xdraw "golang.org/x/image/draw"
)

var horizons sync.Map

// Precompose each of the four generated harbour panoramas once. Physical
// gaps between the adjacent keys hide part of the scene.
func horizon(name string, rows int) *image.NRGBA {
	key := struct {
		name string
		rows int
	}{name, rows}
	if im, ok := horizons.Load(key); ok {
		return im.(*image.NRGBA)
	}
	sky := themeImage("scenes/" + name)
	if sky == nil {
		sky = cityStrip(name)
	}
	const w = 5*144 + 4*18
	h := rows*162 - 18
	im := image.NewNRGBA(image.Rect(0, 0, w, h))
	// Extend the sky up and the harbour reflection down. Preserve the
	// illustration's aspect ratio, including the distant cranes.
	const strip = 65
	y := 71
	if rows == 3 {
		y = h / 2
	}
	xdraw.CatmullRom.Scale(im, image.Rect(0, y, w, y+strip), sky, sky.Bounds(), draw.Src, nil)
	for x := range w {
		for j := range h {
			if j >= y && j < y+strip {
				continue
			}
			if j < y {
				mix := math.Pow(float64(j)/float64(y), 1.8)
				im.SetNRGBA(x, j, consoleMix(hex(0x080925), im.NRGBAAt(x, y), mix))
				continue
			}
			delta := j - y - strip
			dx := int(3*math.Sin(float64(j)*.9) + 6*math.Sin(float64(j)*2.35))
			sample := im.NRGBAAt(min(w-1, max(0, x+dx)), y+strip-1-min(strip-1, delta/3))
			im.SetNRGBA(x, j, consoleMix(hex(0x050b18), sample, .58*math.Exp(-float64(delta)/52)))
		}
	}
	actual, _ := horizons.LoadOrStore(key, im)
	return actual.(*image.NRGBA)
}
func (d *drawer) skyline(k face.Key) {
	if k.Icon == "scenery" && k.Row > 0 {
		top, bottom := hex(0x06091b), hex(0x0d1932)
		if k.Row == 1 {
			top, bottom = bottom, hex(0x162441)
		}
		d.gradient(top, bottom)
		for j := range 22 {
			x := (j*83 + 17*k.Col + 13*k.Row) % 144
			y := (j*j*23 + j*17 + 41*k.Col + j*k.Col*11 + 35*k.Row) % 144
			d.disc(float64(x), float64(y), float64(6+j%10)*.1, consoleMix(top, dusk, float64(3+j%5)*.1))
		}
		return
	}
	rows := max(2, min(k.Tall, 3))
	if k.Col < 0 || k.Col >= 5 || k.Row < 0 || k.Row >= rows {
		return
	}
	im := horizon(k.Head, rows)
	if im == nil {
		return
	}
	dx, dy := k.Col*162, k.Row*162
	if k.Tall == 1 {
		dy = 32
	}
	draw.Draw(d.c.img, d.c.img.Bounds(), im, image.Pt(dx, dy), draw.Src)
	// Still sky and harbour in the corners are part of the same mural.
	if k.Tall == 3 && k.Row == 2 {
		// Stretch the shallow reflections all the way to the bottom.
		for y := range 144 {
			line := im.PixOffset(dx, 310+y*3/5)
			row := d.c.img.Pix[y*d.c.img.Stride : y*d.c.img.Stride+144*4]
			for i := 0; i < 144*4; i += 4 {
				for c := 0; c < 3; c++ {
					row[i+c] = byte(min(255, int(im.Pix[line+i+c])*2))
				}
				row[i+3] = 255
			}
		}
	}
	if k.Icon == "scenery" {
		d.c.scale(.83)
		return
	}
	if k.Row == 0 {
		for j := range 14 {
			x := (23*j*j + j*71 + 31*k.Col) % 144
			y := (j*j*17 + j*29 + 19*k.Col + j*k.Col*41) % (63 - dy)
			d.disc(float64(x), float64(y), 1.2+.5*math.Sin(float64(j)+k.Phase*2), dusk)
		}
		x := math.Mod(k.Phase*68, 842) - float64(dx)
		y := 51 - float64(dy) + math.Sin(k.Phase)*6
		if k.Anim != "" && x >= 0 && x <= 188 {
			for i := range 5 {
				d.c.fillRect(x-float64(i*8), y, 6, 2, consoleMix(ice, hex(0x0a122f), .17*float64(i)))
			}
			d.disc(x+3, y+1, 2.6, paper)
		}
	}
	if k.Pressed {
		d.c.scale(.65)
	}
	if k.Name != "" {
		d.label(k.Name, 72, 134, 132, 25, 22, 700, paper, true)
	}
}

// A crop from each actual panorama acts as a swatch. The active swatch
// carries a highlighted underline, leaving all five labels in the same place.
func (d *drawer) skyChoice(k face.Key) {
	im := horizon(k.Head, 2)
	if im == nil {
		return
	}
	col := []int{2, 3, 2, 0, 4}[min(max(k.Col, 0), 4)]
	draw.Draw(d.c.img, image.Rect(0, 0, 144, 81), im, image.Pt(col*162, 58), draw.Src)
	c := paper
	if k.State == "Selected" {
		d.plate(34, 83, 76, 5, 2.5, ice)
		c = ice
	}
	d.label(k.Name, 72, 126, 130, 32, 22, 700, c, true)
}
