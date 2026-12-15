package render

import (
	"crypto/sha256"
	hexcode "encoding/hex"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"
	"sync"

	"github.com/topazoo/deckd/internal/easel"
	"github.com/topazoo/deckd/internal/face"
)

// Paint the canvas once, leaving eighteen design pixels between adjacent
// LCDs so a diagonal stays straight across each physical seam.
// Press feedback belongs to the key and never alters the art.
const sketchPitch = keySize + 18

var lastSketch struct {
	sync.Mutex
	key [32]byte
	img *image.RGBA
}

func (d *drawer) drawSketch(k face.Key) {
	if k.Col < 0 || k.Row < 0 || k.Col >= 5 || k.Row >= 2 || len(k.Ink) > 64 {
		return
	}
	img := sketchImage(k.Ink)
	draw.Draw(d.c.img, d.c.img.Bounds(), img, image.Pt(k.Col*sketchPitch, k.Row*sketchPitch), draw.Src)
	if k.Name != "" {
		// Leave the top-right text lane clear, including wider numeric
		// labels. The alternate dot sits on the same key's right edge.
		x, y := 129.0, 15.0
		for _, m := range k.Ink {
			if m.Op == "text" && len(m.Points) == 2 && m.Points[0]/20 == k.Col && m.Points[1]/20 == k.Row && m.Points[1]%20 <= 6 && Advance(Drawable(m.Text), 30, 700) > 91 {
				x, y = 135, 72
				break
			}
		}
		d.disc(x, y, 9, hex(0x071327))
		r := 5.
		if k.Anim == face.AnimPlay {
			r += 2 * math.Sin(k.Phase*math.Pi*1.5)
		}
		d.disc(x, y, r, ice)
	}
	if k.Pressed {
		d.c.scale(.74)
		d.c.strokeLines([][][2]float64{{{6, 28}, {6, 6}, {28, 6}}, {{116, 138}, {138, 138}, {138, 116}}}, 5, paper)
	}
}

func sketchImage(ink []easel.Mark) *image.RGBA {
	raw, _ := json.Marshal(ink)
	key := sha256.Sum256(raw)
	lastSketch.Lock()
	defer lastSketch.Unlock()
	if lastSketch.img != nil && lastSketch.key == key {
		return lastSketch.img
	}
	c := newCanvasSize(5*sketchPitch-18, 2*sketchPitch-18)
	for y := range c.h {
		c.solidRect(0, y, c.w, y+1, consoleMix(hex(0x0f1c34), hex(0x040913), float64(y)/float64(c.h)))
	}
	// A faint dot grid gives the drawing a scale on otherwise empty keys.
	for y := 18; y < c.h; y += 36 {
		for x := 18; x < c.w; x += 36 {
			c.solidRect(x-1, y-1, x+1, y+1, hex(0x233552))
		}
	}
	for _, m := range ink {
		c.sketchMark(m)
	}
	lastSketch.key, lastSketch.img = key, c.img
	return c.img
}

// Logical 10, 30, ... are the centres of the five keys. Leave half a
// stroke visible even at a 0-coordinate so a bottom-to-top line is readable.
func sketchAxis(v int) float64 {
	return float64(v/20*sketchPitch) + max(2.5, float64(v%20)*keySize/20)
}

func sketchTone(m easel.Mark) color.NRGBA {
	if len(m.Color) == 7 && m.Color[0] == '#' {
		if rgb, err := hexcode.DecodeString(m.Color[1:]); err == nil {
			return color.NRGBA{R: rgb[0], G: rgb[1], B: rgb[2], A: 255}
		}
	}
	switch m.Color {
	case "amber":
		return hex(0xffce54)
	case "violet":
		return hex(0xb698ff)
	case "red":
		return coral
	case "mint":
		return mint
	case "white":
		return paper
	case "blue":
		return hex(0x629bff)
	case "slate":
		return hex(0x7590b5)
	case "black":
		return hex(0x02050c)
	case "orange":
		return hex(0xff9045)
	case "":
		if m.Op == "text" {
			return paper
		}
	}
	return ice
}

