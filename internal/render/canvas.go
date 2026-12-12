package render

import (
	"image"
	"image/color"
	"math"

	"golang.org/x/image/vector"
)

const keySize = 144

// path is a vector outline in key pixels (y down), filled with the non-zero rule like an SVG path.
type path struct {
	ops []pathOp
}

type pathOp struct {
	op byte // 'M', 'L', 'Q', 'C', 'Z'
	p  [3][2]float64
}

func (p *path) moveTo(x, y float64) { p.ops = append(p.ops, pathOp{op: 'M', p: [3][2]float64{{x, y}}}) }
func (p *path) lineTo(x, y float64) { p.ops = append(p.ops, pathOp{op: 'L', p: [3][2]float64{{x, y}}}) }
func (p *path) close()              { p.ops = append(p.ops, pathOp{op: 'Z'}) }
func (p *path) quadTo(x1, y1, x, y float64) {
	p.ops = append(p.ops, pathOp{op: 'Q', p: [3][2]float64{{x1, y1}, {x, y}}})
}
func (p *path) cubeTo(x1, y1, x2, y2, x, y float64) {
	p.ops = append(p.ops, pathOp{op: 'C', p: [3][2]float64{{x1, y1}, {x2, y2}, {x, y}}})
}

// kappa places cubic control points for a quarter circle.
const kappa = 0.5522847498307936

// rect adds a rectangle, clockwise on screen.
func (p *path) rect(x, y, w, h float64) {
	p.moveTo(x, y)
	p.lineTo(x+w, y)
	p.lineTo(x+w, y+h)
	p.lineTo(x, y+h)
	p.close()
}

// roundRect adds a rounded rectangle with the SVG corner rules: rx and ry are clamped to half the width and height.
// reverse draws it counter-clockwise, to cut a hole in a shape drawn clockwise.
func (p *path) roundRect(x, y, w, h, rx, ry float64, reverse bool) {
	rx = math.Max(0, math.Min(rx, w/2))
	ry = math.Max(0, math.Min(ry, h/2))
	kx, ky := rx*kappa, ry*kappa
	if !reverse {
		p.moveTo(x+rx, y)
		p.lineTo(x+w-rx, y)
		p.cubeTo(x+w-rx+kx, y, x+w, y+ry-ky, x+w, y+ry)
		p.lineTo(x+w, y+h-ry)
		p.cubeTo(x+w, y+h-ry+ky, x+w-rx+kx, y+h, x+w-rx, y+h)
		p.lineTo(x+rx, y+h)
		p.cubeTo(x+rx-kx, y+h, x, y+h-ry+ky, x, y+h-ry)
		p.lineTo(x, y+ry)
		p.cubeTo(x, y+ry-ky, x+rx-kx, y, x+rx, y)
	} else {
		p.moveTo(x+rx, y)
		p.cubeTo(x+rx-kx, y, x, y+ry-ky, x, y+ry)
		p.lineTo(x, y+h-ry)
		p.cubeTo(x, y+h-ry+ky, x+rx-kx, y+h, x+rx, y+h)
		p.lineTo(x+w-rx, y+h)
		p.cubeTo(x+w-rx+kx, y+h, x+w, y+h-ry+ky, x+w, y+h-ry)
		p.lineTo(x+w, y+ry)
		p.cubeTo(x+w, y+ry-ky, x+w-rx+kx, y, x+w-rx, y)
	}
	p.close()
}

// circle adds a circle; reverse draws it counter-clockwise.
func (p *path) circle(cx, cy, r float64, reverse bool) {
	k := r * kappa
	p.moveTo(cx+r, cy)
	if !reverse {
		p.cubeTo(cx+r, cy+k, cx+k, cy+r, cx, cy+r)
		p.cubeTo(cx-k, cy+r, cx-r, cy+k, cx-r, cy)
		p.cubeTo(cx-r, cy-k, cx-k, cy-r, cx, cy-r)
		p.cubeTo(cx+k, cy-r, cx+r, cy-k, cx+r, cy)
	} else {
		p.cubeTo(cx+r, cy-k, cx+k, cy-r, cx, cy-r)
		p.cubeTo(cx-k, cy-r, cx-r, cy-k, cx-r, cy)
		p.cubeTo(cx-r, cy+k, cx-k, cy+r, cx, cy+r)
		p.cubeTo(cx+k, cy+r, cx+r, cy+k, cx+r, cy)
	}
	p.close()
}

// npts is the number of points an operation carries.
func npts(op byte) int {
	switch op {
	case 'M', 'L':
		return 1
	case 'Q':
		return 2
	case 'C':
		return 3
	}
	return 0
}

// canvas is a picture being drawn on black: a key face of 144 x 144 pixels, or a test's contact sheet.
type canvas struct {
	img     *image.RGBA
	z       vector.Rasterizer
	w, h    int
	missing []rune // characters drawn text had no glyph for (left out)
}

func newCanvas() *canvas { return newCanvasSize(keySize, keySize) }

