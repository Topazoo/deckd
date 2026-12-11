package media

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	"image/gif"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/render"
)

// dir is where the README's pictures are committed.
var dir = filepath.Join("..", "..", "docs", "media")

const redraw = "go run ./cmd/deckd-media"

// channelSlack is how far a colour channel may move before its pixel counts as changed. With the same font files the
// same code draws the same pixels; the margin covers float rounding that differs between Macs and the animations'
// palettes. One changed word moves hundreds of pixels much further.
const channelSlack = 12

func TestMain(m *testing.M) {
	time.Local = time.UTC // as the generator draws
	os.Exit(m.Run())
}

// sameFonts skips where the pictures cannot be compared: no fonts, or font files other than the ones the pictures
// were drawn with, which draw other pixels from the same code.
func sameFonts(t *testing.T) {
	t.Helper()
	if err := render.FontError(); err != nil {
		t.Skipf("the pictures are drawn with macOS's Avenir Next Condensed and DIN fonts, which this machine lacks: %v", err)
	}
	have, err := Fonts()
	if err != nil {
		t.Skipf("the font files: %v", err)
	}
	want, err := os.ReadFile(filepath.Join(dir, FontsFile)) // #nosec G304 -- committed with the pictures
	if err != nil {
		t.Fatalf("%s: %v (run %s)", FontsFile, err, redraw)
	}
	if have != string(want) {
		t.Skipf("this Mac's font files differ from the ones the pictures were drawn with (%s):\n%s", FontsFile, have)
	}
}

// TestPicturesMatchTheCode draws every picture again and compares it with the committed one, so a change to a face,
// a colour or a scene that leaves the README showing the old deck fails here.
func TestPicturesMatchTheCode(t *testing.T) {
	sameFonts(t)
	for _, s := range Stills() {
		got, err := Still(s)
		if err != nil {
			t.Fatalf("%s: %v", s.Name, err)
		}
		want, err := readPNG(filepath.Join(dir, s.Name+".png"))
		if err != nil {
			t.Fatalf("%s.png: %v (run %s)", s.Name, err, redraw)
		}
		if n := changed(got, want); n != 0 {
			t.Errorf("%s.png: %s changed; run %s and look at it", s.Name, pixels(n), redraw)
		}
	}
	if raceDetector {
		// Drawing every frame takes minutes under the race detector, and the runtime's own tests run there. CI
		// compares the animations in a step without it.
		t.Log("animations not compared under the race detector")
		return
	}
	for _, c := range Clips() {
		got, err := Animate(c)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		want, err := readGIF(filepath.Join(dir, c.Name+".gif"))
		if err != nil {
			t.Fatalf("%s.gif: %v (run %s)", c.Name, err, redraw)
		}
		if len(got.Image) != len(want.Image) {
			t.Errorf("%s.gif: %d frames, the committed one has %d; run %s and look at it", c.Name, len(got.Image), len(want.Image), redraw)
			continue
		}
		for i := range got.Image {
			if got.Delay[i] != want.Delay[i] {
				t.Errorf("%s.gif: frame %d shows %d0 ms, the committed one %d0 ms; run %s", c.Name, i, got.Delay[i], want.Delay[i], redraw)
				break
			}
			if n := changed(rgba(got.Image[i]), rgba(want.Image[i])); n != 0 {
				t.Errorf("%s.gif: frame %d: %s changed; run %s and look at it", c.Name, i, pixels(n), redraw)
				break
			}
		}
	}
}

// Every picture has a name of its own and words for readers who cannot see it.
func TestEveryPictureHasANameAndWords(t *testing.T) {
	seen := map[string]bool{}
	check := func(name, alt string) {
		if name == "" || alt == "" {
			t.Errorf("picture %q has alt %q: both are needed", name, alt)
		}
		if seen[name] {
			t.Errorf("two pictures are named %q", name)
		}
		seen[name] = true
	}
	for _, s := range Stills() {
		check(s.Name, s.Alt)
	}
	for _, c := range Clips() {
		check(c.Name, c.Alt)
	}
}

// changed counts the pixels that differ by more than channelSlack in a colour channel; -1 for another size.
func changed(a, b *image.RGBA) int {
	if a.Bounds() != b.Bounds() {
		return -1
	}
	n := 0
	for i := 0; i+3 < len(a.Pix); i += 4 {
		for c := 0; c < 3; c++ {
			d := int(a.Pix[i+c]) - int(b.Pix[i+c])
			if d > channelSlack || d < -channelSlack {
				n++
				break
			}
		}
	}
	return n
}

func pixels(n int) string {
	if n < 0 {
		return "its size"
	}
	return fmt.Sprintf("%d pixels", n)
}

func rgba(m image.Image) *image.RGBA {
	out := image.NewRGBA(m.Bounds())
	draw.Draw(out, out.Bounds(), m, m.Bounds().Min, draw.Src)
	return out
}

func readPNG(path string) (*image.RGBA, error) {
	b, err := os.ReadFile(path) // #nosec G304 -- a committed picture under docs/media
	if err != nil {
		return nil, err
	}
	m, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	return rgba(m), nil
}

func readGIF(path string) (*gif.GIF, error) {
	b, err := os.ReadFile(path) // #nosec G304 -- a committed picture under docs/media
	if err != nil {
		return nil, err
	}
	return gif.DecodeAll(bytes.NewReader(b))
}
