package render

import (
	"image/color"
	"math"
	"strconv"
	"strings"

	"github.com/topazoo/deckd/internal/face"
)

// The gauges of 2026-12-12 (note 167: loading bars and gauges any extension can draw from its own state, customizable
// per note 168, vertical bars across several keys per note 170): a Meter's title, reading and bar, a Dial's arc, a
// Tile's progress round its frame, and Levels' vertical bars. A gauge takes the key's colour, turns amber at WarnAt and
// red at AlertAt, and takes GaugeColor in place of the key's when one is given.

// keyGap is the gap between two keys in a key's own pixels, as package pictures and the preview have it: what a
// block of keys hides of the gauge drawn across it.
const keyGap = 18.0

// maxLevels is the most bars a Levels block draws; more are left out. maxColors is the most colours a gauge blends.
const (
	maxLevels = 64
	maxColors = 8
)

// gaugeValue is how full a Meter or a Dial is, from 0 to 1; false while it has no value (Loading, or no Pct).
func gaugeValue(k face.Key) (float64, bool) {
	if k.Loading || k.Pct == nil {
		return 0, false
	}
	return float64(*k.Pct) / 100, true
}

// gaugeInk is the colour of a gauge's bar, arc or ring and its reading on a key of tone t whose accent is accent, at
// value (has false while it has none): red at or above AlertAt, amber at or above WarnAt, else its Colors at the
// value, else the accent. On a filled key (amber: needs you; red: broken) the fill already says the state, so the
// gauge keeps the key's ink.
func gaugeInk(k face.Key, t tone, accent color.NRGBA, value float64, has bool) color.NRGBA {
	if t == toneLit || t == toneBad {
		return accent
	}
	if c, ok := levelInk(k, value, has); ok {
		return c
	}
	if c, ok := paletteOf(k.Colors).at(value); ok {
		return c
	}
	return accent
}

// palette is a gauge's own colours from empty to full.
type palette []color.NRGBA

// paletteOf reads a gauge's Colors, leaving out any that is not "#rrggbb".
func paletteOf(stops []string) palette {
	var p palette
	for _, s := range stops {
		if c, ok := parseHexColor(s); ok {
			p = append(p, c)
		}
	}
	return p
}

// at is the palette's colour at v, from 0 to 1, blended between the two colours either side of it; false for an
// empty palette.
func (p palette) at(v float64) (color.NRGBA, bool) {
	switch len(p) {
	case 0:
		return color.NRGBA{}, false
	case 1:
		return p[0], true
	}
	if math.IsNaN(v) {
		v = 0
	}
	f := math.Max(0, math.Min(1, v)) * float64(len(p)-1)
	i := min(int(f), len(p)-2)
	f -= float64(i)
	a, b := p[i], p[i+1]
	mix := func(x, y uint8) uint8 { return uint8(float64(x) + (float64(y)-float64(x))*f + 0.5) }
	return color.NRGBA{R: mix(a.R, b.R), G: mix(a.G, b.G), B: mix(a.B, b.B), A: 0xff}, true
}

// dimmed is c at a share of its brightness, on black: an LED meter's blocks that are not lit.
func dimmed(c color.NRGBA, share float64) color.NRGBA {
	m := func(x uint8) uint8 { return uint8(float64(x)*share + 0.5) }
	return color.NRGBA{R: m(c.R), G: m(c.G), B: m(c.B), A: 0xff}
}

// levelInk is red or amber for a value at or above the key's AlertAt or WarnAt; false below both.
func levelInk(k face.Key, value float64, has bool) (color.NRGBA, bool) {
	switch {
	case !has:
	case k.AlertAt > 0 && value >= k.AlertAt:
		return tRedInk, true
	case k.WarnAt > 0 && value >= k.WarnAt:
		return tAmber, true
	}
	return color.NRGBA{}, false
}