func newCanvasSize(w, h int) *canvas {
	c := &canvas{img: image.NewRGBA(image.Rect(0, 0, w, h)), w: w, h: h}
	for i := 3; i < len(c.img.Pix); i += 4 {
		c.img.Pix[i] = 0xff
	}
	return c
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

// fill paints a path in a colour. Only the pixels under the path's bounding box are touched.
func (c *canvas) fill(p *path, col color.NRGBA) {
	if len(p.ops) == 0 || col.A == 0 {
		return
	}
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for _, o := range p.ops {
		for i := 0; i < npts(o.op); i++ {
			x, y := o.p[i][0], o.p[i][1]
			if !finite(x) || !finite(y) {
				return
			}
			minX, maxX = math.Min(minX, x), math.Max(maxX, x)
			minY, maxY = math.Min(minY, y), math.Max(maxY, y)
		}
	}
	x0 := int(math.Max(0, math.Floor(minX)))
	y0 := int(math.Max(0, math.Floor(minY)))
	x1 := int(math.Min(float64(c.w), math.Ceil(maxX)+1))
	y1 := int(math.Min(float64(c.h), math.Ceil(maxY)+1))
	if x0 >= x1 || y0 >= y1 {
		return
	}
	ox, oy := float64(x0), float64(y0)
	c.z.Reset(x1-x0, y1-y0)
	var startX, startY, penX, penY float64
	open := false
	closeSub := func() {
		if open {
			c.z.LineTo(float32(startX-ox), float32(startY-oy))
			open = false
		}
	}
	for _, o := range p.ops {
		switch o.op {
		case 'M':
			closeSub()
			startX, startY = o.p[0][0], o.p[0][1]
			penX, penY = startX, startY
			c.z.MoveTo(float32(startX-ox), float32(startY-oy))
			open = true
		case 'L':
			penX, penY = o.p[0][0], o.p[0][1]
			c.z.LineTo(float32(penX-ox), float32(penY-oy))
		case 'Q':
			flattenQuad(&c.z, penX, penY, o.p[0][0], o.p[0][1], o.p[1][0], o.p[1][1], ox, oy)
			penX, penY = o.p[1][0], o.p[1][1]
		case 'C':
			flattenCube(&c.z, penX, penY, o.p[0][0], o.p[0][1], o.p[1][0], o.p[1][1], o.p[2][0], o.p[2][1], ox, oy)
			penX, penY = o.p[2][0], o.p[2][1]
		case 'Z':
			closeSub()
			penX, penY = startX, startY
		}
	}
	closeSub()
	c.z.Draw(c.img, image.Rect(x0, y0, x1, y1), image.NewUniform(col), image.Point{})
}

// Curves are cut into straight pieces no further than flatTol pixels from the true curve.
const flatTol = 0.03

func flattenQuad(z *vector.Rasterizer, x0, y0, x1, y1, x2, y2, ox, oy float64) {
	dev := math.Hypot(x0-2*x1+x2, y0-2*y1+y2)
	n := int(math.Ceil(math.Sqrt(dev / (4 * flatTol))))
	if n < 1 {
		n = 1
	}
	if n > 64 {
		n = 64
	}
	for i := 1; i <= n; i++ {
		t := float64(i) / float64(n)
		u := 1 - t
		x := u*u*x0 + 2*u*t*x1 + t*t*x2
		y := u*u*y0 + 2*u*t*y1 + t*t*y2
		if i == n {
			x, y = x2, y2
		}
		z.LineTo(float32(x-ox), float32(y-oy))
	}
}

func flattenCube(z *vector.Rasterizer, x0, y0, x1, y1, x2, y2, x3, y3, ox, oy float64) {
	dev := math.Max(math.Hypot(x0-2*x1+x2, y0-2*y1+y2), math.Hypot(x1-2*x2+x3, y1-2*y2+y3))
	n := int(math.Ceil(math.Sqrt(0.75 * dev / flatTol)))
	if n < 1 {
		n = 1
	}
	if n > 96 {
		n = 96
	}
	for i := 1; i <= n; i++ {
		t := float64(i) / float64(n)
		u := 1 - t
		x := u*u*u*x0 + 3*u*u*t*x1 + 3*u*t*t*x2 + t*t*t*x3
		y := u*u*u*y0 + 3*u*u*t*y1 + 3*u*t*t*y2 + t*t*t*y3
		if i == n {
			x, y = x3, y3
		}
		z.LineTo(float32(x-ox), float32(y-oy))
	}
}

// fillRect paints an axis-aligned rectangle.
func (c *canvas) fillRect(x, y, w, h float64, col color.NRGBA) {
	if col.A == 0xff && whole(x) && whole(y) && whole(w) && whole(h) {
		c.solidRect(int(x), int(y), int(x+w), int(y+h), col)
		return
	}
	var p path
	p.rect(x, y, w, h)
	c.fill(&p, col)
}

// whole reports whether v is a whole number of pixels.
func whole(v float64) bool { return finite(v) && v == math.Trunc(v) }

// solidRect sets the pixels from x0,y0 up to x1,y1, clipped to the canvas, to an opaque colour. A rectangle on whole
// pixels covers each pixel whole or not at all, so this is what the rasterizer paints, without its cost: the blocks
// of a levels key at 120 frames a second were a third of deckd's drawing time (review of 2026-12-12).
func (c *canvas) solidRect(x0, y0, x1, y1 int, col color.NRGBA) {
	x0, y0, x1, y1 = max(x0, 0), max(y0, 0), min(x1, c.w), min(y1, c.h)
	if x0 >= x1 || y0 >= y1 {
		return
	}
	st := c.img.Stride
	row := c.img.Pix[y0*st+x0*4 : y0*st+x1*4]
	for i := 0; i < len(row); i += 4 {
		row[i], row[i+1], row[i+2], row[i+3] = col.R, col.G, col.B, 0xff
	}
	for y := y0 + 1; y < y1; y++ {
		copy(c.img.Pix[y*st+x0*4:y*st+x1*4], row)
	}
}

// strokeLines paints round-capped, round-joined polylines of the given width, the way an SVG stroke with
// stroke-linecap and stroke-linejoin round covers them. Coverage is measured by distance to the lines, sampled
// 16 x 16 times per pixel along the edge.
func (c *canvas) strokeLines(lines [][][2]float64, width float64, col color.NRGBA) {
	hw := width / 2
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	var segs [][4]float64
	for _, l := range lines {
		for i, pt := range l {
			if !finite(pt[0]) || !finite(pt[1]) {
				return
			}
			minX, maxX = math.Min(minX, pt[0]), math.Max(maxX, pt[0])
			minY, maxY = math.Min(minY, pt[1]), math.Max(maxY, pt[1])
			if i > 0 {
				segs = append(segs, [4]float64{l[i-1][0], l[i-1][1], pt[0], pt[1]})
			} else if len(l) == 1 {
				segs = append(segs, [4]float64{pt[0], pt[1], pt[0], pt[1]})
			}
		}
	}
	if len(segs) == 0 {
		return
	}
	x0 := int(math.Max(0, math.Floor(minX-hw-1)))
	y0 := int(math.Max(0, math.Floor(minY-hw-1)))
	x1 := int(math.Min(float64(c.w), math.Ceil(maxX+hw+1)))
	y1 := int(math.Min(float64(c.h), math.Ceil(maxY+hw+1)))
	dist := func(px, py float64) float64 {
		best := math.Inf(1)
		for _, s := range segs {
			dx, dy := s[2]-s[0], s[3]-s[1]
			t := 0.0
			if l2 := dx*dx + dy*dy; l2 > 0 {
				t = math.Max(0, math.Min(1, ((px-s[0])*dx+(py-s[1])*dy)/l2))
			}
			ex, ey := s[0]+t*dx-px, s[1]+t*dy-py
			if d := math.Hypot(ex, ey); d < best {
				best = d
			}
		}
		return best
	}
	const ss = 16
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			d := dist(float64(x)+0.5, float64(y)+0.5)
			var cov float64
			switch {
			case d <= hw-0.7072:
				cov = 1
			case d >= hw+0.7072:
				continue
			default:
				in := 0
				for sy := 0; sy < ss; sy++ {
					for sx := 0; sx < ss; sx++ {
						if dist(float64(x)+(float64(sx)+0.5)/ss, float64(y)+(float64(sy)+0.5)/ss) <= hw {
							in++
						}
					}
				}
				cov = float64(in) / (ss * ss)
			}
			c.blend(x, y, col, cov)
		}
	}
}

