package render

import (
	"embed"
	"fmt"
	"image/color"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/topazoo/deckd/internal/face"
)

// Icons are Phosphor Icons, bold weight (MIT, see icons/LICENSE): each file is one path on a 256 x 256 grid, filled
// with the nonzero rule. To add one, copy its "-bold.svg" file from @phosphor-icons/core into icons/ without the
// "-bold" suffix; Icons lists what is there.
//
//go:embed icons/*.svg
var iconFiles embed.FS

const iconGrid = 256.0

var (
	iconMu    sync.Mutex
	iconCache = map[string][]pathOp{}
)

const (
	svgHead = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 256 256" fill="currentColor"><path d="`
	svgTail = `"/></svg>`
)

// UserIcons is a folder of icons of your own, each <name>.svg in the same form as deckd's (one path on a 256 x 256
// grid, as Phosphor's bold icons come), drawn by that name where deckd has no icon of it. "" for none. Set at start;
// an icon is read once a run.
var UserIcons string

// Icons returns the names of the icons the renderer can draw: deckd's, then yours.
func Icons() []string {
	var out []string
	ents, err := iconFiles.ReadDir("icons")
	if err == nil {
		for _, e := range ents {
			if n, ok := strings.CutSuffix(e.Name(), ".svg"); ok {
				out = append(out, n)
			}
		}
	}
	if UserIcons == "" {
		return out
	}
	mine, err := os.ReadDir(UserIcons)
	if err != nil {
		return out
	}
	for _, e := range mine {
		if n, ok := strings.CutSuffix(e.Name(), ".svg"); ok && e.Type().IsRegular() && iconName(n) && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

// iconName is a name an icon may have: no path in it.
func iconName(n string) bool { return n != "" && !strings.ContainsAny(n, "/\\.") }

// readIcon is an icon's file: deckd's own, else one of yours (at most 64 KB).
func readIcon(name string) ([]byte, error) {
	if raw, err := iconFiles.ReadFile("icons/" + name + ".svg"); err == nil {
		return raw, nil
	}
	if UserIcons == "" || !iconName(name) { // a name that could reach outside the folder is no icon of yours
		return nil, fs.ErrNotExist
	}
	p := filepath.Join(UserIcons, name+".svg")
	if fi, err := os.Stat(p); err != nil || !fi.Mode().IsRegular() || fi.Size() > 64<<10 {
		return nil, fs.ErrNotExist
	}
	return os.ReadFile(p) // #nosec G304 G703 -- your own icons folder, and a name with no / \ or . in it
}

// iconOps returns an icon's outline in grid units, read on first use.
func iconOps(name string) ([]pathOp, error) {
	if name == checkIcon { // made from check-circle (answer.go), not a file of its own
		return checkOps()
	}
	iconMu.Lock()
	defer iconMu.Unlock()
	if ops, ok := iconCache[name]; ok {
		return ops, nil
	}
	if !iconName(name) {
		return nil, fmt.Errorf("icon name %q", name)
	}
	raw, err := readIcon(name)
	if err != nil {
		return nil, fmt.Errorf("no icon %q", name)
	}
	s := strings.TrimSpace(string(raw))
	d, ok := strings.CutPrefix(s, svgHead)
	if ok {
		d, ok = strings.CutSuffix(d, svgTail)
	}
	if !ok {
		return nil, fmt.Errorf("icon %q is not a single plain path", name)
	}
	ops, err := parsePathData(d)
	if err != nil {
		return nil, fmt.Errorf("icon %q: %w", name, err)
	}
	iconCache[name] = ops
	return ops, nil
}

// icon fills an icon in a size x size square with its top-left corner at (x, y). It reports false, drawing nothing,
// when there is no such icon.
func (c *canvas) icon(name string, x, y, size float64, col color.NRGBA) bool {
	return c.iconTurned(name, x, y, size, 0, col)
}

// iconTurned is icon turned clockwise around the square's centre by turn of a whole turn (0 to 1). Turning every
// point of a curve turns the curve, so the outline stays exact.
func (c *canvas) iconTurned(name string, x, y, size, turn float64, col color.NRGBA) bool {
	ops, err := iconOps(name)
	if err != nil {
		return false
	}
	s := size / iconGrid
	sin, cos := math.Sincos(2 * math.Pi * turn)
	cx, cy := x+size/2, y+size/2
	var p path
	for _, o := range ops {
		q := o
		for i := 0; i < npts(o.op); i++ {
			px, py := x+o.p[i][0]*s, y+o.p[i][1]*s
			if turn != 0 {
				dx, dy := px-cx, py-cy
				px, py = cx+dx*cos-dy*sin, cy+dx*sin+dy*cos
			}
			q.p[i] = [2]float64{px, py}
		}
		p.ops = append(p.ops, q)
	}
	c.fill(&p, col)
	return true
}

// keyIcon draws one of the key's own icons, turned as far as its motion has gone when it spins.
func (d *drawer) keyIcon(k face.Key, name string, x, y, size float64, col color.NRGBA) bool {
	turn := 0.0
	if k.Anim == face.AnimSpin {
		turn = k.Phase - math.Floor(k.Phase)
	}
	return d.c.iconTurned(name, x, y, size, turn, col)
}

// parsePathData reads an SVG path's d attribute into absolute M, L, Q, C and Z operations. Arcs become cubic curves
// (one per quarter turn at most). Every command of SVG 1.1 is read, with implicit repeats.
func parsePathData(d string) ([]pathOp, error) {
	sc := &pathScanner{s: d}
	var ops []pathOp
	var cx, cy, sx, sy float64 // current point, start of the subpath
	var px, py float64         // last control point, for S and T
	var cmd, prev byte         // command in force, previous command
	closed, started := false, false
	moveIfClosed := func() {
		if closed { // drawing straight after Z starts a new subpath at the old start
			ops = append(ops, pathOp{op: 'M', p: [3][2]float64{{cx, cy}}})
			closed = false
		}
	}
	for {
		sc.skipSep()
		if sc.done() {
			break
		}
		if c := sc.peek(); isPathCmd(c) {
			cmd = c
			sc.i++
		} else if cmd == 0 || cmd == 'Z' || cmd == 'z' {
			return nil, fmt.Errorf("number without a command at %d", sc.i)
		}
		rel := cmd >= 'a'
		up := cmd &^ 0x20
		base := func(x, y float64) (float64, float64) {
			if rel {
				return cx + x, cy + y
			}
			return x, y
		}
		var err error
		nums := func(n int) []float64 {
			out := make([]float64, n)
			for i := range out {
				if err != nil {
					return out
				}
				out[i], err = sc.number()
			}
			return out
		}
		switch up {
		case 'M':
			a := nums(2)
			x, y := base(a[0], a[1])
			ops = append(ops, pathOp{op: 'M', p: [3][2]float64{{x, y}}})
			cx, cy, sx, sy = x, y, x, y
			closed, started = false, true
			if rel { // further pairs are lines
				cmd = 'l'
			} else {
				cmd = 'L'
			}
		case 'L', 'H', 'V':
			var x, y float64
			switch up {
			case 'L':
				a := nums(2)
				x, y = base(a[0], a[1])
			case 'H':
				a := nums(1)
				x, y = a[0], cy
				if rel {
					x += cx
				}
			default:
				a := nums(1)
				x, y = cx, a[0]
				if rel {
					y += cy
				}
			}
			moveIfClosed()
			ops = append(ops, pathOp{op: 'L', p: [3][2]float64{{x, y}}})
			cx, cy = x, y
		case 'C', 'S':
			var x1, y1 float64
			var a []float64
			if up == 'C' {
				a = nums(6)
				x1, y1 = base(a[0], a[1])
				a = a[2:]
			} else {
				a = nums(4)
				x1, y1 = cx, cy
				if p := prev &^ 0x20; p == 'C' || p == 'S' {
					x1, y1 = 2*cx-px, 2*cy-py
				}
			}
			x2, y2 := base(a[0], a[1])
			x, y := base(a[2], a[3])
			moveIfClosed()
			ops = append(ops, pathOp{op: 'C', p: [3][2]float64{{x1, y1}, {x2, y2}, {x, y}}})
			px, py, cx, cy = x2, y2, x, y
		case 'Q', 'T':
			var x1, y1, x, y float64
			if up == 'Q' {
				a := nums(4)
				x1, y1 = base(a[0], a[1])
				x, y = base(a[2], a[3])
			} else {
				a := nums(2)
				x1, y1 = cx, cy
				if p := prev &^ 0x20; p == 'Q' || p == 'T' {
					x1, y1 = 2*cx-px, 2*cy-py
				}
				x, y = base(a[0], a[1])
			}
			moveIfClosed()
			ops = append(ops, pathOp{op: 'Q', p: [3][2]float64{{x1, y1}, {x, y}}})
			px, py, cx, cy = x1, y1, x, y
		case 'A':
			var a [5]float64
			for i := 0; i < 3 && err == nil; i++ {
				a[i], err = sc.number()
			}
			for i := 3; i < 5 && err == nil; i++ {
				a[i], err = sc.flag()
			}
			e := nums(2)
			x, y := base(e[0], e[1])
			if err == nil {
				moveIfClosed()
				ops = append(ops, arcToCubics(cx, cy, a[0], a[1], a[2], a[3] != 0, a[4] != 0, x, y)...)
				cx, cy = x, y
			}
		case 'Z':
			if started {
				ops = append(ops, pathOp{op: 'Z'})
			}
			cx, cy = sx, sy
			closed = true
		default:
			return nil, fmt.Errorf("command %q", cmd)
		}
		if err != nil {
			return nil, err
		}
		if !started && up != 'Z' {
			return nil, fmt.Errorf("path does not start with a move")
		}
		prev = cmd
		if up == 'M' {
			prev = 'M'
		}
	}
	return ops, nil
}

func isPathCmd(c byte) bool { return strings.IndexByte("MmLlHhVvCcSsQqTtAaZz", c) >= 0 }

type pathScanner struct {
	s string
	i int
}

func (p *pathScanner) done() bool { return p.i >= len(p.s) }
func (p *pathScanner) peek() byte { return p.s[p.i] }

func (p *pathScanner) skipSep() {
	for p.i < len(p.s) && strings.IndexByte(" \t\r\n,", p.s[p.i]) >= 0 {
		p.i++
	}
}

// number reads one number: an optional sign, digits with at most one point, an optional exponent. A second point or
// a sign ends it, so "1-2.5.5" is 1, -2.5 and .5.
func (p *pathScanner) number() (float64, error) {
	p.skipSep()
	start := p.i
	if p.i < len(p.s) && (p.s[p.i] == '+' || p.s[p.i] == '-') {
		p.i++
	}
	digits, point := 0, false
scan:
	for p.i < len(p.s) {
		c := p.s[p.i]
		switch {
		case c >= '0' && c <= '9':
			digits++
		case c == '.' && !point:
			point = true
		default:
			break scan
		}
		p.i++
	}
	if digits == 0 {
		return 0, fmt.Errorf("number expected at %d", start)
	}
	if p.i < len(p.s) && (p.s[p.i] == 'e' || p.s[p.i] == 'E') {
		j := p.i + 1
		if j < len(p.s) && (p.s[j] == '+' || p.s[j] == '-') {
			j++
		}
		k := j
		for k < len(p.s) && p.s[k] >= '0' && p.s[k] <= '9' {
			k++
		}
		if k > j {
			p.i = k
		}
	}
	v, err := strconv.ParseFloat(p.s[start:p.i], 64)
	if err != nil || math.IsInf(v, 0) || math.IsNaN(v) {
		return 0, fmt.Errorf("number %q", p.s[start:p.i])
	}
	return v, nil
}

// flag reads an arc flag: one 0 or 1, which may run straight into what follows.
func (p *pathScanner) flag() (float64, error) {
	p.skipSep()
	if p.i < len(p.s) && (p.s[p.i] == '0' || p.s[p.i] == '1') {
		v := float64(p.s[p.i] - '0')
		p.i++
		return v, nil
	}
	return 0, fmt.Errorf("arc flag expected at %d", p.i)
}

// arcToCubics turns an SVG arc from (x1, y1) to (x2, y2) into cubic curves, by the centre conversion of SVG 1.1
// appendix F.6.5: radii too small to reach are scaled up, a zero radius is a straight line.
func arcToCubics(x1, y1, rx, ry, rotDeg float64, large, sweep bool, x2, y2 float64) []pathOp {
	if x1 == x2 && y1 == y2 {
		return nil
	}
	rx, ry = math.Abs(rx), math.Abs(ry)
	if rx == 0 || ry == 0 {
		return []pathOp{{op: 'L', p: [3][2]float64{{x2, y2}}}}
	}
	phi := rotDeg * math.Pi / 180
	cosP, sinP := math.Cos(phi), math.Sin(phi)
	dx, dy := (x1-x2)/2, (y1-y2)/2
	x1p := cosP*dx + sinP*dy
	y1p := -sinP*dx + cosP*dy
	if l := x1p*x1p/(rx*rx) + y1p*y1p/(ry*ry); l > 1 {
		s := math.Sqrt(l)
		rx, ry = rx*s, ry*s
	}
	num := rx*rx*ry*ry - rx*rx*y1p*y1p - ry*ry*x1p*x1p
	den := rx*rx*y1p*y1p + ry*ry*x1p*x1p
	coef := 0.0
	if den != 0 {
		coef = math.Sqrt(math.Max(0, num/den))
	}
	if large == sweep {
		coef = -coef
	}
	cxp := coef * rx * y1p / ry
	cyp := -coef * ry * x1p / rx
	cx := cosP*cxp - sinP*cyp + (x1+x2)/2
	cy := sinP*cxp + cosP*cyp + (y1+y2)/2
	angle := func(ux, uy, vx, vy float64) float64 { return math.Atan2(ux*vy-uy*vx, ux*vx+uy*vy) }
	ux, uy := (x1p-cxp)/rx, (y1p-cyp)/ry
	vx, vy := (-x1p-cxp)/rx, (-y1p-cyp)/ry
	theta := angle(1, 0, ux, uy)
	delta := angle(ux, uy, vx, vy)
	if !sweep && delta > 0 {
		delta -= 2 * math.Pi
	} else if sweep && delta < 0 {
		delta += 2 * math.Pi
	}
	n := int(math.Ceil(math.Abs(delta)/(math.Pi/2) - 1e-9))
	if n < 1 {
		n = 1
	}
	step := delta / float64(n)
	t := 4.0 / 3.0 * math.Tan(step/4)
	at := func(u, v float64) [2]float64 {
		return [2]float64{cx + rx*cosP*u - ry*sinP*v, cy + rx*sinP*u + ry*cosP*v}
	}
	out := make([]pathOp, 0, n)
	for i := 0; i < n; i++ {
		a1 := theta + float64(i)*step
		a2 := a1 + step
		c1, s1 := math.Cos(a1), math.Sin(a1)
		c2, s2 := math.Cos(a2), math.Sin(a2)
		end := at(c2, s2)
		if i == n-1 {
			end = [2]float64{x2, y2}
		}
		out = append(out, pathOp{op: 'C', p: [3][2]float64{at(c1-t*s1, s1+t*c1), at(c2+t*s2, s2-t*c2), end}})
	}
	return out
}