// laneInkOf is the ink a lane gives a gauge's figure and bar on a grey key; false for a lane that gives none.
func laneInkOf(l face.Lane) (color.NRGBA, bool) {
	switch l {
	case face.Warn, face.Turn, face.Decide:
		return tAmber, true
	case face.Notice, face.Stall:
		return tRedInk, true
	case face.OK:
		return tGreen, true
	case face.Work:
		return tBlue, true
	}
	return color.NRGBA{}, false
}

// parseHexColor reads "#rrggbb"; anything else is not a colour.
func parseHexColor(s string) (color.NRGBA, bool) {
	if len(s) != 7 || s[0] != '#' {
		return color.NRGBA{}, false
	}
	v, err := strconv.ParseUint(s[1:], 16, 32)
	if err != nil {
		return color.NRGBA{}, false
	}
	return hex(uint32(v)), true
}

// gaugeReading is what a gauge shows large: its Reading, else its percent; nothing while Loading without a Reading,
// or with no Pct.
func gaugeReading(k face.Key) string {
	if r := strings.ToUpper(strings.TrimSpace(k.Reading)); r != "" {
		return r
	}
	if k.Loading || k.Pct == nil {
		return ""
	}
	return strconv.Itoa(*k.Pct) + "%"
}

// slideStretch is where a Loading bar's or dial's stretch is at phase: a third of the way long, gliding from one end
// to the other and back once a turn, slowest at the ends.
func slideStretch(phase float64) (from, length float64) {
	const l = 0.34
	t := math.Mod(phase, 1)
	if t < 0 {
		t++
	}
	if t *= 2; t > 1 {
		t = 2 - t
	}
	t = t * t * (3 - 2*t)
	return t * (1 - l), l
}

// gaugeBar draws a track w by h at x, y and its fill in ink: Pct of it from the left, or while Loading a stretch that
// slides along it.
func (d *drawer) gaugeBar(x, y, w, h float64, pct *int, loading bool, phase float64, ink color.NRGBA) {
	r := h / 2
	var track path
	track.roundRect(x, y, w, h, r, r, false)
	d.c.fill(&track, tTrack)
	from, length := 0.0, 0.0
	switch {
	case loading:
		from, length = slideStretch(phase)
	case pct != nil:
		length = float64(*pct) / 100
	}
	if fw := w * length; fw > 0 {
		rr := math.Min(r, fw/2)
		var fill path
		fill.roundRect(x+w*from, y, fw, h, rr, rr, false)
		d.c.fill(&fill, ink)
	}
}

// gaugeTitle draws a gauge's title at the top left, clear of the corner mark when there is one, and says whether
// there was a title.
func (d *drawer) gaugeTitle(title, mark string, col color.NRGBA) bool {
	if title = strings.ToUpper(strings.TrimSpace(title)); title == "" {
		return false
	}
	room := 130.0 // to 14 px from the right edge
	if mark != "" {
		room = 105 // clear of the corner mark (x 109)
	}
	for _, sz := range []float64{21, 19, 17} {
		if 14+Advance(title, sz, fontLabel) <= room {
			d.c.text(title, 14, 31, sz, col, fontLabel, anchorStart)
			return true
		}
	}
	d.overflow("words", title, 17, 14+Advance(title, 17, fontLabel)-room)
	return true
}

// bottomLine draws a gauge's small line centred at the bottom of the key.
func (d *drawer) bottomLine(s string, col color.NRGBA) {
	if s = strings.ToUpper(strings.TrimSpace(s)); s == "" {
		return
	}
	for _, sz := range []float64{20, 19, 17} {
		if adv := Advance(s, sz, fontLabel); adv <= stateW {
			d.c.text(s, 72-adv/2, 144-11-sz+0.712*sz, sz, col, fontLabel, anchorStart)
			return
		} else if sz == 17 {
			d.overflow("state", s, sz, adv-stateW)
		}
	}
}

