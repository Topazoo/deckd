package render

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/topazoo/deckd/internal/face"
	"os"
	"path/filepath"
	"slices"
	"strings"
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

// While a picture across a block of keys loads, the key in the middle of the block says so and the others stay black:
// on a block 3 wide and 2 tall that is the key in column 1, row 1.
func TestTheMiddleOfABlockSpeaksWhileItLoads(t *testing.T) {
	SetPictures(func(face.Key) (image.Image, bool, string) { return nil, false, "" })
	defer SetPictures(nil)
	lit := func(c, r int) int {
		img := drawn(t, face.Key{Kind: face.Picture, Image: "x", Wide: 3, Tall: 2, Col: c, Row: r})
		n := 0
		for y := 0; y < keySize; y++ {
			for x := 0; x < keySize; x++ {
				if r, g, b, _ := img.At(x, y).RGBA(); r+g+b > 0 {
					n++
				}
			}
		}
		return n
	}
	if lit(1, 1) == 0 {
		t.Error("the middle key of the block shows nothing while the picture loads")
	}
	for _, at := range [][2]int{{0, 0}, {2, 0}, {1, 0}, {0, 1}} {
		if n := lit(at[0], at[1]); n > 0 {
			t.Errorf("key %v of the block: %d lit pixels while the picture loads", at, n)
		}
	}
}

// A logo key draws its picture large, 96 px square, with its words as one line under it, on the key's own
// background: an amber key keeps its fill. Words too long for one line are reported, as everywhere.
func TestALogoKeyDrawsItsPictureLarge(t *testing.T) {
	logo := image.NewRGBA(image.Rect(0, 0, 192, 192))
	for i := range logo.Pix {
		logo.Pix[i] = 0xff
	}
	SetPictures(func(face.Key) (image.Image, bool, string) { return logo, true, "" })
	defer SetPictures(nil)
	img := drawn(t, face.Key{Kind: face.Tile, Image: "x", Name: "LEDGERLY", Logo: true, Lane: face.Turn})
	white := 0
	for y := 0; y < keySize; y++ {
		for x := 0; x < keySize; x++ {
			if r, g, b, _ := img.At(x, y).RGBA(); r>>8 == 0xff && g>>8 == 0xff && b>>8 == 0xff {
				white++
			}
		}
	}
	if white < 90*90 || white > 100*100 {
		t.Errorf("%d white pixels, want the picture about 96 x 96", white)
	}
	if r, g, _, _ := img.At(4, 140).RGBA(); r>>8 < 0xc0 || g>>8 < 0x80 {
		t.Errorf("an amber logo key lost its fill: corner %v", img.At(4, 140))
	}
	if _, of := Draw(face.Key{Kind: face.Tile, Icon: "cloud", Name: "A NAME FAR TOO LONG FOR ONE LINE", Logo: true}); len(of) == 0 {
		t.Error("words too long for one line were not reported")
	}
}

// An icon of your own, in deckd's form, is drawn by its name where deckd has none, and listed; one in another form,
// or too big, is not.
func TestYourOwnIcons(t *testing.T) {
	dir := t.TempDir()
	was := UserIcons
	UserIcons = dir
	defer func() { UserIcons = was }()
	square := svgHead + "M40,40H216V216H40Z" + svgTail
	for name, body := range map[string]string{"my-square": square, "loose": `<svg><rect width="9"/></svg>`, "big": square + strings.Repeat(" ", 70<<10)} {
		if err := os.WriteFile(filepath.Join(dir, name+".svg"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Contains(Icons(), "my-square") {
		t.Fatalf("my-square is not listed: %v", Icons())
	}
	if _, of := Draw(face.Key{Kind: face.Tile, Icon: "my-square", Name: "MINE"}); len(of) > 0 {
		t.Errorf("my-square: %+v", of)
	}
	for _, name := range []string{"loose", "big", "nope"} {
		if _, of := Draw(face.Key{Kind: face.Tile, Icon: name, Name: "MINE"}); len(of) == 0 {
			t.Errorf("%s drew as an icon", name)
		}
	}
}

// An icon name that could reach outside your icons folder reads nothing, whatever is there.
func TestAnIconNameStaysInTheFolder(t *testing.T) {
	dir := t.TempDir()
	icons := filepath.Join(dir, "icons")
	if err := os.Mkdir(icons, 0o700); err != nil {
		t.Fatal(err)
	}
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 256 256"><path d="M0 0L256 256"/></svg>`)
	for _, f := range []string{filepath.Join(dir, "outside.svg"), filepath.Join(icons, "mine.svg")} {
		if err := os.WriteFile(f, svg, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	was := UserIcons
	UserIcons = icons
	defer func() { UserIcons = was }()
	if _, err := readIcon("mine"); err != nil {
		t.Fatalf("your own icon: %v", err)
	}
	for _, name := range []string{"../outside", "..", "a/b", `a\b`} {
		if _, err := readIcon(name); err == nil {
			t.Errorf("%q read a file", name)
		}
	}
}
