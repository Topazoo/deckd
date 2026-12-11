package render

import (
	"fmt"
	"os"
	"sync"

	"github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/font/opentype/tables"
)

// Faces come from the system's Avenir Next Condensed collection, as in ui/font.mjs; no font file is bundled. They are
// chosen by full name because the collection marks Demi Bold and Heavy as subfamily Regular.
const avenirFile = "/System/Library/Fonts/Avenir Next Condensed.ttc"

var avenirNames = map[int]string{
	600: "Avenir Next Condensed Demi Bold",
	700: "Avenir Next Condensed Bold",
	800: "Avenir Next Condensed Heavy",
}

// The fallbacks draw, in turn, the characters Avenir and DIN lack: Hiragino Sans (Japanese, arrows, Cyrillic in the
// heavier weights), Hiragino Sans GB (the simplified Chinese characters Hiragino Sans lacks) and Apple SD Gothic Neo
// (Korean). Only Hiragino Sans was tried before: "修复登录错误" drew as "修登" and Korean drew nothing (audit
// 2026-12-08, lifecycle 8). The JS renderer has no fallback and draws a missing-glyph box instead.
var fallbackFiles = map[int][][2]string{
	600: {{"/System/Library/Fonts/ヒラギノ角ゴシック W6.ttc", "Hiragino Sans W6"}, {gbFile, "Hiragino Sans GB W6"}, {sdFile, "Apple SD Gothic Neo SemiBold"}},
	700: {{"/System/Library/Fonts/ヒラギノ角ゴシック W7.ttc", "Hiragino Sans W7"}, {gbFile, "Hiragino Sans GB W6"}, {sdFile, "Apple SD Gothic Neo Bold"}},
	800: {{"/System/Library/Fonts/ヒラギノ角ゴシック W8.ttc", "Hiragino Sans W8"}, {gbFile, "Hiragino Sans GB W6"}, {sdFile, "Apple SD Gothic Neo ExtraBold"}},
}

const (
	gbFile = "/System/Library/Fonts/Hiragino Sans GB.ttc"
	sdFile = "/System/Library/Fonts/AppleSDGothicNeo.ttc"
)

// The key styles of 2026-12-08 set words in DIN Condensed Bold and numbers in DIN Alternate Bold, from the system's
// Supplemental fonts (no font file is bundled). These family codes go where a weight is asked for; Hiragino Sans W7
// draws what DIN lacks.
const (
	fontLabel  = 1700 // DIN Condensed Bold
	fontNumber = 2700 // DIN Alternate Bold
)

var dinFiles = map[int][2]string{
	fontLabel:  {"/System/Library/Fonts/Supplemental/DIN Condensed Bold.ttf", "DIN Condensed Bold"},
	fontNumber: {"/System/Library/Fonts/Supplemental/DIN Alternate Bold.ttf", "DIN Alternate Bold"},
}

var (
	dinOnce sync.Once
	din     = map[int]*fontFace{}
	dinErr  error
)

func loadDIN() {
	dinOnce.Do(func() {
		for code, spec := range dinFiles {
			faces, err := loadFaces(spec[0], map[int]string{code: spec[1]})
			if err != nil {
				dinErr = err
				continue
			}
			din[code] = faces[code]
		}
	})
}

// fontFace is one loaded face: metrics, kerning and outlines in font units (y up).
type fontFace struct {
	name string
	upem float64
	fc   *font.Face
	adv  []float64
	kern *kerning // nil when the face has no GPOS table

	mu       sync.Mutex
	outlines map[font.GID][]seg
}

// seg is one outline segment in font units. op is 'M', 'L', 'Q' or 'C'; p holds 1, 2 or 3 points.
type seg struct {
	op byte
	p  [3][2]float64
}

var (
	avenirOnce sync.Once
	avenir     map[int]*fontFace
	avenirErr  error

	fallbackMu   sync.Mutex
	fallback     = map[[2]int]*fontFace{} // by weight and place in fallbackFiles
	fallbackDone = map[[2]int]bool{}
)

// FontError reports why the Avenir faces could not be loaded, or nil. Without them text measures 0 and is not drawn,
// and Draw records an overflow for every key.
func FontError() error {
	loadAvenir()
	if avenirErr != nil {
		return avenirErr
	}
	loadDIN()
	return dinErr
}

// FontFiles are the files text is drawn from before any fallback: Avenir Next Condensed and the two DIN faces. Two
// Macs draw the same picture only where these files are the same.
func FontFiles() []string {
	return []string{avenirFile, dinFiles[fontLabel][0], dinFiles[fontNumber][0]}
}

func loadAvenir() {
	avenirOnce.Do(func() {
		faces, err := loadFaces(avenirFile, avenirNames)
		avenir, avenirErr = faces, err
	})
}