func (c *canvas) sketchMark(m easel.Mark) {
	a := m.Points
	if len(a) < 2 || len(a) > 64 || m.Width < 0 || m.Width > 6 {
		return
	}
	for i, v := range a {
		if v < 0 || v > 99 && !(m.Op == "arc" && i >= 3 && v <= 360) {
			return
		}
	}
	x, y := sketchAxis(a[0]), sketchAxis(a[1])
	col := sketchTone(m)
	switch m.Op {
	case "text":
		c.sketchText(m, a[0]/20*sketchPitch, a[1]/20*sketchPitch, x, y, col)
		return
	case "polygon":
		if len(a) < 6 || len(a)%2 != 0 {
			return
		}
		var p path
		p.moveTo(x, y)
		for i := 2; i < len(a); i += 2 {
			p.lineTo(sketchAxis(a[i]), sketchAxis(a[i+1]))
		}
		p.close()
		c.fill(&p, col)
		return
	}
	// Stroke width is specified in native LCD pixels. The canvas is twice
	// that resolution. Keep the existing default core and its faint halo.
	core := 4.8
	if m.Width != 0 {
		core = float64(m.Width) * keySize / DevicePixels
	}
	for pass, width := range []float64{core + 6.2, core} {
		tint := col
		halo := pass == 0
		if halo {
			tint.A = 35
		}
		h := width / 2
		var p path
		switch m.Op {
		case "arc":
			if len(a) != 5 || a[2] < 1 || a[2] > 50 || a[3] > 359 || a[4] < 1 {
				return
			}
			sketchArc(&p, x, y, float64(a[2])*keySize/20, float64(a[3])*math.Pi/180, float64(a[4])*math.Pi/180, h)
		case "curve":
			if len(a) != 8 {
				return
			}
			sketchCurve(&p, x, y, sketchAxis(a[2]), sketchAxis(a[3]), sketchAxis(a[4]), sketchAxis(a[5]), sketchAxis(a[6]), sketchAxis(a[7]), h)
		case "circle", "dot":
			if len(a) != 3 || a[2] < 1 || a[2] > 50 {
				return
			}
			r := float64(a[2]) * keySize / 20
			if m.Op == "dot" {
				if halo {
					r += 3
				}
				p.circle(x, y, r, false)
			} else {
				p.circle(x, y, r+h, false)
				if r > h {
					p.circle(x, y, r-h, true)
				}
			}
		case "box", "rect":
			if len(a) != 4 {
				return
			}
			x2, y2 := sketchAxis(a[2]), sketchAxis(a[3])
			left, top := min(x, x2), min(y, y2)
			w, height := math.Abs(x2-x), math.Abs(y2-y)
			if m.Op == "box" {
				if halo {
					continue
				}
				p.roundRect(left, top, w, height, 9, 9, false)
			} else {
				p.roundRect(left-h, top-h, w+width, height+width, 9+h, 9+h, false)
				if w > width && height > width {
					p.roundRect(left+h, top+h, w-width, height-width, 9-h, 9-h, true)
				}
			}
		case "line", "path", "arrow":
			if len(a) < 4 || len(a)%2 != 0 {
				return
			}
			px, py := x, y
			p.circle(x, y, h, false)
			for i := 2; i < len(a); i += 2 {
				ex, ey := sketchAxis(a[i]), sketchAxis(a[i+1])
				sketchSegment(&p, px, py, ex, ey, h)
				if m.Op == "arrow" {
					dx, dy := ex-px, ey-py
					length := math.Hypot(dx, dy)
					if length > 0 {
						t := min(18, length*.55) / length
						for _, side := range []float64{-.60, .60} {
							sketchSegment(&p, ex, ey, ex-t*(dx-side*dy), ey-t*(dy+side*dx), h)
						}
					}
				}
				px, py = ex, ey
			}
		default:
			return
		}
		c.fill(&p, tint)
	}
}

