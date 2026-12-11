package media

import (
	"crypto/sha256"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"

	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/layout"
	"github.com/topazoo/deckd/internal/preview"
	"github.com/topazoo/deckd/internal/render"
)

// Still draws a scene as the deck shows it. A word too long for its key is an error: a picture must show the deck as
// it is meant to look.
func Still(s Scene) (*image.RGBA, error) {
	in, err := s.Input()
	if err != nil {
		return nil, fmt.Errorf("%s: settings: %w", s.Name, err)
	}
	keys := layout.Layout(in)
	faces := make([]face.Key, layout.N)
	for i, k := range keys {
		faces[i] = k.Face
	}
	img, over := preview.Grid(faces, layout.Cols)
	if len(over) > 0 {
		return nil, fmt.Errorf("%s: %q does not fit (%s)", s.Name, over[0].Text, over[0].Where)
	}
	return img, nil
}

// FontsFile, next to the pictures, names the font files they were drawn with (Fonts).
const FontsFile = "fonts.sha256"

// Fonts is a line for each font file the renderer draws text from, its SHA-256 and its name, as shasum prints them.
// A Mac with other files draws other pixels, so the pictures are compared only where these match.
func Fonts() (string, error) {
	var b strings.Builder
	for _, f := range render.FontFiles() {
		data, err := os.ReadFile(f) // #nosec G304 -- a system font file the renderer itself reads
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "%x  %s\n", sha256.Sum256(data), filepath.Base(f))
	}
	return b.String(), nil
}
