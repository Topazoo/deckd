package render

import (
	"bytes"
	"image/png"
	"testing"

	"github.com/topazoo/deckd/internal/face"
)

// Any text from a transcript or a PR can reach a key. Whatever it is, the renderer draws a PNG, never panics, and
// keeps no character that is invisible or turns text around.
func FuzzDrawAnyText(f *testing.F) {
	for _, s := range []string{"", "api", "fix: \u202egnp.exe", "zero\u200bwidth", "tag\U000E0041chars", "\x1b[2J", "ünïcødé ✓ 漢字", "a\nb\tc", string([]byte{0xff, 0xfe, 0x41})} {
		f.Add(s, s, s)
	}
	kinds := []face.Kind{face.Blank, face.Session, face.Gate, face.Usage, face.Object, face.Option, face.Text, face.Big}
	f.Fuzz(func(t *testing.T, head, name, state string) {
		for _, k := range kinds {
			key := face.Key{Kind: k, Head: head, Name: name, State: state, Lines: []string{name, head}, Verb: state, Ref: head, Refusal: state, Flash: head}
			b, of := Draw(key)
			for _, o := range of {
				if o.Where == "panic" {
					t.Fatalf("kind %v panicked: %s", k, o.Text)
				}
			}
			if _, err := png.Decode(bytes.NewReader(b)); err != nil {
				t.Fatalf("kind %v: %v", k, err)
			}
		}
		for _, s := range []string{head, name, state} {
			for _, r := range clipText(s) {
				if hiddenRune(r) {
					t.Fatalf("%q kept hidden %U", s, r)
				}
			}
		}
	})
}
