package render

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"testing"

	"github.com/topazoo/deckd/internal/face"
)

// A Picture key draws its part from the picture source; while the picture loads, the key in the middle of its square
// says LOADING and the others stay black; a picture that cannot be shown says why; without a source it says so.
func TestAPictureKeyDrawsItsPart(t *testing.T) {
	if err := FontError(); err != nil {
		t.Skip(err)
	}
	defer SetPictures(nil)
	green := color.RGBA{10, 200, 30, 255}
	part := image.NewRGBA(image.Rect(0, 0, keySize, keySize))
	draw.Draw(part, part.Bounds(), &image.Uniform{green}, image.Point{}, draw.Src)
	SetPictures(func(k face.Key) (image.Image, bool, string) {
		switch k.Image {
		case "ready":
			return part, true, ""
		case "loading":
			return nil, false, ""
		}
		return nil, false, "not found"
	})
	at := func(img string, col, row int) []byte {
		t.Helper()
		b, over := Draw(face.Key{Kind: face.Picture, Image: img, Span: 3, Col: col, Row: row})
		if len(over) > 0 {
			t.Fatalf("%s %d,%d: %+v", img, col, row, over)
		}
		return b
	}
	m, err := png.Decode(bytes.NewReader(at("ready", 0, 2)))
	if err != nil {
		t.Fatal(err)
	}
	if got := color.RGBAModel.Convert(m.At(72, 72)); got != green {
		t.Fatalf("a ready key shows %v, want its part's %v", got, green)
	}
	corner, middle, broken := at("loading", 0, 0), at("loading", 1, 1), at("broken", 1, 1)
	if bytes.Equal(corner, middle) || bytes.Equal(middle, broken) {
		t.Fatal("LOADING, a black corner and why it cannot be shown drew alike")
	}
	SetPictures(nil)
	if bytes.Equal(at("ready", 1, 1), corner) {
		t.Fatal("with no picture source the middle key said nothing")
	}
}
