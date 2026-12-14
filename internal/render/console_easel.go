package render

import (
	"image/color"
	"math"
	"strconv"

	"github.com/topazoo/deckd/internal/face"
)

func wireColor(lane face.Lane) color.NRGBA {
	switch lane {
	case face.Work:
		return ice
	case face.OK:
		return mint
	case face.Stall:
		return coral
	case face.Warn:
		return honey
	}
	return lilac
}

// Every key puts its east/west ports 36 design pixels below its upper edge.
// North/south ports share a gutter along the right side of a label. A trace
// through an unrelated node takes the narrow bypass above its symbol.
func (d *drawer) traceWire(w face.Wire, bypass bool) {
	c := wireColor(w.Lane)
	width := 4.0
	switch w.Trace {
	case face.TracePath:
		c, width = ice, 6
	case face.TraceOther:
		c, width = hex(0x536687), 3
	}
	type point = [2]float64
	y := 36.0
	if bypass {
		y = 6
	}
	port := func(p face.Port) point {
		switch p {
		case face.EastPort:
			return point{144, 36}
		case face.WestPort:
			return point{0, 36}
		case face.NorthPort:
			return point{130, 0}
		case face.SouthPort:
			return point{130, 144}
		}
		return point{72, 36}
	}
	a, b := port(w.From), port(w.To)
	path := []point{a}
	// Chamfers allow a track to pass over a symbol without obscuring it.
	bend := func(p point) point {
		x := p[0]
		if bypass && x == 0 {
			x = 28
		}
		if bypass && x == 144 {
			x = 116
		}
		return point{x, y}
	}
	if a[1] != y {
		path = append(path, bend(a))
	}
	if b[1] != y {
		path = append(path, bend(b))
	}
	path = append(path, b)
	if bypass {
		d.c.strokeLines([][]point{path}, width+2, hex(0x041021))
		d.c.strokeLines([][]point{path}, width, c)
	} else {
		for j := 1; j < len(path); j++ {
			p, q := path[j-1], path[j]
			half := width / 2
			d.c.fillRect(min(p[0], q[0])-half, min(p[1], q[1])-half, math.Abs(q[0]-p[0])+width, math.Abs(q[1]-p[1])+width, c)
		}
	}
	if w.To != face.NodePort {
		return
	}
	// The head always points at the receiving node. Keep the complete
	// chevron inside the LCD, even at a physical seam.
	if w.From == face.SouthPort || w.From == face.NorthPort {
		y, dir := 59., -1.
		if w.From == face.NorthPort {
			y, dir = 21, 1
		}
		d.c.strokeLines([][]point{{{122, y - 9*dir}, {130, y}, {138, y - 9*dir}}}, 5, c)
		return
	}
	x, dir := 34., 1.
	if w.From != face.WestPort {
		x, dir = 110, -1
	}
	d.c.strokeLines([][]point{{{x - 9*dir, 27}, {x, 36}, {x - 9*dir, 45}}}, 5, c)
}

func (d *drawer) easelCell(k face.Key) {
	if k.Kind == face.Flat {
		d.skyline(face.Key{Icon: "scenery", Tall: 1, Col: k.Col, Row: 1 - k.Row, Head: "working"})
		d.c.scale(.73)
	}
	primary := k.Diagram.Trace == face.TracePath
	muted := k.Diagram.Trace == face.TraceOther
	if primary && k.Kind != face.Flat && !k.Pressed && k.Lane != face.Stall {
		d.gradient(hex(0x063542), hex(0x060f1b))
	}
	// Keep a highlighted wire visible when several edges share a crossing.
	gutter := false
	for _, top := range []bool{false, true} {
		for _, w := range k.Diagram.Wires {
			if (w.Trace == face.TracePath) != top {
				continue
			}
			d.traceWire(w, k.Kind != face.Flat && w.From != face.NodePort && w.To != face.NodePort)
			gutter = gutter || w.From == face.SouthPort || w.To == face.SouthPort
		}
	}
	title := paper
	if muted {
		title = dusk
	}
	if k.Kind == face.Flat {
		if k.Head != "" {
			d.plate(11, 55, 105, 34, 10, hex(0x091126))
			if primary {
				title = ice
			}
			d.label(k.Head, 63, 80, 96, 26, 20, 700, title, true)
		}
		return
	}
	c := wireColor(k.Lane)
	if k.Lane == face.Quiet {
		if primary {
			c = ice
		}
		if muted {
			c = hex(0x7992ad)
		}
	}
	if k.Diagram.Kind == "list" {
		d.easelListItem(k, c, title)
		return
	}
	if k.Lane == face.Work && k.Anim != "" {
		t := (1 + math.Sin(math.Pi*k.Phase)) / 2
		d.disc(72, 36, 27+4*t, consoleMix(hex(0x0c1923), c, .15+.22*t))
	}
	d.disc(72, 36, 25, hex(0x091226))
	if k.Icon == "start" {
		var p path
		p.moveTo(59, 17)
		p.lineTo(94, 36)
		p.lineTo(59, 55)
		p.close()
		d.c.fill(&p, c)
	} else if k.Icon == "" {
		d.ring(72, 36, 21, 3, c)
		d.label(strconv.Itoa(k.N), 72, 46, 33, 30, 22, 700, c, true)
	} else {
		d.easelGlyph(k.Icon, 72, 36, c)
	}
	cx, width := 72., 128.
	if gutter {
		cx, width = 64, 114
	}
	if k.Diagram.Value != "" {
		d.blockLabel(k.Name, cx, 85, width, 24, 2, title, true)
		d.easelValue(k, cx, width, c, true)
		return
	}
	if k.Head != "" && (k.State == "" || k.Lane == face.OK) {
		k.State = k.Head
	}
	if k.Diagram.Kind == "plan" && k.Icon != "" && !k.Diagram.Child {
		if k.State == "" {
			k.State = "Step " + strconv.Itoa(k.N)
		} else {
			k.State = strconv.Itoa(k.N) + " · " + k.State
		}
	}
	y := 99.
	if k.State != "" || k.Diagram.Child {
		y = 88
	}
	d.blockLabel(k.Name, cx, y, width, 27, 2, title, true)
	d.easelCaption(k, cx, width, c, true)
}

