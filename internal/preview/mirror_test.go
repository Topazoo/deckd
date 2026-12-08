package preview

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/render"
)

func TestMirrorWritesWhatWasSent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "live", "deck.png")
	m := NewMirror(path, 15, 5)
	m.wait = 10 * time.Millisecond
	b, _ := render.Draw(face.Key{Kind: face.Tile, Icon: "key", Name: "AWS", State: "SIGNED IN"})
	m.Key(5, b)
	m.Key(6, []byte("not a png")) // ignored
	m.Key(99, b)                  // ignored
	// The picture is written shortly after the last key; wait for it (a loaded CI runner can take a while).
	for i := 0; i < 500; i++ {
		if _, err := os.Stat(path); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 2*Margin+5*Key+4*Gap {
		t.Fatalf("width %d", img.Bounds().Dx())
	}
	// Key 5 is the first key of row 2: its middle is not the unlit black of key 0.
	x, y := Margin+Key/2, Margin+Key+Gap+Key/2
	r, g, bl, _ := img.At(x, y).RGBA()
	r0, g0, b0, _ := img.At(Margin+Key/2, Margin+Key/2).RGBA()
	if r == r0 && g == g0 && bl == b0 {
		t.Fatal("the sent key did not reach the picture")
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Fatalf("mirror file is %v, want 0600", st.Mode().Perm())
	}
}
