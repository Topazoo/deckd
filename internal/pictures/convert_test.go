package pictures

import (
	"context"
	"encoding/base64"
	"errors"
	"github.com/topazoo/deckd/internal/face"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// A picture's format is named by its first bytes: sips draws SVG, BMP, TIFF and HEIC; Go reads PNG, JPEG, GIF and
// WebP; AVIF and PDF are named on the key as not read.
func TestFormatsByTheirFirstBytes(t *testing.T) {
	for _, c := range []struct {
		head, kind, refused string
	}{
		{"<svg xmlns='http://www.w3.org/2000/svg'/>", "svg", ""},
		{"\ufeff  <?xml version=\"1.0\"?><svg/>", "svg", ""},
		{"BM\x00\x00", "bmp", ""},
		{"II*\x00rest", "tiff", ""},
		{"MM\x00*rest", "tiff", ""},
		{"\x00\x00\x00\x18ftypheic", "heic", ""},
		{"\x00\x00\x00\x18ftypavif", "", "AVIF not read"},
		{"%PDF-1.7", "", "PDF not read"},
		{"\x89PNG\r\n\x1a\n", "", ""},
		{"GIF89a", "", ""},
		{"RIFF\x00\x00\x00\x00WEBPVP8L", "", ""},
	} {
		kind, err := convertible([]byte(c.head))
		got := ""
		if err != nil {
			got = why(err)
		}
		if kind != c.kind || got != c.refused {
			t.Errorf("%q: %q %q, want %q %q", c.head, kind, got, c.kind, c.refused)
		}
	}
}

// An SVG that names anything outside itself is refused before sips sees it: sips would fetch an address or read a
// file. Links inside the drawing and data: pictures are its own.
func TestAnSVGThatLinksOutIsRefused(t *testing.T) {
	ok := []string{
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><circle cx="12" cy="12" r="9" fill="#f5b94a"/></svg>`,
		`<svg xmlns="http://www.w3.org/2000/svg"><defs><linearGradient id="g"/></defs><rect fill="url(#g)" width="9" height="9"/></svg>`,
		`<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink"><image xlink:href="data:image/png;base64,iVBORw0KGgo=" width="4" height="4"/><use href="#a"/></svg>`,
		`<svg xmlns="http://www.w3.org/2000/svg"><style>rect { fill: url(#g) }</style><rect width="4" height="4"/></svg>`,
	}
	for _, s := range ok {
		if why := svgRefusal([]byte(s)); why != "" {
			t.Errorf("refused %q: %s", s, why)
		}
	}
	refused := map[string]string{
		`<svg xmlns="http://www.w3.org/2000/svg"><image href="https://example.com/a.png"/></svg>`:                                      "links to",
		`<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink"><image xlink:href="../secret.png"/></svg>`: "links to",
		`<svg xmlns="http://www.w3.org/2000/svg"><rect style="fill: url('http://example.com/x')"/></svg>`:                              "links to",
		`<svg xmlns="http://www.w3.org/2000/svg"><style>@import "http://example.com/a.css";</style></svg>`:                             "imports",
		`<svg xmlns="http://www.w3.org/2000/svg"><style>rect { fill: u\72l(http://x) }</style></svg>`:                                  "escape",
		`<!DOCTYPE svg [<!ENTITY x SYSTEM "file:///etc/hosts">]><svg xmlns="http://www.w3.org/2000/svg">&x;</svg>`:                     "document type",
		`<svg xmlns="http://www.w3.org/2000/svg"><foreignObject><div/></foreignObject></svg>`:                                          "foreignobject",
		`<svg xmlns="http://www.w3.org/2000/svg"><script>1</script></svg>`:                                                             "script",
		`<svg xmlns="http://www.w3.org/2000/svg"><rect fill="url(other.svg#g)"/></svg>`:                                                "links to",
		`<svg`: "does not read",
	}
	for s, want := range refused {
		if why := svgRefusal([]byte(s)); !strings.Contains(why, want) {
			t.Errorf("%q: %q, want it refused for %q", s, why, want)
		}
	}
}

// A picture sips draws is drawn once: the PNG is kept in the cache, and the next read takes it from there.
func TestAPictureSipsDrawsIsDrawnOnce(t *testing.T) {
	cache := t.TempDir()
	var runs [][]string
	run := func(_ context.Context, name string, args ...string) ([]byte, error) {
		runs = append(runs, append([]string{name}, args...))
		f, err := os.Create(args[len(args)-1])
		if err != nil {
			return nil, err
		}
		defer f.Close()
		img := image.NewRGBA(image.Rect(0, 0, 8, 4))
		img.Set(1, 1, color.RGBA{0xf5, 0xb9, 0x4a, 0xff})
		return nil, png.Encode(f, img)
	}
	s := New(cache, run, func() {}, nil)
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 2 1"><rect width="2" height="1" fill="#f5b94a"/></svg>`)
	for range 2 {
		frames, _, err := s.decodeAny("data:svg", svg)
		if err != nil || len(frames) != 1 || frames[0].Bounds().Dx() != 8 {
			t.Fatalf("frames %v, %v", frames, err)
		}
	}
	if len(runs) != 1 || runs[0][0] != sipsPath || !slices.Contains(runs[0], "-Z") || !slices.Contains(runs[0], "792") {
		t.Fatalf("sips runs: %v", runs)
	}
	if left, _ := filepath.Glob(filepath.Join(cache, "drawn-*.svg")); len(left) != 0 {
		t.Errorf("the SVG sips read was left in the cache: %v", left)
	}
	if _, _, err := s.decodeAny("data:svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><image href="https://x/a.png"/></svg>`)); !errors.Is(err, errNotImage) || len(runs) != 1 {
		t.Fatalf("a linking SVG: %v, sips runs %d", err, len(runs))
	}
}

// With the real sips, an SVG becomes a picture 792 px on its longer side, its colour where it was drawn.
func TestSipsDrawsAnSVG(t *testing.T) {
	if _, err := os.Stat(sipsPath); err != nil {
		t.Skip("no sips here")
	}
	s := New(t.TempDir(), Curl, func() {}, nil)
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 12"><rect width="24" height="12" fill="#f5b94a"/></svg>`)
	frames, _, err := s.decodeAny("data:svg", svg)
	if err != nil {
		t.Fatal(err)
	}
	b := frames[0].Bounds()
	if b.Dx() != svgSide || b.Dy() != svgSide/2 {
		t.Fatalf("drawn at %v, want %d x %d", b, svgSide, svgSide/2)
	}
	if c := frames[0].RGBAAt(b.Dx()/2, b.Dy()/2); c.R < 0xe0 || c.G < 0xa0 || c.B > 0x70 {
		t.Errorf("middle colour %v, want the rectangle's amber", c)
	}
}

// A still WebP reads with no help.
func TestAStillWebPReads(t *testing.T) {
	data, _ := base64.StdEncoding.DecodeString("UklGRh4AAABXRUJQVlA4TBEAAAAvAUAAAAdQjyIXpf+BiOh/AAA=")
	s := New(t.TempDir(), Curl, func() {}, nil)
	frames, _, err := s.decodeAny("data:webp", data)
	if err != nil || len(frames) != 1 || frames[0].Bounds().Dx() != 2 {
		t.Fatalf("frames %v, %v", frames, err)
	}
	if c := frames[0].RGBAAt(0, 0); c.R != 200 || c.G != 30 || c.B != 40 {
		t.Errorf("colour %v", c)
	}
}

// An animated PNG is found by its acTL chunk before its first IDAT.
func TestAnAnimatedPNGIsFound(t *testing.T) {
	chunk := func(kind string, n int) []byte {
		b := []byte{0, 0, 0, byte(n)}
		b = append(b, kind...)
		b = append(b, make([]byte, n)...)
		return append(b, 0, 0, 0, 0)
	}
	sig := []byte("\x89PNG\r\n\x1a\n")
	apng := append(append(append(append([]byte{}, sig...), chunk("IHDR", 13)...), chunk("acTL", 8)...), chunk("IDAT", 4)...)
	still := append(append(append([]byte{}, sig...), chunk("IHDR", 13)...), chunk("IDAT", 4)...)
	late := append(append(append(append([]byte{}, sig...), chunk("IHDR", 13)...), chunk("IDAT", 4)...), chunk("acTL", 8)...)
	if !animatedPNG(apng) || animatedPNG(still) || animatedPNG(late) || animatedPNG([]byte("GIF89a")) {
		t.Fatalf("found: %v %v %v", animatedPNG(apng), animatedPNG(still), animatedPNG(late))
	}
}

// A picture across a block of keys wider than tall is fitted in the block, and each key gets its own part of it.
func TestAPictureFillsABlockOfKeys(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 468, 306)) // the block's own size: drawn as it is
	for y := range 306 {
		for x := range 468 {
			src.Set(x, y, color.RGBA{uint8(x / 2), uint8(y / 2), 0x80, 0xff})
		}
	}
	b := blockOf(src, 3, 2)
	if b.Bounds().Dx() != 468 || b.Bounds().Dy() != 306 {
		t.Fatalf("block %v", b.Bounds())
	}
	if w, h := BlockOf(face.Key{Kind: face.Picture, Wide: 3, Tall: 2}); w != 3 || h != 2 {
		t.Fatalf("a named block: %d x %d", w, h)
	}
	if w, h := BlockOf(face.Key{Kind: face.Picture, Span: 3}); w != 3 || h != 3 {
		t.Fatalf("a gallery's square: %d x %d", w, h)
	}
	s := New(t.TempDir(), Curl, func() {}, nil)
	s.pics["x"] = &picture{state: ready, frames: []*image.RGBA{src}, ends: []time.Duration{0}}
	part, ok, _ := s.Part(face.Key{Kind: face.Picture, Image: "x", Wide: 3, Tall: 2, Col: 2, Row: 1})
	if !ok || part.Bounds().Dx() != 144 || part.Bounds().Dy() != 144 {
		t.Fatalf("part %v %v", part, ok)
	}
	if c := part.At(part.Bounds().Min.X, part.Bounds().Min.Y).(color.RGBA); c.R != uint8(2*(144+18)/2) || c.G != uint8((144+18)/2) {
		t.Errorf("the bottom right key's corner: %v", c)
	}
	if _, ok, why := s.Part(face.Key{Kind: face.Picture, Image: "x", Wide: 3, Tall: 2, Col: 0, Row: 2}); ok || why != "not in its block" {
		t.Errorf("a part outside the block: %v %q", ok, why)
	}
}