// fitCenter draws s centred on x = 72 with its baseline at y, at the first of sizes it fits at in w; otherwise it
// records an overflow and draws nothing.
func (d *drawer) fitCenter(s string, y float64, sizes []float64, col color.NRGBA, font int, w float64, where string) {
	for _, sz := range sizes {
		if Advance(s, sz, font) <= w {
			d.c.text(s, 72-Advance(s, sz, font)/2, y, sz, col, font, anchorStart)
			return
		}
	}
	last := sizes[len(sizes)-1]
	d.overflow(where, s, last, Advance(s, last, font)-w)
}

// dial is a gauge drawn as an arc: three quarters of a circle, open at the bottom, filled clockwise from its lower
// left end as far as Pct (a stretch sliding along it while Loading), the reading in its middle and the title under it.
func (d *drawer) dial(k face.Key) {
	t := toneOf(k.Lane)
	accent, wordCol, _ := d.background(t, false)
	if k.HoldFill > 0 {
		d.holdFrame(k, accent, wordCol)
		return
	}
	v, has := gaugeValue(k)
	ink := gaugeInk(k, t, accent, v, has)
	const cx, cy, r, w = 72.0, 68.0, 46.0, 10.0
	d.arcBand(cx, cy, r, w, 0, 1, tTrack)
	from, length := 0.0, v
	if k.Loading {
		from, length = slideStretch(k.SlidePhase)
	}
	if length > 0 {
		d.arcBand(cx, cy, r, w, from, from+length, ink)
	}
	if rd := gaugeReading(k); rd != "" {
		d.fitCenter(rd, cy+12, []float64{34, 30, 26, 22}, ink, fontNumber, 2*(r-w)-4, "reading")
	}
	d.bottomLine(firstNonEmptyStr(k.Name, k.State), wordCol) // the gap under the arc
	d.mark(k.Mark, wordCol)
}

// arcBand fills a dial's arc of radius r and width w round (cx, cy), from share from to share to of its sweep (three
// quarters of a circle from the lower left, over the top), with round ends, as one path. Stroking it measured every
// pixel's distance to every segment: a dial took about 200 ms to draw where a meter takes half a millisecond, and a
// moving dial held up the deck (review of PR 62, 2026-12-12).
func (d *drawer) arcBand(cx, cy, r, w, from, to float64, col color.NRGBA) {
	const start, sweep = 135.0, 270.0 // degrees on screen (0 is right, 90 down)
	n := max(int(math.Ceil((to-from)*sweep/2))+1, 2)
	at := func(i int) float64 { return (start + (from+(to-from)*float64(i)/float64(n-1))*sweep) * math.Pi / 180 }
	half := w / 2
	// endCap adds a half circle round the arc's centre line at angle a, from its outside (turn 0) to its inside (turn
	// pi), going forward (the end) or, from pi to 2 pi, back (the start).
	endCap := func(p *path, a, t0, t1 float64) {
		ux, uy := math.Cos(a), math.Sin(a) // outward
		tx, ty := -uy, ux                  // forward along the arc
		ccx, ccy := cx+r*ux, cy+r*uy
		const steps = 12
		for i := 1; i <= steps; i++ {
			t := t0 + (t1-t0)*float64(i)/steps
			p.lineTo(ccx+half*(math.Cos(t)*ux+math.Sin(t)*tx), ccy+half*(math.Cos(t)*uy+math.Sin(t)*ty))
		}
	}
	var p path
	for i := 0; i < n; i++ { // the outside, start to end
		a := at(i)
		x, y := cx+(r+half)*math.Cos(a), cy+(r+half)*math.Sin(a)
		if i == 0 {
			p.moveTo(x, y)
		} else {
			p.lineTo(x, y)
		}
	}
	endCap(&p, at(n-1), 0, math.Pi)
	for i := n - 1; i >= 0; i-- { // the inside, end to start
		a := at(i)
		p.lineTo(cx+(r-half)*math.Cos(a), cy+(r-half)*math.Sin(a))
	}
	endCap(&p, at(0), math.Pi, 2*math.Pi)
	p.close()
	d.c.fill(&p, col)
}

