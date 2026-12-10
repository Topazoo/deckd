package render

import (
	"strings"
	"unicode"
)

// CanShow reports whether the deck can show text as it is written: every character is in a script the renderer draws
// one character at a time, left to right (Latin, Greek, Cyrillic, Chinese, Japanese and Korean, with the digits,
// punctuation, symbols and accents they share), and some of it draws. Arabic and Hebrew run right to left and Arabic
// joins its letters; Indic scripts, Thai and others combine theirs. The renderer would draw those in the wrong order
// or in pieces, so a chat named in them is named by its folder instead (audit 2026-12-08, lifecycle 8).
func CanShow(s string) bool {
	drawn := false
	for _, r := range s {
		switch {
		case unicode.IsSpace(r) || ignorable(r):
			continue
		case !unicode.In(r, unicode.Latin, unicode.Greek, unicode.Cyrillic, unicode.Han, unicode.Hiragana, unicode.Katakana,
			unicode.Hangul, unicode.Bopomofo, unicode.Common, unicode.Inherited):
			return false
		}
		drawn = drawn || hasGlyph(r)
	}
	return drawn
}

// Drawable is s without the characters no font draws (an emoji such as a speech bubble, a symbol the fonts lack) and
// the marks that only join or vary them, with the spaces left around them closed up. The renderer would leave those
// characters out anyway, logging each; taking them out first keeps the words centred and measured as drawn. With no
// font loaded it only closes up the spaces.
func Drawable(s string) string {
	if faceFor(fontLabel) == nil {
		return strings.Join(strings.Fields(s), " ")
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case unicode.IsSpace(r):
			b.WriteRune(' ')
		case ignorable(r) || !hasGlyph(r):
		default:
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// hasGlyph reports whether a name's font, or one of its fallbacks, draws r.
func hasGlyph(r rune) bool {
	if p, ok := plainForms[r]; ok {
		r = p
	}
	if r == checkMark || r == crossMark {
		return true
	}
	if f := faceFor(fontLabel); f != nil {
		if _, ok := f.glyph(r); ok {
			return true
		}
	}
	_, _, ok := fallbackGlyph(r, fontLabel)
	return ok
}