// blend paints one pixel with a colour at a coverage from 0 to 1 (source over).
func (c *canvas) blend(x, y int, col color.NRGBA, cov float64) {
	if cov <= 0 || x < 0 || y < 0 || x >= c.w || y >= c.h {
		return
	}
	a := cov * float64(col.A) / 255
	i := c.img.PixOffset(x, y)
	px := c.img.Pix[i : i+4 : i+4]
	px[0] = uint8(math.Round(float64(col.R)*a + float64(px[0])*(1-a)))
	px[1] = uint8(math.Round(float64(col.G)*a + float64(px[1])*(1-a)))
	px[2] = uint8(math.Round(float64(col.B)*a + float64(px[2])*(1-a)))
	px[3] = uint8(math.Round(255*a + float64(px[3])*(1-a)))
}

// scale multiplies every colour value by f (0 to 1): the whole key at a lower brightness.
func (c *canvas) scale(f float64) {
	m := uint32(math.Round(math.Max(0, math.Min(1, f)) * 256))
	for i := 0; i+3 < len(c.img.Pix); i += 4 {
		px := c.img.Pix[i : i+3 : i+3]
		px[0] = uint8((uint32(px[0])*m + 128) >> 8) // #nosec G115 -- m is at most 256, so the value is at most 255
		px[1] = uint8((uint32(px[1])*m + 128) >> 8) // #nosec G115 -- as above
		px[2] = uint8((uint32(px[2])*m + 128) >> 8) // #nosec G115 -- as above
	}
}
