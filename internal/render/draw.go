// Package render draws a face.Key as a 144 x 144 PNG that matches the JavaScript renderer (ui/keys.mjs with the
// glyph outlines of ui/font.mjs), and reports any text that would not fit. Text that does not fit is left out, never
// cut off; the JS draws it running off the key and records it, so both report the same overflows.
//
// Geometry follows keys.mjs: text starts at x 13 and may be 118 px wide; header 22 px Demi Bold on baseline 31; the
// name in one or two lines at 31, 28 or 25 px Bold; the state line 21 px Bold on baseline 126; the decision frame a
// 7 px stroke on a rectangle inset 3.5 with radius 15; the bottom edge 11 px tall from y 133, with notches at the
// thirds when it shows a wait.
package render

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"strconv"
	"strings"
	"sync"

	"github.com/topazoo/deckd/internal/face"
)

const (
	textX   = 13  // X in keys.mjs
	maxText = 118 // MAXW in keys.mjs
)

func hex(v uint32) color.NRGBA {
	return color.NRGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xff} // #nosec G115 -- taking one byte of 0xRRGGBB is the intent
}

// Colours of keys.mjs (C). Colour is used only for state.
var (
	colInk    = hex(0xf3ebdd)
	colInk2   = hex(0xa9afb7)
	colInk3   = hex(0x5f666f)
	colLine   = hex(0x23272e)
	colBlack  = hex(0x000000)
	colHatch  = hex(0x1a1d22)
	colChosen = hex(0x2a2116)

	laneColors = map[face.Lane]color.NRGBA{
		face.Turn:   hex(0xf0b44c),
		face.Decide: hex(0xff8a3d),
		face.Work:   hex(0x7fa8dc),
		face.Stall:  hex(0xff5d5d),
		face.OK:     hex(0x6fcf8e),
		face.Quiet:  hex(0x4b5159),
		face.Notice: hex(0xff9d92),
		face.Warn:   hex(0xf6c35e),
	}
)

// WaitCurve is the author's measured wait curve: the bottom edge of a waiting key is a third long at 2.1 minutes (the median
// wait), two thirds at 6.4 (p75) and full at 27 (p90).
var WaitCurve = [3]float64{2.1, 6.4, 27}

// waitFrac is waitFrac() in keys.mjs; an unknown wait draws the full edge.
func waitFrac(min *float64) float64 {
	if min == nil {
		return 1
	}
	m := *min
	a, b, c := WaitCurve[0], WaitCurve[1], WaitCurve[2]
	if m <= a {
		return (m / a) / 3
	}
	if m <= b {
		return 1.0/3 + ((m-a)/(b-a))/3
	}
	return math.Min(1, 2.0/3+((m-b)/(c-b))/3)
}

// jsRound is Math.round: halves round up.
func jsRound(v float64) float64 { return math.Floor(v + 0.5) }

type drawer struct {
	c      *canvas
	of     []face.Overflow
	hold   bool // the key is held: "HOLD" takes the right of the header
	ringOn bool // a countdown ring takes the place of the frame and the bottom edge
}

// holdWord is drawn top right while a key is held.
const holdWord = "HOLD"

func (d *drawer) overflow(where, text string, size, over float64) {
	d.of = append(d.of, face.Overflow{Where: where, Text: text, Size: size, Over: over})
}

// fits is must() in keys.mjs: text wider than 118.5 px is recorded. The caller leaves such text out.
func (d *drawer) fits(text string, size float64, weight int, where string) bool {
	w := Advance(text, size, weight)
	if w > maxText+0.5 {
		d.overflow(where, text, size, jsRound(w-maxText))
		return false
	}
	return true
}

func (d *drawer) textIfFits(s string, x, y, size float64, col color.NRGBA, weight int, a anchor, where string) {
	if d.fits(s, size, weight, where) {
		d.c.text(s, x, y, size, col, weight, a)
	}
}

// header draws the small top line. The left text is dropped, without a record, when it does not fit beside the
// right. Right text that does not fit is recorded and left out, and the left then has the whole width (keys.mjs
// keeps the space for it). While the key is held, "HOLD" takes the place of the right text.
func (d *drawer) header(left, right string, rightCol, leftCol color.NRGBA) {
	rightOK := right != "" && d.fits(right, 21, 600, "header-right")
	rw := 0.0
	switch {
	case d.hold:
		rw = Advance(holdWord, 21, 700) + 8
	case rightOK:
		rw = Advance(right, 21, 600) + 8
	}
	if left != "" && Advance(left, 22, 600) <= maxText-rw {
		d.c.text(left, textX, 31, 22, leftCol, 600, anchorStart)
	}
	if rightOK && !d.hold {
		d.c.text(right, keySize-textX, 31, 21, rightCol, 600, anchorEnd)
	}
}