// Build both sides of a clockwise arc from at most four cubic segments
// each. This avoids a chain of hundreds of circles on a large gauge.
func sketchArc(p *path, x, y, r, start, sweep, h float64) {
	n := int(math.Ceil(sweep / (math.Pi / 2)))
	d := sweep / float64(n)
	edge := func(a, step, radius float64) {
		k := 4. / 3 * math.Tan(step/4) * radius
		s, c := math.Sincos(a)
		for i := range n {
			sn, cn := math.Sincos(a + float64(i+1)*step)
			p.cubeTo(x+c*radius-s*k, y+s*radius+c*k,
				x+cn*radius+sn*k, y+sn*radius-cn*k, x+cn*radius, y+sn*radius)
			s, c = sn, cn
		}
	}
	s, c := math.Sincos(start)
	sn, cn := math.Sincos(start + sweep)
	p.moveTo(x+(r+h)*c, y+(r+h)*s)
	edge(start, d, r+h)
	if r > h {
		p.lineTo(x+(r-h)*cn, y+(r-h)*sn)
		edge(start+sweep, -d, r-h)
	} else {
		p.lineTo(x, y)
	}
	p.close()
	if sweep < 2*math.Pi {
		p.circle(x+r*c, y+r*s, h, false)
		p.circle(x+r*cn, y+r*sn, h, false)
	}
}

// Flatten in physical coordinates, including the bezel gaps. The second
// differences bound the error while keeping nearly straight curves cheap.
func sketchCurve(p *path, x, y, x1, y1, x2, y2, x3, y3, h float64) {
	dev := math.Max(math.Hypot(x-2*x1+x2, y-2*y1+y2), math.Hypot(x1-2*x2+x3, y1-2*y2+y3))
	n := min(64, max(1, int(math.Ceil(math.Sqrt(3*dev)))))
	p.circle(x, y, h, false)
	px, py := x, y
	for i := 1; i <= n; i++ {
		t := float64(i) / float64(n)
		u := 1 - t
		ex := u*u*u*x + 3*u*u*t*x1 + 3*u*t*t*x2 + t*t*t*x3
		ey := u*u*u*y + 3*u*u*t*y1 + 3*u*t*t*y2 + t*t*t*y3
		sketchSegment(p, px, py, ex, ey, h)
		px, py = ex, ey
	}
}

// Build one filled outline per polyline instead of supersampling every
// pixel against every segment. Each segment and cap has the same winding.
func sketchSegment(p *path, x, y, x2, y2, h float64) {
	dx, dy := x2-x, y2-y
	n := math.Hypot(dx, dy)
	if n == 0 {
		return
	}
	u, v := -dy*h/n, dx*h/n
	p.moveTo(x-u, y-v)
	p.lineTo(x2-u, y2-v)
	p.lineTo(x2+u, y2+v)
	p.lineTo(x+u, y+v)
	p.close()
	p.circle(x2, y2, h, false)
}

// Keep lettering on a single LCD. Its requested centre moves only as far
// as needed to avoid losing letters to a bezel. Long labels wrap first.
func (c *canvas) sketchText(m easel.Mark, left, top int, x, y float64, col color.NRGBA) {
	if len(m.Text) > 96 || left >= c.w || top >= c.h {
		return
	}
	text := Drawable(m.Text)
	if text == "" {
		return
	}
	const maxWidth = 132
	words := strings.Fields(text)
	lines, size, used, ok := Pack(words, []float64{30, 28, 26, 24, 22, 20}, 700, maxWidth)
	if !ok {
		lines = []string{trimWidth(text, maxWidth, 20, 700)}
		size = 20
	} else if used < len(words) {
		i := len(lines) - 1
		lines[i] = trimWidth(lines[i]+" "+strings.Join(words[used:], " "), maxWidth, size, 700)
	}
	shadow := hex(0x020c1c)
	if m.Color == "black" {
		shadow = paper
	}
	half := float64(len(lines)) * size / 2
	y = max(float64(top)+half+5, min(y, float64(top+keySize)-half-5))
	for i, line := range lines {
		w := Advance(line, size, 700)
		xx := max(float64(left)+6, min(x-w/2, float64(left+keySize)-w-6))
		baseline := y - half + size*(.84+float64(i))
		for _, pt := range [][2]float64{{-1.6, 0}, {1.6, 0}, {0, -1.6}, {0, 1.6}} {
			c.text(line, xx+pt[0], baseline+pt[1], size, shadow, 700, anchorStart)
		}
		c.text(line, xx, baseline, size, col, 700, anchorStart)
	}
}
