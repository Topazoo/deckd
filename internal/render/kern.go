package render

import (
	"encoding/binary"
	"sort"

	"github.com/go-text/typesetting/font"
)

// kerning holds a face's GPOS pair adjustments, read the way opentype.js 2.0 reads them with kerning on, so that
// widths match ui/font.mjs exactly:
//   - the script is DFLT if the GPOS table has one, else latn; the language is the script's default;
//   - the lookups are those of the first 'kern' feature with lookup type 2 (pair adjustment); extension lookups
//     (type 9) are not followed;
//   - for a pair, subtables are tried in order: format 1 returns the first pair found for the left glyph (and goes on
//     to the next subtable when the left glyph is covered but the pair is absent); format 2 returns the class pair's
//     value, even when it is zero, as soon as the left glyph is covered;
//   - only the first value record's x advance counts.
type kerning struct {
	subtables []pairSubtable
}

type pairSubtable struct {
	format   uint16
	coverage coverage
	// format 1: per coverage index, the pairs in table order
	pairs [][]pairValue
	// format 2
	class1, class2 classDef
	class2Count    int
	values         []int16 // class1 * class2Count + class2
}

type pairValue struct {
	second uint16
	xAdv   int16
}

type coverage struct {
	format uint16
	glyphs []uint16    // format 1, sorted
	ranges []rangeRecd // format 2, sorted by start
}

type rangeRecd struct {
	start, end, value uint16
}

type classDef struct {
	format  uint16
	start   uint16
	classes []uint16    // format 1
	ranges  []rangeRecd // format 2
}

type reader []byte

func (b reader) u16(off int) (uint16, bool) {
	if off < 0 || off+2 > len(b) {
		return 0, false
	}
	return binary.BigEndian.Uint16(b[off:]), true
}

func (b reader) tag(off int) string {
	if off < 0 || off+4 > len(b) {
		return ""
	}
	return string(b[off : off+4])
}

// parseKerning reads the GPOS table. A malformed table gives a kerning with fewer (or no) subtables, never a panic.
func parseKerning(raw []byte) *kerning {
	k := &kerning{}
	b := reader(raw)
	scriptList, ok1 := b.u16(4)
	featureList, ok2 := b.u16(6)
	lookupList, ok3 := b.u16(8)
	if !ok1 || !ok2 || !ok3 {
		return k
	}
	sl := int(scriptList)
	nScripts, _ := b.u16(sl)
	// Default script: DFLT if present, else latn.
	script := -1
	latn := -1
	for i := 0; i < int(nScripts); i++ {
		rec := sl + 2 + i*6
		off, ok := b.u16(rec + 4)
		if !ok {
			break
		}
		switch b.tag(rec) {
		case "DFLT":
			if script < 0 {
				script = sl + int(off)
			}
		case "latn":
			if latn < 0 {
				latn = sl + int(off)
			}
		}
	}
	if script < 0 {
		script = latn
	}
	if script < 0 {
		return k
	}
	defLang, ok := b.u16(script)
	if !ok || defLang == 0 {
		return k
	}
	ls := script + int(defLang)
	nFeat, _ := b.u16(ls + 4)
	fl := int(featureList)
	nAllFeat, _ := b.u16(fl)
	var lookupIdx []uint16
	for i := 0; i < int(nFeat); i++ {
		fi, ok := b.u16(ls + 6 + i*2)
		if !ok || fi >= nAllFeat {
			continue
		}
		rec := fl + 2 + int(fi)*6
		if b.tag(rec) != "kern" {
			continue
		}
		foff, _ := b.u16(rec + 4)
		ft := fl + int(foff)
		n, _ := b.u16(ft + 2)
		for j := 0; j < int(n); j++ {
			li, ok := b.u16(ft + 4 + j*2)
			if ok {
				lookupIdx = append(lookupIdx, li)
			}
		}
		break
	}
	ll := int(lookupList)
	nLookups, _ := b.u16(ll)
	for _, li := range lookupIdx {
		if li >= nLookups {
			continue
		}
		loff, _ := b.u16(ll + 2 + int(li)*2)
		lt := ll + int(loff)
		typ, _ := b.u16(lt)
		if typ != 2 {
			continue
		}
		nSub, _ := b.u16(lt + 4)
		for s := 0; s < int(nSub); s++ {
			soff, ok := b.u16(lt + 6 + s*2)
			if !ok {
				break
			}
			if st, ok := parsePairPos(b, lt+int(soff)); ok {
				k.subtables = append(k.subtables, st)
			}
		}
	}
	return k
}

func valueRecordSize(format uint16) int {
	n := 0
	for f := format; f != 0; f >>= 1 {
		n += int(f & 1)
	}
	return 2 * n
}

// xAdvance reads the x advance from a value record, 0 when the format has none.
func xAdvance(b reader, off int, format uint16) int16 {
	if format&0x4 == 0 {
		return 0
	}
	pos := off
	if format&0x1 != 0 {
		pos += 2
	}
	if format&0x2 != 0 {
		pos += 2
	}
	v, _ := b.u16(pos)
	return int16(v) // #nosec G115 -- font tables store signed 16-bit values; reading them back is the intent
}