func (d *drawer) easelListItem(k face.Key, c, title color.NRGBA) {
	d.label(strconv.Itoa(k.N), 11, 43, 49, 37, 30, 700, c, false)
	if k.Diagram.Child && k.Diagram.Value != "" {
		d.c.icon("stack", 85, 5, 44, ice)
	} else if k.Icon != "" {
		d.easelGlyph(k.Icon, 107, 27, c)
	} else if k.Lane == face.OK {
		d.c.icon("check-circle", 88, 9, 44, mint)
	} else {
		d.plate(79, 25, 51, 6, 3, c)
		d.plate(79, 37, 33, 5, 2.5, c)
	}
	if k.Anim != "" && k.Lane == face.Work {
		t := (1 + math.Sin(k.Phase*math.Pi)) / 2
		if k.Diagram.Value != "" {
			d.disc(62, 25, 15+4*t, consoleMix(hex(0x0c1923), c, .15+.22*t))
		} else {
			d.disc(65, 29, 4+4*t, ice)
		}
	}
	if k.Diagram.Value != "" {
		d.blockLabel(k.Name, 10, 80, 124, 26, 2, title, false)
		d.easelValue(k, 10, 124, c, false)
		return
	}
	y := 86.
	if k.State == "" && !k.Diagram.Child {
		y = 95
	}
	d.blockLabel(k.Name, 10, y, 124, 28, 2, title, false)
	d.easelCaption(k, 10, 124, c, false)
}

// A fact gets the full baseline, leaving the state in a shape as well as
// its color. High-priority warnings remain visible off the selected path.
func (d *drawer) easelValue(k face.Key, x, width float64, c color.NRGBA, center bool) {
	value := k.Diagram.Value
	var mark string
	switch k.Lane {
	case face.Stall:
		mark = "x-circle"
	case face.Warn:
		mark = "warning"
	case face.OK:
		mark = "check-circle"
	case face.Work:
		mark = "circle-notch"
	}
	if mark != "" && (center || k.Lane != face.OK || k.Icon != "" || k.Diagram.Child) {
		mx, my := 5., 1.
		if !center {
			mx, my = 48, 11
		}
		d.disc(mx+14, my+14, 15, hex(0x071929))
		d.c.icon(mark, mx, my, 28, c)
	}
	if k.Diagram.Child && center {
		d.c.icon("stack", 92, 0, 25, ice)
	}
	d.label(value, x, 134, width, 35, 18, 700, c, center)
}

// A stack marks an expandable node. Keep its status readable and put
// the marker on the baseline, clear of edges and the node's own symbol.
func (d *drawer) easelCaption(k face.Key, x, width float64, c color.NRGBA, center bool) {
	if k.Diagram.Child {
		if k.State == "" {
			k.State = "Open"
		}
		if center {
			x -= min(width, 36+Advance(k.State, 24, 700)) / 2
			center = false
		}
		d.c.icon("stack", x, 109, 31, ice)
		x += 36
		width -= 36
	}
	d.label(k.State, x, 133, width, 24, 20, 700, c, center)
}

var easelIcons = map[string]string{
	"merge": "git-merge", "code": "terminal", "cloud": "cloud", "web": "globe", "agent": "robot", "file": "file-text",
	"check": "check-circle", "branch": "git-branch", "user": "users", "lock": "lock-key",
	"test": "list-checks", "deploy": "monitor-arrow-up", "api": "link", "queue": "stack",
}

func (d *drawer) easelGlyph(name string, cx, cy float64, c color.NRGBA) {
	switch name {
	case "server":
		for _, y := range []float64{cy - 19, cy + 1} {
			d.plate(cx-21, y, 42, 17, 4, c)
			d.plate(cx-17, y+4, 34, 9, 1, hex(0x091226))
			d.disc(cx+9, y+8.5, 2.5, c)
		}
	case "db":
		// Three ellipses picked out from an opaque cylinder.
		for _, y := range []float64{cy + 9, cy - 2, cy - 13} {
			var p path
			p.moveTo(cx-19, y)
			p.cubeTo(cx-19, y-10, cx+19, y-10, cx+19, y)
			p.lineTo(cx+19, y+6)
			p.cubeTo(cx+19, y+16, cx-19, y+16, cx-19, y+6)
			p.close()
			d.c.fill(&p, c)
			var cap path
			cap.moveTo(cx-16, y)
			cap.cubeTo(cx-16, y-6, cx+16, y-6, cx+16, y)
			cap.cubeTo(cx+16, y+6, cx-16, y+6, cx-16, y)
			d.c.fill(&cap, hex(0x091226))
		}
	default:
		if !d.c.icon(easelIcons[name], cx-22, cy-22, 44, c) {
			d.ring(cx, cy, 19, 5, c)
		}
	}
}
