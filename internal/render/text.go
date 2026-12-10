package render

import (
	"image/color"
	"math"
	"sort"
	"sync"

	"github.com/go-text/typesetting/font"
)

// Text is measured and drawn the way ui/font.mjs does it with opentype.js: glyphs straight from the cmap (opentype.js
// applies no ligatures to Latin text with its default options), advances from hmtx, GPOS pair kerning (kern.go)
// inside each run, and outline coordinates rounded to 0.1 px.

// plainForms are characters the font lacks, drawn as their plain forms (PLAIN in font.mjs).
var plainForms = map[rune]rune{'\u2011': '-', '\u2010': '-', '\u00a0': ' ', '\u202f': ' '}

const (
	checkMark = '✓'
	crossMark = '✕'
)

// symbolWidth is the advance of a check mark or cross, which Avenir lacks and font.mjs draws as strokes.
func symbolWidth(sym rune, s float64) float64 {
	if sym == checkMark {
		return s * 0.7
	}
	return s * 0.64
}

// symbolLines returns the stroke polylines of a symbol at (x, y) on the baseline, as SYMBOL in font.mjs.
func symbolLines(sym rune, x, y, s float64) [][][2]float64 {
	if sym == checkMark {
		return [][][2]float64{{{r1(x + s*0.06), r1(y - s*0.33)}, {r1(x + s*0.26), r1(y - s*0.1)}, {r1(x + s*0.62), r1(y - s*0.62)}}}
	}
	return [][][2]float64{
		{{r1(x + s*0.1), r1(y - s*0.58)}, {r1(x + s*0.52), r1(y - s*0.12)}},
		{{r1(x + s*0.52), r1(y - s*0.58)}, {r1(x + s*0.1), r1(y - s*0.12)}},
	}
}

// r1 rounds to 0.1 like font.mjs: Math.round(v * 10) / 10.
func r1(v float64) float64 { return math.Floor(v*10+0.5) / 10 }

// jsFixed1 rounds like Number.prototype.toFixed(1), which picks the larger value on an exact tie.
func jsFixed1(v float64) float64 { return math.Floor(v*10+0.5) / 10 }

type textRun struct {
	sym  rune // checkMark or crossMark; 0 for glyph text
	text []rune
}

// splitRuns splits text into glyph runs and symbols, after replacing characters by their plain forms (runs() in
// font.mjs). Kerning applies inside a glyph run only.
func splitRuns(s string) []textRun {
	var out []textRun
	for _, ch := range s {
		if p, ok := plainForms[ch]; ok {
			ch = p
		}
		if ch == checkMark || ch == crossMark {
			out = append(out, textRun{sym: ch})
			continue
		}
		if n := len(out); n > 0 && out[n-1].sym == 0 {
			out[n-1].text = append(out[n-1].text, ch)
		} else {
			out = append(out, textRun{text: []rune{ch}})
		}
	}
	return out
}

type placed struct {
	f   *fontFace
	gid font.GID
}

var (
	missingMu sync.Mutex
	missing   = map[rune]bool{}
)