func parsePairPos(b reader, at int) (pairSubtable, bool) {
	var st pairSubtable
	format, ok := b.u16(at)
	if !ok {
		return st, false
	}
	covOff, _ := b.u16(at + 2)
	vf1, _ := b.u16(at + 4)
	vf2, _ := b.u16(at + 6)
	st.format = format
	st.coverage = parseCoverage(b, at+int(covOff))
	s1, s2 := valueRecordSize(vf1), valueRecordSize(vf2)
	switch format {
	case 1:
		n, _ := b.u16(at + 8)
		st.pairs = make([][]pairValue, n)
		for i := 0; i < int(n); i++ {
			psOff, ok := b.u16(at + 10 + i*2)
			if !ok {
				break
			}
			ps := at + int(psOff)
			cnt, _ := b.u16(ps)
			rec := ps + 2
			list := make([]pairValue, 0, cnt)
			for j := 0; j < int(cnt); j++ {
				second, ok := b.u16(rec)
				if !ok {
					break
				}
				list = append(list, pairValue{second: second, xAdv: xAdvance(b, rec+2, vf1)})
				rec += 2 + s1 + s2
			}
			st.pairs[i] = list
		}
		return st, true
	case 2:
		cd1, _ := b.u16(at + 8)
		cd2, _ := b.u16(at + 10)
		c1, _ := b.u16(at + 12)
		c2, _ := b.u16(at + 14)
		st.class1 = parseClassDef(b, at+int(cd1))
		st.class2 = parseClassDef(b, at+int(cd2))
		st.class2Count = int(c2)
		st.values = make([]int16, int(c1)*int(c2))
		rec := at + 16
		for i := range st.values {
			st.values[i] = xAdvance(b, rec, vf1)
			rec += s1 + s2
		}
		return st, true
	}
	return st, false
}

func parseCoverage(b reader, at int) coverage {
	var c coverage
	c.format, _ = b.u16(at)
	n, _ := b.u16(at + 2)
	switch c.format {
	case 1:
		for i := 0; i < int(n); i++ {
			g, ok := b.u16(at + 4 + i*2)
			if !ok {
				break
			}
			c.glyphs = append(c.glyphs, g)
		}
	case 2:
		for i := 0; i < int(n); i++ {
			r := at + 4 + i*6
			s, ok1 := b.u16(r)
			e, ok2 := b.u16(r + 2)
			v, ok3 := b.u16(r + 4)
			if !ok1 || !ok2 || !ok3 {
				break
			}
			c.ranges = append(c.ranges, rangeRecd{s, e, v})
		}
	}
	return c
}

func parseClassDef(b reader, at int) classDef {
	var c classDef
	c.format, _ = b.u16(at)
	switch c.format {
	case 1:
		c.start, _ = b.u16(at + 2)
		n, _ := b.u16(at + 4)
		for i := 0; i < int(n); i++ {
			v, ok := b.u16(at + 6 + i*2)
			if !ok {
				break
			}
			c.classes = append(c.classes, v)
		}
	case 2:
		n, _ := b.u16(at + 2)
		for i := 0; i < int(n); i++ {
			r := at + 4 + i*6
			s, ok1 := b.u16(r)
			e, ok2 := b.u16(r + 2)
			v, ok3 := b.u16(r + 4)
			if !ok1 || !ok2 || !ok3 {
				break
			}
			c.ranges = append(c.ranges, rangeRecd{s, e, v})
		}
	}
	return c
}

// searchRange finds the range containing g, as opentype.js's searchRange does on ranges sorted by start.
func searchRange(ranges []rangeRecd, g uint16) (rangeRecd, bool) {
	i := sort.Search(len(ranges), func(i int) bool { return ranges[i].start > g })
	if i == 0 {
		return rangeRecd{}, false
	}
	r := ranges[i-1]
	if g > r.end {
		return rangeRecd{}, false
	}
	return r, true
}

func (c *coverage) index(g uint16) int {
	switch c.format {
	case 1:
		i := sort.Search(len(c.glyphs), func(i int) bool { return c.glyphs[i] >= g })
		if i < len(c.glyphs) && c.glyphs[i] == g {
			return i
		}
	case 2:
		if r, ok := searchRange(c.ranges, g); ok {
			return int(r.value) + int(g) - int(r.start)
		}
	}
	return -1
}

func (c *classDef) class(g uint16) int {
	switch c.format {
	case 1:
		if g >= c.start && int(g-c.start) < len(c.classes) {
			return int(c.classes[g-c.start])
		}
	case 2:
		if r, ok := searchRange(c.ranges, g); ok {
			return int(r.value)
		}
	}
	return 0
}

// value returns the kerning between two glyphs in font units.
func (k *kerning) value(left, right font.GID) float64 {
	if k == nil || left > 0xffff || right > 0xffff {
		return 0
	}
	l, r := uint16(left), uint16(right)
	for i := range k.subtables {
		st := &k.subtables[i]
		ci := st.coverage.index(l)
		if ci < 0 {
			continue
		}
		switch st.format {
		case 1:
			if ci >= len(st.pairs) {
				continue
			}
			for _, p := range st.pairs[ci] {
				if p.second == r {
					return float64(p.xAdv)
				}
			}
		case 2:
			c1, c2 := st.class1.class(l), st.class2.class(r)
			if c2 >= st.class2Count {
				return 0
			}
			if i := c1*st.class2Count + c2; i < len(st.values) {
				return float64(st.values[i])
			}
			return 0
		}
	}
	return 0
}