// name draws one or two packed lines: one line on baseline y1, two lines ending on baseline y2.
func (d *drawer) name(lines []string, size float64, col color.NRGBA, y2, y1 float64, weight int, where string) {
	ok := make([]bool, len(lines))
	for i, l := range lines {
		ok[i] = d.fits(l, size, weight, where)
	}
	switch {
	case len(lines) == 1:
		if ok[0] {
			d.c.text(lines[0], textX, y1, size, col, weight, anchorStart)
		}
	case len(lines) >= 2:
		if ok[0] {
			d.c.text(lines[0], textX, y2-size*0.95, size, col, weight, anchorStart)
		}
		if ok[1] {
			d.c.text(lines[1], textX, y2, size, col, weight, anchorStart)
		}
	}
}

func (d *drawer) stateLine(text string, col color.NRGBA) {
	d.textIfFits(text, textX, 126, 21, col, 700, anchorStart, "state")
}

// packText is packText() in keys.mjs: words split on spaces, then on spaces and hyphens; words that do not fit are
// dropped and recorded; when nothing fits, the first word is returned at the smallest size (and will not fit).
func (d *drawer) packText(text string, sizes []float64) ([]string, float64) {
	words := strings.Split(text, " ")
	lines, size, used, ok := Pack(words, sizes, 700, maxText)
	if !ok {
		words = splitSpaceDash(text)
		lines, size, used, ok = Pack(words, sizes, 700, maxText)
	}
	if ok {
		if used < len(words) {
			d.overflow("dropped words", text, 0, 0)
		}
		return lines, size
	}
	d.overflow("pack", text, 0, 0)
	return []string{splitSpaceDash(text)[0]}, sizes[len(sizes)-1]
}

// edge is the bottom bar: its length is frac of the key; a wait shows notches at the thirds. A countdown ring
// takes its place.
func (d *drawer) edge(col color.NRGBA, frac float64, notches bool) {
	if !d.ringOn {
		d.bar(col, frac, notches)
	}
}

func (d *drawer) bar(col color.NRGBA, frac float64, notches bool) {
	w := math.Max(10, jsRound(keySize*frac))
	if frac < 1 {
		d.c.fillRect(0, 133, keySize, 11, colLine)
	}
	d.c.fillRect(0, 133, w, 11, col)
	if notches {
		d.c.fillRect(48, 133, 2, 11, colBlack)
		d.c.fillRect(96, 133, 2, 11, colBlack)
	}
}

// frame is the decision frame: a 7 px stroke on the rectangle (3.5, 3.5, 137, 137) with radius 15. A countdown ring
// takes its place.
func (d *drawer) frame(col color.NRGBA) {
	if !d.ringOn {
		d.frameShape(col)
	}
}

func (d *drawer) frameShape(col color.NRGBA) {
	var p path
	p.roundRect(0, 0, 144, 144, 18.5, 18.5, false)
	p.roundRect(7, 7, 130, 130, 11.5, 11.5, true)
	d.c.fill(&p, col)
}

// ring is a circle stroked with the given width.
func (d *drawer) ring(cx, cy, r, width float64, col color.NRGBA) {
	var p path
	p.circle(cx, cy, r+width/2, false)
	p.circle(cx, cy, r-width/2, true)
	d.c.fill(&p, col)
}

func (d *drawer) disc(cx, cy, r float64, col color.NRGBA) {
	var p path
	p.circle(cx, cy, r, false)
	d.c.fill(&p, col)
}

// hatch marks a stale key: diagonal bars, 8 px wide every 24 px, at 45 degrees.
func (d *drawer) hatch() {
	var p path
	c, s := math.Cos(math.Pi/4), math.Sin(math.Pi/4)
	rot := func(x, y float64) (float64, float64) {
		dx, dy := x-72, y-72
		return 72 + dx*c - dy*s, 72 + dx*s + dy*c
	}
	for i := 0; i < 12; i++ {
		x := float64(-144 + i*24)
		ax, ay := rot(x, 0)
		bx, by := rot(x+8, 0)
		cx, cy := rot(x+8, 300)
		dx, dy := rot(x, 300)
		p.moveTo(ax, ay)
		p.lineTo(bx, by)
		p.lineTo(cx, cy)
		p.lineTo(dx, dy)
		p.close()
	}
	d.c.fill(&p, colHatch)
}

// rightColor is the colour of the header's right text: ink2 by default, ink3 for Quiet, else the lane's colour.
func rightColor(l face.Lane) color.NRGBA {
	switch l {
	case face.None:
		return colInk2
	case face.Quiet:
		return colInk3
	}
	if c, ok := laneColors[l]; ok {
		return c
	}
	return colInk2
}

var (
	nameSizes   = []float64{31, 28, 25}
	optionSizes = []float64{28, 25}
)

