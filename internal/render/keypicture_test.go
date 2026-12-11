package render

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/topazoo/deckd/internal/face"
)

// A tile's picture stands where its icon would: the icon's square takes the picture's colour, smaller when the key
// has a bottom line; nothing shows while it is on its way, and a red cross when it cannot be shown.
func TestATilesPictureStandsWhereItsIconWould(t *testing.T) {
	teal := color.RGBA{20, 180, 170, 255}
	pic := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for i := 0; i < len(pic.Pix); i += 4 {
		pic.Pix[i], pic.Pix[i+1], pic.Pix[i+2], pic.Pix[i+3] = teal.R, teal.G, teal.B, teal.A
	}
	SetPictures(func(k face.Key) (image.Image, bool, string) {
		switch k.Image {
		case "teal":
			return pic, true, ""
		case "missing":
			return nil, false, "not found"
		}
		return nil, false, ""
	})
	defer SetPictures(nil)
	at := func(f face.Key, x, y int) color.RGBA {
		t.Helper()
		b, over := Draw(f)
		if len(over) > 0 {
			t.Fatalf("%+v: %v", f, over)
		}
		m, err := png.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		return color.RGBAModel.Convert(m.At(x, y)).(color.RGBA)
	}
	if got := at(face.Key{Kind: face.Tile, Image: "teal", Name: "SKY", Lane: face.Quiet}, 72, 45); got != teal {
		t.Fatalf("the middle of the icon's square: %v", got)
	}
	if got := at(face.Key{Kind: face.Tile, Image: "teal", Name: "SKY", State: "CLEAR", Lane: face.Quiet}, 72, 33); got != teal {
		t.Fatalf("the middle of the smaller square, with a bottom line: %v", got)
	}
	if got := at(face.Key{Kind: face.Tile, Image: "teal", Name: "SKY", State: "CLEAR", Lane: face.Quiet}, 72, 58); got == teal {
		t.Fatal("the picture spilled below its square")
	}
	// The key's background changes only from top to bottom: a square with nothing drawn in it matches across each row.
	loading := face.Key{Kind: face.Tile, Image: "loading", Name: "SKY", Lane: face.Quiet}
	for _, y := range []int{20, 45, 70} {
		if l, mid, r := at(loading, 45, y), at(loading, 72, y), at(loading, 99, y); l != mid || mid != r {
			t.Fatalf("a picture on its way drew something at row %d: %v %v %v", y, l, mid, r)
		}
	}
	red := 0
	b, _ := Draw(face.Key{Kind: face.Tile, Image: "missing", Name: "SKY", Lane: face.Quiet})
	m, _ := png.Decode(bytes.NewReader(b))
	for y := 16; y < 74; y++ {
		for x := 43; x < 101; x++ {
			if c := color.RGBAModel.Convert(m.At(x, y)).(color.RGBA); c.R > 200 && c.G < 170 && c.B < 170 {
				red++
			}
		}
	}
	if red < 100 {
		t.Fatalf("a picture that cannot be shown: %d red pixels in the icon's square, want a cross", red)
	}
	if got := at(face.Key{Kind: face.Tile, Image: "teal", Name: "SKY", Lane: face.Quiet, Phase: 3.5}, 72, 45); got != teal {
		t.Fatalf("a still picture at another moment: %v", got)
	}
}

// A picture keeps its shape in the icon's square, and one scaled up two times or more keeps its pixels square: a
// picture half red and half blue, twice as wide as tall, fills the middle band of the square with a sharp edge.
func TestATilesPictureKeepsItsShapeAndItsPixels(t *testing.T) {
	red, blue := color.RGBA{220, 30, 40, 255}, color.RGBA{30, 60, 220, 255}
	pic := image.NewRGBA(image.Rect(0, 0, 2, 1))
	pic.SetRGBA(0, 0, red)
	pic.SetRGBA(1, 0, blue)
	SetPictures(func(k face.Key) (image.Image, bool, string) { return pic, true, "" })
	defer SetPictures(nil)
	b, over := Draw(face.Key{Kind: face.Tile, Image: "wide", Name: "SKY", Lane: face.Quiet})
	if len(over) > 0 {
		t.Fatal(over)
	}
	m, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	at := func(x, y int) color.RGBA { return color.RGBAModel.Convert(m.At(x, y)).(color.RGBA) }
	// the square is 43..101 across and 16..74 down; the picture is 58 x 29, from 30.5 down
	if at(44, 45) != red || at(70, 45) != red || at(73, 45) != blue || at(100, 45) != blue {
		t.Fatalf("across the middle: %v %v %v %v", at(44, 45), at(70, 45), at(73, 45), at(100, 45))
	}
	if at(72, 20) == red || at(72, 20) == blue || at(72, 70) == red || at(72, 70) == blue {
		t.Fatal("the picture was stretched to the square's height")
	}
}