// toneInks are the colours a tone gives a gauge drawn on black (Levels), where no fill says the state: its accent and
// its words.
func toneInks(t tone) (accent, words color.NRGBA) {
	switch t {
	case toneWork:
		return tBlue, tInk
	case toneGood:
		return tGreen, tGreen
	case toneLit, toneWarn:
		return tAmber, tInk
	case toneBad, toneNotice:
		return tRedInk, tInk
	}
	return tInk, tInk
}

// progressRing draws a Tile's gauge round its frame: a dark track, then the part done from the top centre clockwise,
// or while Loading a quarter of the way round, travelling once a turn, in the gauge's colour.
func (d *drawer) progressRing(k face.Key) {
	t := toneOf(k.Lane)
	accent, _ := toneInks(t)
	if t == toneLit {
		accent = tInkDark
	}
	v, has := 0.0, k.Progress != nil && !k.Loading
	if has {
		v = *k.Progress
	}
	ink := gaugeInk(k, t, accent, v, has)
	if t == toneLit { // on amber the dark track would hide the dark part done: the hold bar's darker amber instead
		d.frameShape(holdTrack)
	} else {
		d.frameShape(colLine)
	}
	if k.Loading {
		d.frameBand(k.SlidePhase, 0.25, ink)
		return
	}
	d.frameBand(0, v, ink)
}

// levels draws this key's part of a block of vertical bars on black, Wide by Tall keys. Each key column of the block
// holds an even share of the bars, whole, so the gaps between keys fall between bars. A bar takes, at every height,
// the colour of its Colors there (green to red, as an equalizer's), else the key's; amber from WarnAt and red from
// AlertAt, as a VU meter's. A solid bar runs on behind the gaps between keys, which hide what falls under them, as a
// picture does; Segments stacks it of blocks that each key holds whole, lit up to the bar's height and dim above it.
// A peak is a short cap (a lit block). The block's top left key carries its title, its bottom row's middle key the line
// under the bars, and its top right key the mark.
// dev is v on the nearest whole device pixel, and devDown on the one at or below it: keys are drawn at twice a Stream
// Deck MK.2's pixels (DevicePixels), so an edge on an odd pixel fell half way across one of the device's and was
// blurred when the picture was halved. A levels key's bars, blocks and peaks stand on whole device pixels, which also
// lets the canvas fill them without its rasterizer (solidRect).
func dev(v float64) float64     { return math.Round(v/2) * 2 }
func devDown(v float64) float64 { return math.Floor(v/2) * 2 }