// session is session() in keys.mjs. Name is packed like packText. A key with no lane is drawn as quiet.
func (d *drawer) session(k face.Key) {
	lines, size := d.packText(k.Name, nameSizes)
	if k.StaleMin != nil {
		d.hatch()
		d.header(k.Head, strconv.Itoa(*k.StaleMin)+"m", colInk3, colInk2)
		d.name(lines, size, colInk3, 103, 90, 700, "name")
		d.stateLine("UNSURE", colInk3)
		return
	}
	lane := k.Lane
	if lane == face.None {
		lane = face.Quiet
	}
	col := laneColors[lane]
	waiting := lane == face.Turn || lane == face.Decide
	if lane == face.Decide {
		d.frame(col)
	}
	d.header(k.Head, k.HeadRight, rightColor(k.HeadRightLane), colInk2)
	if k.Busy && !d.hold {
		d.disc(126, 24, 5, laneColors[face.Work])
	}
	nameCol := colInk
	if lane == face.Quiet {
		nameCol = colInk3
	}
	d.name(lines, size, nameCol, 103, 90, 700, "name")
	d.stateLine(k.State, col)
	switch {
	case lane == face.Decide:
		d.edge(col, waitFrac(k.WaitMin), true)
	case lane == face.Quiet:
	case waiting:
		d.edge(col, waitFrac(k.WaitMin), true)
	default:
		d.edge(col, 1, false)
	}
}

// maxPips is how many check pips fit on a gate key (the seventh would run off the edge).
const maxPips = 6

// gate is gate() in keys.mjs: a command only you run, framed until a check refuses it.
func (d *drawer) gate(k face.Key) {
	refused := k.Refusal != ""
	col := laneColors[face.Decide]
	if refused {
		col = colInk3
	}
	refusalFits := refused && d.fits(k.Refusal, 21, 700, "refusal") // the JS measures the refusal first
	if !refused {
		d.frame(col)
	}
	d.header(k.Head, k.HeadRight, rightColor(k.HeadRightLane), colInk2)
	d.textIfFits(k.Verb, textX, 66, 31, col, 800, anchorStart, "gate-verb")
	refCol := colInk
	if refused {
		refCol = colInk3
	}
	d.textIfFits(k.Ref, textX, 99, 31, refCol, 700, anchorStart, "gate-ref")
	if refused {
		if refusalFits {
			d.c.text(k.Refusal, textX, 126, 21, laneColors[face.Stall], 700, anchorStart)
		}
	} else {
		for i, p := range k.Pips {
			if i >= maxPips {
				var rest []string
				for _, q := range k.Pips[maxPips:] {
					rest = append(rest, q.Name)
				}
				d.overflow("pips", strings.Join(rest, " "), 0, float64(len(k.Pips)-maxPips))
				break
			}
			c := colInk3
			if p.OK != nil {
				c = laneColors[face.Stall]
				if *p.OK {
					c = laneColors[face.OK]
				}
			}
			cx := float64(textX + 7 + i*20)
			if p.OK != nil {
				d.disc(cx, 119, 6, c)
			}
			d.ring(cx, 119, 6, 2.5, c)
		}
		d.edge(col, waitFrac(k.WaitMin), true)
	}
}

// usage is usage() in keys.mjs: the weekly percent with its reset, or the countdown while sessions are parked.
func (d *drawer) usage(k face.Key) {
	stall := laneColors[face.Stall]
	if k.Limited > 0 {
		d.header("LIMIT", "", colInk2, colInk2)
		d.textIfFits(k.BackIn, textX, 88, 46, colInk, 800, anchorStart, "limit")
		st := strconv.Itoa(k.Limited) + " WAIT"
		if k.Limited == 1 {
			st = "1 WAITS"
		}
		d.stateLine(st, stall)
		d.edge(stall, 1, false)
		return
	}
	if k.Pct == nil {
		d.header("WEEK", "", colInk2, colInk2)
		d.name([]string{"no", "feed"}, 31, colInk3, 103, 90, 700, "name")
		d.stateLine("OPT IN", colInk3)
		return
	}
	pct := *k.Pct
	frac := math.Min(1, float64(pct)/100)
	w := math.Max(5, jsRound(maxText*frac))
	col := laneColors[face.OK]
	if pct >= 90 {
		col = stall
	} else if pct >= 75 {
		col = laneColors[face.Turn]
	}
	right, pctCol := "", colInk
	if k.StaleMin != nil {
		right, pctCol = strconv.Itoa(*k.StaleMin)+"m", colInk3
	}
	d.header("WEEK", right, colInk3, colInk2)
	d.textIfFits(strconv.Itoa(pct)+"%", textX, 84, 48, pctCol, 800, anchorStart, "pct")
	var bg, bar path
	bg.roundRect(textX, 98, maxText, 9, 4.5, 4.5, false)
	bar.roundRect(textX, 98, w, 9, 4.5, 4.5, false)
	d.c.fill(&bg, colLine)
	d.c.fill(&bar, col)
	d.textIfFits(k.Resets, textX, 129, 21, colInk2, 600, anchorStart, "usage-sub")
}

