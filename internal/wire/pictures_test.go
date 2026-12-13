package wire

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/pictures"
	"github.com/topazoo/deckd/internal/render"
)

func solidPNG(t *testing.T, c color.RGBA, w, h int) []byte {
	t.Helper()
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(m.Pix); i += 4 {
		m.Pix[i], m.Pix[i+1], m.Pix[i+2], m.Pix[i+3] = c.R, c.G, c.B, c.A
	}
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// A key's picture reaches the deck by a short name: a file as it is, a data: picture by its hash, frames by theirs;
// a count and a label show none; a picture key is the deck's own.
func TestAPicturesNameReachesTheDeck(t *testing.T) {
	data := "data:image/png;base64," + base64.StdEncoding.EncodeToString(solidPNG(t, color.RGBA{1, 2, 3, 255}, 4, 4))
	if f := toFace(Face{Image: "~/deck/sun.gif"}); f.Image != "~/deck/sun.gif" || f.Kind != face.Tile {
		t.Fatalf("a file: %+v", f)
	}
	if f := toFace(Face{Image: data}); !strings.HasPrefix(f.Image, "data:") || len(f.Image) > 40 {
		t.Fatalf("a data: picture: %q", f.Image)
	}
	fr := toFace(Face{Kind: Picture, Frames: []string{"/tmp/a.png", "/tmp/b.png"}, Fps: 24, Image: "/tmp/ignored.png"})
	if fr.Kind != face.Picture || !strings.HasPrefix(fr.Image, "frames:") {
		t.Fatalf("frames: %+v", fr)
	}
	if toFace(Face{Frames: []string{"/tmp/a.png"}}).Image != toFace(Face{Frames: []string{"/tmp/a.png"}, Fps: 10}).Image {
		t.Fatal("frames with no rate play at 10 a second")
	}
	for _, k := range []Kind{Count, Label} {
		if f := toFace(Face{Kind: k, Image: "/tmp/a.png", Frames: []string{"/tmp/b.png"}}); f.Image != "" {
			t.Fatalf("kind %d shows a picture: %+v", k, f)
		}
	}
	b, err := json.Marshal(Face{Kind: Picture, Frames: []string{"/tmp/a.png"}, Fps: 24})
	if err != nil || string(b) != `{"kind":"picture","frames":["/tmp/a.png"],"fps":24}` {
		t.Fatalf("as JSON: %s %v", b, err)
	}
}

// Problems names what in a picture deckd cannot use.
func TestPictureProblems(t *testing.T) {
	for _, c := range []struct {
		f    Face
		want string
	}{
		{Face{Image: "sun.gif"}, `image: "sun.gif" is not a file`},
		{Face{Image: "http://example.com/a.png"}, "is not a file, an https address"},
		{Face{Image: "https://"}, "is not a file, an https address"},
		{Face{Image: "https://example.com/a b.png"}, "is not a file, an https address"},
		{Face{Image: "data:text/plain;base64,aGk="}, "is not a file, an https address"},
		{Face{Kind: Count, Words: "3", Image: "/tmp/a.png"}, "image: a count key shows no picture"},
		{Face{Kind: Picture}, "image: a picture key with no image or frames"},
		{Face{Frames: []string{"/tmp/a.png", "relative.png"}}, "frames: frame 2"},
		{Face{Frames: make([]string, 961)}, "frames: 961, the most is 960"},
		{Face{Image: "/tmp/photo.avif"}, `image: "/tmp/photo.avif" is AVIF, which deckd does not read`},
		{Face{Image: "~/docs/page.PDF"}, "is a PDF, which deckd does not read"},
		{Face{Kind: Picture, Image: "/tmp/a.png", Words: "LOGO"}, "a picture key shows its picture across the whole key, and draws none of them"},
		{Face{Kind: Picture, Image: "/tmp/a.png", Lane: OK}, "draws none of them"},
		{Face{Frames: []string{"/tmp/a.png"}, Fps: 150}, "fps: 150 is not 1 to 120, and plays as 120"},
	} {
		p := strings.Join(pictureProblems(c.f), "; ")
		if !strings.Contains(p, c.want) {
			t.Errorf("%+v: %q, want %q", c.f, p, c.want)
		}
	}
	for _, ok := range []Face{{Image: "/tmp/a.png"}, {Image: "~/a.gif"}, {Image: "https://example.com/a.png"},
		{Image: "data:image/png;base64,AAAA"}, {Kind: Picture, Frames: []string{"/tmp/a.png"}, Fps: 60},
		{Image: "~/art/logo.svg"}, {Image: "/tmp/photo.webp"}, {Image: "data:image/svg+xml;base64,PHN2Zy8+"}} {
		if p := pictureProblems(ok); len(p) > 0 {
			t.Errorf("%+v: %q", ok, p)
		}
	}
}

// A key's picture, from the public API through the picture store to the renderer: a data: picture stands in the
// tile's icon place in its own colour, and frames on a picture key fill the key.
func TestAPictureFromTheAPIIsDrawn(t *testing.T) {
	loaded := make(chan struct{}, 8)
	store := pictures.New(t.TempDir(), nil, func() { loaded <- struct{}{} }, nil)
	render.SetPictures(store.Part)
	defer render.SetPictures(nil)
	teal := color.RGBA{20, 180, 170, 255}
	data := "data:image/png;base64," + base64.StdEncoding.EncodeToString(solidPNG(t, teal, 6, 6))
	pixel := func(f face.Key, x, y int) color.RGBA {
		t.Helper()
		b, over := render.Draw(f)
		if len(over) > 0 {
			t.Fatal(over)
		}
		m, err := png.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		return color.RGBAModel.Convert(m.At(x, y)).(color.RGBA)
	}
	wait := func() {
		t.Helper()
		select {
		case <-loaded:
		case <-time.After(5 * time.Second):
			t.Fatal("the picture did not load")
		}
	}
	tile := toKey(Key{Face: Face{Image: data, Words: "SKY"}}).Face
	pixel(tile, 72, 45) // starts it loading
	wait()
	if got := pixel(tile, 72, 45); got != teal {
		t.Fatalf("the tile's icon place: %v", got)
	}
	dir := t.TempDir()
	var frames []string
	for i, c := range []color.RGBA{{200, 40, 40, 255}, {40, 200, 40, 255}} {
		p := filepath.Join(dir, string(rune('a'+i))+".png")
		if err := os.WriteFile(p, solidPNG(t, c, 8, 8), 0o600); err != nil {
			t.Fatal(err)
		}
		frames = append(frames, p)
	}
	key := toKey(Key{Face: Face{Kind: Picture, Frames: frames, Fps: 2}}).Face
	pixel(key, 72, 72)
	wait()
	if got := pixel(key, 72, 72); got != (color.RGBA{200, 40, 40, 255}) {
		t.Fatalf("the first frame: %v", got)
	}
	key.Phase = 0.6 // half a second a frame: the second
	if got := pixel(key, 72, 72); got != (color.RGBA{40, 200, 40, 255}) {
		t.Fatalf("at 0.6 s: %v", got)
	}
}

// A key's own answer to a press is checked as a tile's picture is, and reaches the deck as a picture's name: frames
// played at their rate, or one picture.
func TestAKeysAnswer(t *testing.T) {
	for _, c := range []struct {
		a    Answer
		want string
	}{
		{Answer{}, "answer: no image or frames"},
		{Answer{Image: "sun.gif"}, `answer: "sun.gif" is not a file`},
		{Answer{Frames: []string{"/tmp/a.png", "relative.png"}}, "answer: frame 2"},
		{Answer{Frames: make([]string, 961)}, "answer: 961, the most is 960"},
		{Answer{Frames: []string{"/tmp/a.png"}, Fps: 150}, "answer: fps: 150 is not 1 to 120"},
	} {
		a := c.a
		p := strings.Join(Problems(Key{Face: Face{Words: "ADD ONE"}, Answer: &a}), "; ")
		if !strings.Contains(p, c.want) {
			t.Errorf("%+v: %q, want %q", c.a, p, c.want)
		}
	}
	for _, ok := range []Answer{{Image: "/tmp/a.png"}, {Frames: []string{"/tmp/a.png", "/tmp/b.png"}, Fps: 30}} {
		a := ok
		if p := Problems(Key{Face: Face{Words: "ADD ONE"}, Answer: &a}); len(p) > 0 {
			t.Errorf("%+v: %q", ok, p)
		}
	}
	if k := toKey(Key{Face: Face{Words: "ADD ONE"}, Answer: &Answer{Frames: []string{"/tmp/a.png", "/tmp/b.png"}, Fps: 30}}); !strings.HasPrefix(k.Answer, "frames:") {
		t.Errorf("frames: %q", k.Answer)
	}
	if k := toKey(Key{Face: Face{Words: "ADD ONE"}, Answer: &Answer{Image: "/tmp/a.png"}}); k.Answer != "/tmp/a.png" {
		t.Errorf("a picture: %q", k.Answer)
	}
	if k := toKey(Key{Face: Face{Words: "ADD ONE"}}); k.Answer != "" {
		t.Errorf("no answer: %q", k.Answer)
	}
	b, err := json.Marshal(Key{Face: Face{Words: "ADD ONE"}, Answer: &Answer{Frames: []string{"/tmp/a.png"}, Fps: 30}})
	if err != nil || !strings.Contains(string(b), `"answer":{"frames":["/tmp/a.png"],"fps":30}`) {
		t.Errorf("as JSON: %s %v", b, err)
	}
}

// A logo key reads as kind "logo" and becomes a button with its picture large; one with no picture, or with a state,
// is named.
func TestALogoKey(t *testing.T) {
	var k Kind
	if err := k.UnmarshalText([]byte("logo")); err != nil || k != Logo {
		t.Fatalf("logo: %v %v", k, err)
	}
	if b, _ := Logo.MarshalText(); string(b) != "logo" {
		t.Fatalf("written as %q", b)
	}
	f := toFace(Face{Kind: Logo, Image: "/tmp/logo.png", Words: "LEDGERLY"})
	if f.Kind != face.Tile || !f.Logo || f.Image != "/tmp/logo.png" || f.Name != "LEDGERLY" {
		t.Fatalf("toFace: %+v", f)
	}
	for _, c := range []struct {
		f    Face
		want string
	}{
		{Face{Kind: Logo, Words: "X"}, "a logo key with no image, frames or icon"},
		{Face{Kind: Logo, Icon: "cloud", Words: "X", State: "3 NEW"}, "a logo key shows its words as one line under the picture, and no state"},
	} {
		if p := strings.Join(pictureProblems(c.f), "; "); !strings.Contains(p, c.want) {
			t.Errorf("%+v: %q, want %q", c.f, p, c.want)
		}
	}
	if p := pictureProblems(Face{Kind: Logo, Icon: "cloud", Words: "BACKUPS"}); len(p) > 0 {
		t.Errorf("a logo with an icon: %q", p)
	}
}