// Missing returns, sorted, every character this process was asked to measure or draw that neither Avenir nor the
// Hiragino Sans fallback has a glyph for (emoji, for example). Such characters are left out: they take no width and
// draw nothing. Variation selectors and zero-width joiners are dropped without being listed. MISSING in font.mjs is
// the JS counterpart, except that the JS lists every character Avenir lacks and draws a missing-glyph box for it.
func Missing() []rune {
	missingMu.Lock()
	defer missingMu.Unlock()
	out := make([]rune, 0, len(missing))
	for r := range missing {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func noteMissing(r rune) {
	missingMu.Lock()
	missing[r] = true
	missingMu.Unlock()
}

// ignorable characters have no glyph by design and are dropped silently.
func ignorable(r rune) bool {
	switch {
	case r >= 0xfe00 && r <= 0xfe0f, r >= 0xe0100 && r <= 0xe01ef, r >= 0x180b && r <= 0x180d: // variation selectors
		return true
	case r == 0x200b, r == 0x200c, r == 0x200d, r == 0x2060, r == 0xfeff: // zero-width space, joiners, BOM
		return true
	case r >= 0xe0000 && r <= 0xe007f: // tag characters (flag sequences)
		return true
	}
	return false
}

// fallbackGlyph is the first fallback face (fallbackFiles) with a glyph for r.
func fallbackGlyph(r rune, weight int) (*fontFace, font.GID, bool) {
	for i := 0; ; i++ {
		fb, more := fallbackFor(weight, i)
		if !more {
			return nil, 0, false
		}
		if fb == nil {
			continue
		}
		if gid, ok := fb.glyph(r); ok {
			return fb, gid, true
		}
	}
}

// resolve maps a glyph run to glyphs: Avenir first, then the fallbacks in turn; anything else is left out, noted for
// Missing and, when miss is not nil, added to it.
func resolve(text []rune, weight int, miss *[]rune) []placed {
	f := faceFor(weight)
	if f == nil {
		return nil
	}
	out := make([]placed, 0, len(text))
	for _, r := range text {
		if r >= 0xfe00 && r <= 0xfe0f || r >= 0xe0100 && r <= 0xe01ef {
			continue
		}
		if gid, ok := f.glyph(r); ok {
			out = append(out, placed{f, gid})
			continue
		}
		if ignorable(r) {
			continue
		}
		if fb, gid, ok := fallbackGlyph(r, weight); ok {
			out = append(out, placed{fb, gid})
			continue
		}
		noteMissing(r)
		if miss != nil {
			*miss = append(*miss, r)
		}
	}
	return out
}

// runAdvance is forEachGlyph's pen movement in opentype.js for one run.
func runAdvance(gl []placed, size float64) float64 {
	x := 0.0
	for i, g := range gl {
		scale := 1 / g.f.upem * size
		if a := g.f.adv[g.gid]; a != 0 {
			x += a * scale
		}
		if i < len(gl)-1 && gl[i+1].f == g.f {
			x += g.f.kern.value(g.gid, gl[i+1].gid) * scale
		}
	}
	return x
}

// Advance is the width of text in pixels at a size and weight (600, 700 or 800), with kerning: advance() in
// ui/font.mjs. Characters with no glyph in Avenir or Hiragino Sans count 0 (see Missing).
func Advance(text string, size float64, weight int) float64 {
	w := 0.0
	for _, r := range splitRuns(text) {
		if r.sym != 0 {
			w += symbolWidth(r.sym, size)
			continue
		}
		w += runAdvance(resolve(r.text, weight, nil), size)
	}
	return w
}

type anchor int

const (
	anchorStart anchor = iota
	anchorEnd
)

// text draws a line of text with its baseline at y: textPath() in ui/font.mjs. The glyphs of a line fill as one
// path; check marks and crosses are stroked on top.
func (c *canvas) text(s string, x, y, size float64, col color.NRGBA, weight int, a anchor) {
	if s == "" {
		return
	}
	cx := x
	if a == anchorEnd {
		cx = x - Advance(s, size, weight)
	}
	var p path
	var strokes [][][2]float64
	for _, r := range splitRuns(s) {
		if r.sym != 0 {
			strokes = append(strokes, symbolLines(r.sym, cx, y, size)...)
			cx += symbolWidth(r.sym, size)
			continue
		}
		gl := resolve(r.text, weight, &c.missing)
		gx := cx
		for i, g := range gl {
			scale := 1 / g.f.upem * size
			addGlyph(&p, g.f.outline(g.gid), gx, y, scale)
			if adv := g.f.adv[g.gid]; adv != 0 {
				gx += adv * scale
			}
			if i < len(gl)-1 && gl[i+1].f == g.f {
				gx += g.f.kern.value(g.gid, gl[i+1].gid) * scale
			}
		}
		cx += runAdvance(gl, size)
	}
	c.fill(&p, col)
	if len(strokes) > 0 {
		c.strokeLines(strokes, jsFixed1(math.Max(2, size*0.13)), col)
	}
}

// addGlyph adds a glyph outline placed at (x, y) on the baseline, coordinates rounded to 0.1 px as font.mjs writes
// them into the SVG path.
func addGlyph(p *path, segs []seg, x, y, scale float64) {
	open := false
	for _, s := range segs {
		px := func(i int) float64 { return r1(x + s.p[i][0]*scale) }
		py := func(i int) float64 { return r1(y - s.p[i][1]*scale) }
		switch s.op {
		case 'M':
			if open {
				p.close()
			}
			p.moveTo(px(0), py(0))
			open = true
		case 'L':
			p.lineTo(px(0), py(0))
		case 'Q':
			p.quadTo(px(0), py(0), px(1), py(1))
		case 'C':
			p.cubeTo(px(0), py(0), px(1), py(1), px(2), py(2))
		}
	}
	if open {
		p.close()
	}
}