// object is object() in keys.mjs: anything in a session's world, or a verb. Without a state the name sits lower.
func (d *drawer) object(k face.Key) {
	col := colInk2
	if c, ok := laneColors[k.Lane]; ok {
		col = c
	}
	lines, size := d.packText(k.Name, nameSizes)
	if k.Framed {
		d.frame(col)
	}
	d.header(k.Head, k.HeadRight, rightColor(k.HeadRightLane), colInk2)
	if k.State != "" {
		d.name(lines, size, colInk, 103, 90, 700, "name")
		d.stateLine(k.State, col)
	} else {
		d.name(lines, size, colInk, 106, 92, 700, "name")
	}
	if k.Lane != face.None && !k.Framed {
		d.edge(col, 1, false)
	}
}

// option is option() in keys.mjs: the recommended option carries a ring; the chosen one is filled and framed.
func (d *drawer) option(k face.Key) {
	turn := laneColors[face.Turn]
	lines, size := d.packText(k.Name, optionSizes)
	if k.Chosen {
		var p path
		p.roundRect(6, 6, 132, 132, 13, 13, false)
		d.c.fill(&p, colChosen)
		d.frame(turn)
	}
	numCol, nameCol := colInk2, colInk
	if k.Chosen {
		numCol, nameCol = turn, turn
	}
	d.c.text(strconv.Itoa(k.N), textX, 31, 22, numCol, 700, anchorStart)
	if k.Rec && !d.hold {
		d.ring(121, 24, 9, 3, laneColors[face.OK])
	}
	d.name(lines, size, nameCol, 112, 98, 700, "name")
}

// textLines is the Text kind: up to 4 lines of running text, 21 px Demi Bold, from baseline 34 every 28 px, as
// textKeys() in layout.mjs draws the keys after the first. Lines that do not fit are recorded and left out.
func (d *drawer) textLines(k face.Key) {
	lines := k.Lines
	if len(lines) == 0 && k.Name != "" {
		lines = d.wrap(k.Name)
	}
	for j, l := range lines {
		if j >= 4 {
			d.overflow("dropped lines", l, 21, 0)
			continue
		}
		if j == 0 && d.hold && Advance(l, 21, 600) > maxText-(Advance(holdWord, 21, 700)+8) {
			d.fits(l, 21, 600, "text") // records it only if it does not fit at all
			continue
		}
		d.textIfFits(l, textX, 34+float64(j)*28, 21, colInk2, 600, anchorStart, "text")
	}
}

// wrap breaks running text into at most 4 lines the way textKeys() does; words left over are recorded.
func (d *drawer) wrap(text string) []string {
	words := splitSpace(text)
	var lines []string
	i := 0
	for len(lines) < 4 && i < len(words) {
		line := ""
		for i < len(words) {
			cand := words[i]
			if line != "" {
				cand = line + " " + words[i]
			}
			if Advance(cand, 21, 600) > maxText {
				break
			}
			line = cand
			i++
		}
		if line == "" { // a single word wider than the key: on its own line, which will not fit
			line = words[i]
			i++
		}
		lines = append(lines, line)
	}
	if i < len(words) {
		d.overflow("dropped words", strings.Join(words[i:], " "), 0, 0)
	}
	return lines
}

// big is the GATES and NEXT style of layout.mjs (gatesKey, nextKey): header, a number set at 58 px Heavy (or a word
// at 31 px Heavy), and a state word. Framed: the number is bright and the frame and state take the lane's colour.
// Unframed: the number is grey. Stale: everything grey and no frame.
func (d *drawer) big(k face.Key) {
	stale := k.StaleMin != nil
	headCol, stCol := colInk2, colInk3
	if stale {
		headCol = colInk3
	} else if c, ok := laneColors[k.Lane]; ok && k.Lane != face.Quiet {
		stCol = c
	}
	if k.Framed && !stale {
		d.frame(stCol)
	}
	d.header(k.Head, k.HeadRight, rightColor(k.HeadRightLane), headCol)
	sizes, y := bigWordSizes, 92.0
	if isNumber(k.Name) {
		sizes, y = bigNumberSizes, 96
	}
	nameCol := colInk3
	if (k.Framed || k.Bright) && !stale {
		nameCol = colInk
	}
	drawn := false
	for _, sz := range sizes {
		if Advance(k.Name, sz, 800) <= maxText+0.5 {
			d.c.text(k.Name, textX, y, sz, nameCol, 800, anchorStart)
			drawn = true
			break
		}
	}
	if !drawn {
		d.fits(k.Name, sizes[len(sizes)-1], 800, "big") // records it
	}
	d.stateLine(k.State, stCol)
}

// Sizes a Big key tries in turn: a number is set at 58 px when it fits (GATES 3), a word at 31.
var (
	bigNumberSizes = []float64{58, 46, 31}
	bigWordSizes   = []float64{31, 28, 25}
)

