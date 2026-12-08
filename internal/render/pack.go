package render

import (
	"strings"
	"unicode"
)

// Pack fits words, in order, into at most 2 lines at the largest size that holds all of them, dropping trailing
// words until it fits: pack() in ui/label.mjs, with the same results. Words are joined with one space, so an empty
// word leaves a double space, as in the JS. used is how many words went in; ok is false when not even the first
// word fits alone at any size.
//
// Unlike the JS, a Chinese or Japanese word may also break between its characters, with no space (pieces), and its
// two lines are balanced: those languages set no spaces between words, and such a name used to be one word too wide
// for a line, and dropped (audit 2026-12-08, lifecycle 8). A word still goes in whole or not at all. Latin text packs
// as the JS packs it (TestPackMatchesJS).
func Pack(words []string, sizes []float64, weight int, maxWidth float64) (lines []string, size float64, used int, ok bool) {
	for n := len(words); n >= 1; n-- {
		take := pieces(words[:n])
		for _, sz := range sizes {
			var ls []string
			cur := ""
			fits := true
			for _, p := range take {
				w := p.text
				cand := w
				if cur != "" && p.glued {
					cand = cur + w
				} else if cur != "" {
					cand = cur + " " + w
				}
				if Advance(cand, sz, weight) <= maxWidth {
					cur = cand
				} else {
					if cur != "" {
						ls = append(ls, cur)
					}
					cur = w
					if Advance(w, sz, weight) > maxWidth {
						fits = false
						break
					}
				}
				if len(ls) > 2 { // three lines started: this size cannot work (the JS reaches the same answer later)
					fits = false
					break
				}
			}
			if cur != "" {
				ls = append(ls, cur)
			}
			if fits && len(ls) <= 2 {
				if len(ls) == 2 && broken(take) {
					ls = balance(take, ls, sz, weight, maxWidth)
				}
				return ls, sz, n, true
			}
		}
	}
	return nil, 0, 0, false
}

// piece is part of a word Pack may start a line with: a whole word, or a run of a Chinese or Japanese word.
// glued pieces follow the one before with no space.
type piece struct {
	text  string
	glued bool
}

// pieces splits words where a line may break: between words, and between the characters of Chinese and Japanese
// (cjk). Korean sets spaces between its words, and breaks there. A small kana, the long vowel mark or closing punctuation stays with the character before it, and
// opening punctuation with the one after it, as Japanese line breaking (kinsoku) has it.
func pieces(words []string) []piece {
	var out []piece
	for _, w := range words {
		rs := []rune(w)
		start := 0
		for i := 1; i < len(rs); i++ {
			if cjk(rs[i-1]) && cjk(rs[i]) && !noLineStart(rs[i]) && !noLineEnd(rs[i-1]) {
				out = append(out, piece{text: string(rs[start:i]), glued: start > 0})
				start = i
			}
		}
		out = append(out, piece{text: string(rs[start:]), glued: start > 0})
	}
	return out
}

// broken reports whether any word in ps was broken between characters.
func broken(ps []piece) bool {
	for _, p := range ps {
		if p.glued {
			return true
		}
	}
	return false
}

// balance splits ps over two lines as evenly as they go, both within maxWidth, when a Chinese or Japanese word was
// broken: filling the first line first left one character alone on the second ("修复登录错" over "误"). Latin
// words keep the first-fit lines (ls), as the JS has them.
func balance(ps []piece, ls []string, size float64, weight int, maxWidth float64) []string {
	best, widest := ls, maxWidth+1
	for i := 1; i < len(ps); i++ {
		a, b := join(ps[:i]), join(ps[i:])
		wa, wb := Advance(a, size, weight), Advance(b, size, weight)
		if wa <= maxWidth && wb <= maxWidth && max(wa, wb) < widest {
			best, widest = []string{a, b}, max(wa, wb)
		}
	}
	return best
}

// join sets pieces on one line: a space between words, none inside a broken word.
func join(ps []piece) string {
	s := ""
	for i, p := range ps {
		if i > 0 && !p.glued {
			s += " "
		}
		s += p.text
	}
	return s
}

// cjk reports whether r is a Chinese or Japanese character, or punctuation set among them.
func cjk(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Bopomofo) ||
		r >= 0x3000 && r <= 0x30ff || // CJK punctuation, hiragana and katakana, with ー and ・ (whose script is Common)
		r >= 0x31f0 && r <= 0x31ff || // small katakana
		r >= 0xff00 && r <= 0xffef // full-width and half-width forms
}

// noLineStart: small kana, the long vowel mark and closing punctuation do not start a line.
func noLineStart(r rune) bool {
	return strings.ContainsRune("ぁぃぅぇぉっゃゅょゎゕゖァィゥェォッャュョヮヵヶー、。，．・：；！？」』）】〉》〕］｝…‥", r)
}

// noLineEnd: opening punctuation does not end a line.
func noLineEnd(r rune) bool { return strings.ContainsRune("「『（【〈《〔［｛", r) }