// faceFor returns the Avenir face for a weight. Weights other than 600, 700 and 800 use the nearest of the three.
func faceFor(weight int) *fontFace {
	if weight >= 1000 {
		loadDIN()
		return din[weight]
	}
	loadAvenir()
	if avenir == nil {
		return nil
	}
	return avenir[normWeight(weight)]
}

func normWeight(weight int) int {
	switch {
	case weight >= 1000: // a DIN family code: its weight is Bold
		return 700
	case weight <= 650:
		return 600
	case weight <= 750:
		return 700
	default:
		return 800
	}
}

// fallbackFor loads the i-th fallback face for a weight the first time a character needs it, so a Korean font is
// opened only for a character the ones before it lack. It returns nil when that font is not installed, and false
// past the end of the list.
func fallbackFor(weight, i int) (*fontFace, bool) {
	w := normWeight(weight)
	if i >= len(fallbackFiles[w]) {
		return nil, false
	}
	k := [2]int{w, i}
	fallbackMu.Lock()
	defer fallbackMu.Unlock()
	if !fallbackDone[k] {
		fallbackDone[k] = true
		spec := fallbackFiles[w][i]
		if faces, err := loadFaces(spec[0], map[int]string{w: spec[1]}); err == nil {
			fallback[k] = faces[w]
		}
	}
	return fallback[k], true
}

// loadFaces opens a font file (single face or collection) and returns the faces whose full name matches.
func loadFaces(path string, want map[int]string) (map[int]*fontFace, error) {
	f, err := os.Open(path) // #nosec G304 -- a system font file from a fixed list
	if err != nil {
		return nil, err
	}
	defer f.Close()
	lds, err := ot.NewLoaders(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	out := map[int]*fontFace{}
	for _, ld := range lds {
		full := fullName(ld)
		for w, name := range want {
			if full != name || out[w] != nil {
				continue
			}
			ff, err := newFontFace(ld, name)
			if err != nil {
				return nil, fmt.Errorf("%s: %s: %w", path, name, err)
			}
			out[w] = ff
		}
	}
	for w, name := range want {
		if out[w] == nil {
			return nil, fmt.Errorf("face %s missing from %s", name, path)
		}
	}
	return out, nil
}

func fullName(ld *ot.Loader) string {
	raw, err := ld.RawTable(ot.MustNewTag("name"))
	if err != nil {
		return ""
	}
	n, _, err := tables.ParseName(raw)
	if err != nil {
		return ""
	}
	return n.Name(4) // nameID 4: full font name
}

func newFontFace(ld *ot.Loader, name string) (*fontFace, error) {
	ft, err := font.NewFont(ld)
	if err != nil {
		return nil, err
	}
	fc := font.NewFace(ft)
	ff := &fontFace{name: name, upem: float64(ft.Upem()), fc: fc, outlines: map[font.GID][]seg{}}
	if ff.upem == 0 {
		ff.upem = 1000
	}
	n := 0
	if raw, err := ld.RawTable(ot.MustNewTag("maxp")); err == nil {
		if maxp, _, err := tables.ParseMaxp(raw); err == nil {
			n = int(maxp.NumGlyphs)
		}
	}
	ff.adv = make([]float64, n)
	for i := 0; i < n; i++ {
		ff.adv[i] = float64(fc.HorizontalAdvance(font.GID(i)))
	}
	if raw, err := ld.RawTable(ot.MustNewTag("GPOS")); err == nil && len(raw) > 0 {
		ff.kern = parseKerning(raw)
	}
	return ff, nil
}

// glyph returns the glyph for a character, or false when the face has none (index 0 is the missing glyph).
func (f *fontFace) glyph(r rune) (font.GID, bool) {
	gid, ok := f.fc.Font.Cmap.Lookup(r)
	if !ok || gid == 0 || int(gid) >= len(f.adv) {
		return 0, false
	}
	return gid, true
}

// outline returns a glyph's outline in font units, loading it on first use.
func (f *fontFace) outline(gid font.GID) []seg {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s, ok := f.outlines[gid]; ok {
		return s
	}
	var out []seg
	if o, ok := f.fc.GlyphDataOutline(gid); ok {
		out = make([]seg, 0, len(o.Segments))
		for _, s := range o.Segments {
			var g seg
			switch s.Op {
			case ot.SegmentOpMoveTo:
				g.op = 'M'
			case ot.SegmentOpLineTo:
				g.op = 'L'
			case ot.SegmentOpQuadTo:
				g.op = 'Q'
			case ot.SegmentOpCubeTo:
				g.op = 'C'
			default:
				continue
			}
			for i, a := range s.ArgsSlice() {
				g.p[i] = [2]float64{float64(a.X), float64(a.Y)}
			}
			out = append(out, g)
		}
	}
	f.outlines[gid] = out
	return out
}