func isNumber(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// Brightness of the Dim and Away states, as a factor on every colour value (0.5 of an sRGB value reads as about
// half as bright).
const (
	dimLevel  = 0.5
	awayLevel = 0.3
)

// keyLane is the lane whose colour the away face and the countdown ring show: the key's own lane, else the colour its
// kind shows (a gate is a decision until a check refuses it; usage is red at a limit or from 90%, amber from 75%,
// else green).
func keyLane(k face.Key) face.Lane {
	if k.Lane != face.None {
		return k.Lane
	}
	switch k.Kind {
	case face.Gate:
		if k.Refusal == "" {
			return face.Decide
		}
	case face.Usage:
		switch {
		case k.Limited > 0:
			return face.Stall
		case k.Pct == nil:
		case *k.Pct >= 90:
			return face.Stall
		case *k.Pct >= 75:
			return face.Turn
		default:
			return face.OK
		}
	}
	return face.None
}

// away is the away face: no text, only the lane colour as one plain glyph, the frame for a decision and a filled
// circle for anything else. A key whose data is stale shows a hollow grey circle, as its state is not known. The
// caller lowers the brightness afterwards.
func (d *drawer) away(k face.Key) {
	if k.Kind == face.Blank {
		return
	}
	if k.StaleMin != nil {
		d.ring(72, 72, 16, 4, colInk3)
		return
	}
	lane := keyLane(k)
	col, ok := laneColors[lane]
	if !ok {
		return
	}
	if lane == face.Decide || k.Framed {
		d.frame(col)
		return
	}
	d.disc(72, 72, 18, col)
}

// countdown draws the Ring state on the frame's own path: a dark track all the way round (it covers a decision
// frame, so the frame itself seems to drain) and the part still left in the lane colour, from the top centre
// clockwise. 1 is a full frame, 0 the bare track.
func (d *drawer) countdown(frac float64, lane face.Lane) {
	col, ok := laneColors[lane]
	if !ok {
		col = colInk2
	}
	d.frameShape(colLine)
	d.frameBand(0, frac, col)
}

// frameBand draws a stretch of the frame's own path: from from, a share of the way round from the top centre
// clockwise, for length, a share, going on past the top centre. The countdown's part still left, a progress ring's
// part done and a loading stretch are each one.
func (d *drawer) frameBand(from, length float64, col color.NRGBA) {
	if length <= 0 {
		return
	}
	if length >= 1 {
		d.frameShape(col)
		return
	}
	if from = math.Mod(from, 1); from < 0 {
		from++
	}
	if from+length > 1 { // past the top centre: the rest from the start
		d.frameBand(0, from+length-1, col)
		length = 1 - from
	}
	const (
		lo, hi = 3.5, 140.5 // the frame's centre line
		rad    = 15.0
		half   = 3.5 // half the stroke width
	)
	straight := hi - lo - 2*rad
	arc := rad * math.Pi / 2
	total := 4*straight + 4*arc
	// The centre line from the top centre, clockwise: half the top edge, then four times a corner and an edge.
	type piece struct {
		length       float64
		x, y, dx, dy float64 // a straight piece: start and direction
		cx, cy, a0   float64 // a corner: centre and start angle
		corner       bool
	}
	pieces := []piece{{length: straight / 2, x: 72, y: lo, dx: 1}}
	corners := [4][3]float64{{hi - rad, lo + rad, -math.Pi / 2}, {hi - rad, hi - rad, 0}, {lo + rad, hi - rad, math.Pi / 2}, {lo + rad, lo + rad, math.Pi}}
	edges := [4][4]float64{{hi, lo + rad, 0, 1}, {hi - rad, hi, -1, 0}, {lo, hi - rad, 0, -1}, {lo + rad, lo, 1, 0}}
	for i := 0; i < 4; i++ {
		pieces = append(pieces, piece{length: arc, cx: corners[i][0], cy: corners[i][1], a0: corners[i][2], corner: true})
		l := straight
		if i == 3 {
			l = straight / 2
		}
		pieces = append(pieces, piece{length: l, x: edges[i][0], y: edges[i][1], dx: edges[i][2], dy: edges[i][3]})
	}
	// Points on the centre line with their outward normals: piece ends, and every half pixel round the corners.
	type pt struct{ x, y, nx, ny float64 }
	var pts []pt
	start, end, pos := from*total, (from+length)*total, 0.0
	for _, p := range pieces {
		if a, b := math.Max(start, pos), math.Min(end, pos+p.length); b > a {
			s, l := a-pos, b-a // where in the piece the stretch starts, and how much of it it takes
			if p.corner {
				n := int(math.Ceil(l/0.5)) + 1
				for i := 0; i < n; i++ {
					a := p.a0 + (s+l*float64(i)/float64(n-1))/rad
					c, sn := math.Cos(a), math.Sin(a)
					pts = append(pts, pt{p.cx + rad*c, p.cy + rad*sn, c, sn})
				}
			} else {
				nx, ny := p.dy, -p.dx // the outward normal of a clockwise path on screen
				pts = append(pts, pt{p.x + p.dx*s, p.y + p.dy*s, nx, ny}, pt{p.x + p.dx*(s+l), p.y + p.dy*(s+l), nx, ny})
			}
		}
		pos += p.length
	}
	var band path
	for i, q := range pts {
		if i == 0 {
			band.moveTo(q.x+q.nx*half, q.y+q.ny*half)
		} else {
			band.lineTo(q.x+q.nx*half, q.y+q.ny*half)
		}
	}
	for i := len(pts) - 1; i >= 0; i-- {
		q := pts[i]
		band.lineTo(q.x-q.nx*half, q.y-q.ny*half)
	}
	band.close()
	d.c.fill(&band, col)
}

// holdFill is withFill() in layout.mjs: the key fills from the bottom in the decision colour at 38% while it is held.
func (d *drawer) holdFill(frac float64) {
	h := jsRound(keySize * frac)
	col := laneColors[face.Decide]
	col.A = 97 // opacity .38
	d.c.fillRect(0, keySize-h, keySize, h, col)
	d.c.text(holdWord, 131, 31, 21, colInk, 700, anchorEnd)
}

// flash shows a short word after a press over the whole key: the key's header, the word in green (FlashOK) or red,
// and a full bottom edge in the same colour. The JS draws no flash; this face is new.
func (d *drawer) flash(k face.Key) {
	col := laneColors[face.Stall]
	if k.FlashOK {
		col = laneColors[face.OK]
	}
	d.c.fillRect(0, 0, keySize, keySize, colBlack)
	if k.Head != "" && Advance(k.Head, 22, 600) <= maxText {
		d.c.text(k.Head, textX, 31, 22, colInk2, 600, anchorStart)
	}
	words := strings.Split(k.Flash, " ")
	lines, size, used, ok := Pack(words, nameSizes, 800, maxText)
	if !ok || used < len(words) {
		d.overflow("flash", k.Flash, 0, 0)
	}
	if ok {
		d.name(lines, size, col, 106, 92, 800, "flash")
	}
	d.bar(col, 1, false)
}

// Limits that keep absurd input from overflowing: numbers are clamped, text is cut to maxInput bytes before layout
// (anything that long never fits and is recorded as dropped words or an overflow anyway).
const (
	maxInput    = 1000
	maxLines    = 64
	maxPipInput = 64
	maxStale    = 99999
)

// clipText bounds a string and drops the characters that are invisible or change the direction of text: controls,
// zero-width marks, bidi overrides and isolates, tag characters. Text read from transcripts and PR titles cannot
// hide or reorder what a key says. Tabs and line breaks become spaces.
func clipText(s string) string {
	if !plainASCII(s) {
		if len(s) > 4*maxInput {
			s = s[:4*maxInput] // bound the work; the cut below lands on a whole character
		}
		s = strings.Map(func(r rune) rune {
			switch {
			case r == '\t', r == '\n', r == '\r', r == '\v', r == '\f':
				return ' '
			case hiddenRune(r):
				return -1
			}
			return r
		}, s)
	}
	if len(s) <= maxInput {
		return s
	}
	cut := maxInput
	for cut > 0 && !utf8Start(s[cut]) {
		cut--
	}
	return s[:cut]
}

func utf8Start(b byte) bool { return b&0xc0 != 0x80 }

func plainASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c < 0x20 || c >= 0x7f {
			return false
		}
	}
	return true
}