func (d *drawer) levels(k face.Key) {
	d.c.fillRect(0, 0, keySize, keySize, colBlack)
	wide, tall := max(k.Wide, 1), max(k.Tall, 1)
	const step = keySize + keyGap // one key and the gap after it
	t := toneOf(k.Lane)
	accent, wordCol := toneInks(t)
	pal := paletteOf(k.Colors)
	titled, state := strings.TrimSpace(k.Name) != "", strings.TrimSpace(k.State) != ""
	// The colour at a height: red from AlertAt, amber from WarnAt, else the palette's there, else the accent.
	inkAt := func(h float64) color.NRGBA {
		if c, ok := levelInk(k, h, true); ok {
			return c
		}
		if c, ok := pal.at(h); ok {
			return c
		}
		return accent
	}
	vals := k.Levels
	if len(vals) > maxLevels {
		d.overflow("levels", strconv.Itoa(len(vals))+" bars", 0, 0)
		vals = vals[:maxLevels]
	}
	// This key column's share of the bars, and where each stands in the key.
	n := float64(len(vals))
	first := int(math.Round(float64(k.Col) * n / float64(wide)))
	last := int(math.Round(float64(k.Col+1) * n / float64(wide)))
	margin := 14.0
	if wide > 1 {
		margin = 10
	}
	// One width and gap for every key of the block, from the most bars a key holds, so bars that do not split evenly
	// keep one width (10 bars over 3 keys were 38, 28 and 38 px: review of PR 62); each key centres its own.
	most := math.Ceil(n / float64(wide))
	gap := 0.0
	if most > 1 {
		gap = math.Max(2, devDown(math.Min(5, (keySize-2*margin)/most*0.25)))
	}
	w := math.Max(2, devDown(math.Min(64, (keySize-2*margin-gap*(most-1))/math.Max(most, 1)))) // one or two bars stay bars, not a key-wide fill
	m := float64(last - first)
	margin = dev((keySize - m*w - gap*math.Max(m-1, 0)) / 2) // the key's bars centred in it
	// Each key row's room for the bars: below the title on the top row, above the line on the bottom row.
	room := func(r int) (top, bottom float64) {
		top, bottom = 12, keySize-12
		if r == 0 && titled {
			top = 44
		}
		if r == tall-1 && state {
			bottom = keySize - 38
		}
		return top, bottom
	}
	if k.Segments {
		const pitch, seg = 18.0, 13.0 // a block 13 px high every 18 px
		count := func(r int) int { top, bottom := room(r); return max(int((bottom-top+pitch-seg)/pitch), 0) }
		total, below := 0, 0 // blocks up a whole bar, and in the key rows under this one
		for r := 0; r < tall; r++ {
			total += count(r)
			if r > k.Row {
				below += count(r)
			}
		}
		_, bottom := room(k.Row)
		for b := first; b < last && total > 0; b++ {
			x := margin + float64(b-first)*(w+gap)
			lit := int(vals[b]*float64(total) + 0.5)
			peak := -1
			if b < len(k.Peaks) && k.Peaks[b] > 0 {
				peak = min(total-1, int(k.Peaks[b]*float64(total)+0.5)-1) // the top block a bar at the peak lights
			}
			for i := 0; i < count(k.Row); i++ {
				j := below + i // the block's place up the whole bar, from the bottom
				col := inkAt((float64(j) + 0.5) / float64(total))
				if j >= lit && j != peak {
					col = dimmed(col, 0.16)
				}
				y1 := bottom - float64(i)*pitch
				y0 := dev(y1 - seg) // a block's top on a whole device pixel: 12 px high, its gap 6
				d.c.fillRect(x, y0, w, y1-y0, col)
			}
		}
	} else if last > first {
		// A solid bar in the block's own pixels, from the bottom row's floor to the top row's ceiling; this key draws
		// what falls in it.
		oy := float64(k.Row) * step
		top, _ := room(0)
		_, floor := room(tall - 1)
		floor += float64(tall-1) * step
		span := floor - top
		strip := func(x, y, h float64, col color.NRGBA) { // y and h in the block's pixels
			y0, y1 := math.Max(y-oy, 0), math.Min(y+h-oy, keySize)
			if y1 > y0 {
				d.c.fillRect(x, y0, w, y1-y0, col)
			}
		}
		for b := first; b < last; b++ {
			x, v := margin+float64(b-first)*(w+gap), vals[b]
			for y, top := 0.0, dev(v*span); y < top; y += 2 { // coloured by height in strips one device pixel high
				strip(x, floor-y-2, 2, inkAt((y+1)/span))
			}
			if b < len(k.Peaks) && k.Peaks[b] > 0 {
				strip(x, floor-dev(k.Peaks[b]*span)-4, 4, inkAt(k.Peaks[b]))
			}
		}
	}
	if titled && k.Col == 0 && k.Row == 0 {
		d.gaugeTitle(k.Name, k.Mark, wordCol)
	}
	if state && k.Row == tall-1 && (k.Console || k.Col == wide/2) {
		d.bottomLine(k.State, wordCol)
	}
	if k.Mark != "" && k.Row == 0 && k.Col == wide-1 {
		d.mark(k.Mark, wordCol)
	}
}
