package render

import (
	"image/color"
	"testing"

	"github.com/topazoo/deckd/internal/face"
)

// inkIn counts the pixels within 24 of col in the rows from y0 to y1.
func inkIn(t *testing.T, k face.Key, col color.NRGBA, y0, y1 int) int {
	t.Helper()
	b, _ := Draw(k)
	img := decodePNG(t, b)
	n := 0
	for y := y0; y < y1; y++ {
		for x := 0; x < img.Bounds().Dx(); x++ {
			c := img.RGBAAt(x, y)
			if absDiff(c.R, col.R) < 24 && absDiff(c.G, col.G) < 24 && absDiff(c.B, col.B) < 24 {
				n++
			}
		}
	}
	return n
}

func absDiff(a, b uint8) int {
	if a > b {
		return int(a - b)
	}
	return int(b - a)
}

// A quiet tile's state line takes its StateLane's colour, as a count's does: MORE's HOLD TO UNMUTE MIC (the Mac's mic
// is off, so nobody hears you in any call) drew in the same grey as every other word, and did not stand out (note 58).
func TestAQuietTilesStateLineTakesItsStateLane(t *testing.T) {
	k := face.Key{Kind: face.Tile, Icon: "dots-three-outline", Name: "MORE", State: "HOLD TO UNMUTE MIC", Lane: face.Quiet, StateLane: face.Turn}
	if n := inkIn(t, k, tAmber, 110, 144); n < 40 {
		t.Fatalf("the mute warning has %d amber pixels", n)
	}
	k.State, k.StateLane = "MAC AWAKE TILL 9AM", face.Work
	if n := inkIn(t, k, tBlue, 110, 144); n < 40 {
		t.Fatalf("the awake line has %d blue pixels", n)
	}
	k.StateLane = face.None
	if n := inkIn(t, k, tBlue, 110, 144) + inkIn(t, k, tAmber, 110, 144); n > 0 {
		t.Fatalf("a plain state line has %d coloured pixels", n)
	}
}