// hiddenRune reports characters a reader cannot see that can still change what text appears to say.
func hiddenRune(r rune) bool {
	switch {
	case r < 0x20, r == 0x7f, r >= 0x80 && r <= 0x9f: // C0 and C1 controls
		return true
	case r >= 0x200b && r <= 0x200f: // zero-width space, joiners, direction marks
		return true
	case r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069: // bidi embeddings, overrides, isolates
		return true
	case r >= 0x2060 && r <= 0x2064, r == 0xfeff: // word joiner, invisible operators, byte order mark
		return true
	case r >= 0xfff9 && r <= 0xfffb, r >= 0xe0000 && r <= 0xe007f: // annotation marks, tag characters
		return true
	}
	return false
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func knownLane(l face.Lane) face.Lane {
	if _, ok := laneColors[l]; ok {
		return l
	}
	return face.None
}

// sanitize returns a copy of k with every number in range and every text field of bounded length. The caller's
// pointers and slices are not changed.
func sanitize(k face.Key) face.Key {
	for _, s := range []*string{&k.Head, &k.HeadRight, &k.Name, &k.State, &k.Verb, &k.Ref, &k.Refusal, &k.Resets, &k.BackIn, &k.Flash, &k.Icon, &k.Mark, &k.Age, &k.Badge, &k.Reading} {
		*s = clipText(*s)
	}
	if len(k.Colors) > maxColors { // a palette is a few colours; a colour is 7 characters, so longer ones are not colours
		k.Colors = k.Colors[:maxColors]
	}
	if len(k.Bars) > 0 {
		bars := append([]face.Bar(nil), k.Bars...)
		for i := range bars {
			bars[i].Label, bars[i].Reading = clipText(bars[i].Label), clipText(bars[i].Reading)
			bars[i].Pct, bars[i].Lane = clampInt(bars[i].Pct, 0, 100), knownLane(bars[i].Lane)
		}
		k.Bars = bars
	}
	if len(k.Lines) > 0 {
		n := len(k.Lines)
		if n > maxLines {
			n = maxLines
		}
		lines := make([]string, n)
		for i := range lines {
			lines[i] = clipText(k.Lines[i])
		}
		k.Lines = lines
	}
	if len(k.Pips) > maxPipInput {
		k.Pips = k.Pips[:maxPipInput]
	}
	for i := range k.Pips {
		if len(k.Pips[i].Name) > maxInput {
			pips := append([]face.Pip(nil), k.Pips...)
			for j := range pips {
				pips[j].Name = clipText(pips[j].Name)
			}
			k.Pips = pips
			break
		}
	}
	if k.WaitMin != nil {
		if math.IsNaN(*k.WaitMin) {
			k.WaitMin = nil
		} else {
			v := *k.WaitMin
			k.WaitMin = &v
		}
	}
	if k.StaleMin != nil {
		v := clampInt(*k.StaleMin, 0, maxStale)
		k.StaleMin = &v
	}
	if k.Pct != nil {
		v := clampInt(*k.Pct, 0, 100)
		k.Pct = &v
	}
	k.Limited = clampInt(k.Limited, 0, 99)
	k.N = clampInt(k.N, 0, 99)
	if k.Ring != nil {
		if math.IsNaN(*k.Ring) {
			k.Ring = nil
		} else {
			v := math.Max(0, math.Min(1, *k.Ring))
			k.Ring = &v
		}
	}
	if math.IsNaN(k.HoldFill) {
		k.HoldFill = 0
	}
	k.HoldFill = math.Max(0, math.Min(1, k.HoldFill))
	if k.Progress != nil {
		if math.IsNaN(*k.Progress) {
			k.Progress = nil
		} else {
			v := math.Max(0, math.Min(1, *k.Progress))
			k.Progress = &v
		}
	}
	if math.IsNaN(k.Phase) || math.IsInf(k.Phase, 0) {
		k.Phase = 0
	}
	if math.IsNaN(k.SlidePhase) || math.IsInf(k.SlidePhase, 0) {
		k.SlidePhase = 0
	}
	for _, p := range []*float64{&k.WarnAt, &k.AlertAt} {
		if math.IsNaN(*p) {
			*p = 0
		}
		*p = math.Max(0, math.Min(1, *p))
	}
	k.Levels, k.Peaks = shares(k.Levels), shares(k.Peaks)
	if k.Kind == face.Levels { // a Picture's Col and Row are its own (Span)
		k.Wide, k.Tall = clampInt(k.Wide, 1, 5), clampInt(k.Tall, 1, 3)
		k.Col, k.Row = clampInt(k.Col, 0, k.Wide-1), clampInt(k.Row, 0, k.Tall-1)
	}
	k.Lane = knownLane(k.Lane)
	k.HeadRightLane = knownLane(k.HeadRightLane)
	return k
}

// shares returns a copy of vs, each from 0 to 1 (not a number is 0), at most maxLevels + 1 of them: one more than a
// block draws, so the renderer can say some were left out.
func shares(vs []float64) []float64 {
	if len(vs) == 0 {
		return vs
	}
	out := append([]float64(nil), vs[:min(len(vs), maxLevels+1)]...)
	for i, v := range out {
		if math.IsNaN(v) {
			v = 0
		}
		out[i] = math.Max(0, math.Min(1, v))
	}
	return out
}

// tileRing says whether a Tile draws a gauge round its frame: its Progress, or a stretch travelling round while it is
// Loading. A countdown (Ring) takes the frame first.
func tileRing(k face.Key) bool {
	return k.Kind == face.Tile && k.Ring == nil && (k.Progress != nil || k.Loading)
}

// Draw renders one key as a 144 x 144 PNG and returns the overflows: text that did not fit and was left out. It never
// panics; it is safe to call from several goroutines.
func Draw(k face.Key) (pngData []byte, overflow []face.Overflow) { return DrawAt(k, keySize) }

// DevicePixels is the side of a Stream Deck MK.2's key in its own pixels. Keys are drawn at twice that (keySize), the
// size the Stream Deck app asks plugins for, and sent at it when the deck is one of those: the app scaled every
// picture down itself, and a quarter of the pixels cost a quarter of the work to compress and send (review of
// 2026-12-12: at 120 frames a second an equalizer page sent 1,200 pictures a second).
const DevicePixels = keySize / 2

// DrawAt draws key k as Draw does, as a PNG px pixels square: keySize, or DevicePixels, each pixel then the mean of
// the four it covers.
func DrawAt(k face.Key, px int) (pngData []byte, overflow []face.Overflow) {
	img, of := drawImage(k)
	if px == DevicePixels {
		img = halve(img)
	}
	return encodePNG(img), of
}

// halve is a picture at half its size, each pixel the mean of the four it covers.
func halve(src *image.RGBA) *image.RGBA {
	w, h := src.Rect.Dx()/2, src.Rect.Dy()/2
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		a := src.Pix[2*y*src.Stride:]
		b := src.Pix[(2*y+1)*src.Stride:]
		o := dst.Pix[y*dst.Stride:]
		for x := 0; x < w; x++ {
			i, j := 8*x, 4*x
			for c := 0; c < 4; c++ {
				o[j+c] = uint8((int(a[i+c]) + int(a[i+4+c]) + int(b[i+c]) + int(b[i+4+c]) + 2) >> 2) // #nosec G115 -- the mean of four bytes is at most 255
			}
		}
	}
	return dst
}

func drawImage(k face.Key) (img *image.RGBA, overflow []face.Overflow) {
	d := &drawer{c: newCanvas()}
	defer func() {
		if r := recover(); r != nil { // a bug, not an input problem: report it as an overflow so tests fail
			img = newCanvas().img
			overflow = []face.Overflow{{Where: "panic", Text: fmt.Sprint(r)}}
		}
	}()
	k = sanitize(k)
	d.hold = k.HoldFill > 0
	d.ringOn = k.Ring != nil || tileRing(k)
	if err := FontError(); err != nil {
		d.overflow("font", err.Error(), 0, 0)
	}
	switch {
	case k.Kind < face.Blank || k.Kind > face.Levels:
		d.overflow("kind", strconv.Itoa(int(k.Kind)), 0, 0)
	case k.Away:
		d.away(k)
	case k.Console && (k.Kind == face.Tile || k.Kind == face.Chat || k.Kind == face.Flat || k.Kind == face.Count || k.Kind == face.Meter && len(k.Bars) > 0 && len(k.Bars) <= 2):
		d.consoleKey(k)
	case k.Kind == face.Session:
		d.session(k)
	case k.Kind == face.Gate:
		d.gate(k)
	case k.Kind == face.Usage:
		d.usage(k)
	case k.Kind == face.Object:
		d.object(k)
	case k.Kind == face.Option:
		d.option(k)
	case k.Kind == face.Text:
		d.textLines(k)
	case k.Kind == face.Big:
		d.big(k)
	case k.Kind == face.Tile:
		d.tile(k)
	case k.Kind == face.Chat:
		d.chat(k)
	case k.Kind == face.Count:
		d.count(k)
	case k.Kind == face.Meter:
		d.meter(k)
	case k.Kind == face.Flat:
		d.flat(k)
	case k.Kind == face.Picture:
		d.picture(k)
	case k.Kind == face.Dial:
		d.dial(k)
	case k.Kind == face.Levels:
		d.levels(k)
	}
	if k.Tick > 0 && !k.Away {
		d.tick(k.Tick)
	}
	if k.Ring != nil {
		d.countdown(*k.Ring, keyLane(k))
	}
	if tileRing(k) && !k.Away && k.HoldFill == 0 {
		d.progressRing(k)
	}
	level := 1.0
	if k.Away {
		level = awayLevel
	}
	// Console locks and zero counts set their own text contrast.
	if k.Dim && k.Kind != face.Count && !(k.Console && k.Kind == face.Flat && k.Icon != "") {
		level *= dimLevel
	}
	if level < 1 && !inlineAnswer(k) { // the press overlays below stay at full brightness: they answer a press, and
		// so does a key answering in place (a seen chat that was dim)
		d.c.scale(level)
	}
	if k.HoldFill > 0 && !isTileKind(k.Kind) { // the new styles draw their own hold (tile's rise)
		d.holdFill(k.HoldFill)
	}
	switch {
	case k.Flash == "" || inlineAnswer(k): // a key answering in place drew its answer itself
	case isTileKind(k.Kind):
		d.tileFlash(k)
	default:
		d.flash(k)
	}
	seen := map[rune]bool{}
	for _, r := range d.c.missing { // characters no font has were left out of the text they were in
		if !seen[r] {
			seen[r] = true
			d.overflow("glyph", string(r), 0, 0)
		}
	}
	return d.c.img, d.of
}

// tick draws the liveness square: it steps between two places, one per good read, so a frozen deck shows as a square
// that stopped moving.
func (d *drawer) tick(at int) {
	x := 123.0
	if at%2 == 0 {
		x = 111
	}
	d.c.fillRect(x, 14, 8, 8, colInk2)
}

type bufferPool struct{ p sync.Pool }

func (b *bufferPool) Get() *png.EncoderBuffer {
	v, _ := b.p.Get().(*png.EncoderBuffer)
	return v
}
func (b *bufferPool) Put(e *png.EncoderBuffer) { b.p.Put(e) }

var encoder = png.Encoder{CompressionLevel: png.BestSpeed, BufferPool: &bufferPool{}}

func encodePNG(img *image.RGBA) []byte {
	var buf bytes.Buffer
	if err := encoder.Encode(&buf, img); err != nil {
		return nil
	}
	return buf.Bytes()
}
