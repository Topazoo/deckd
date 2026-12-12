package render

import (
	"bytes"
	"image"
	"image/color"
	"math"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/face"
)

// lit counts the pixels in r brighter than black by more than a little: what a gauge drew there.
func lit(img image.Image, r image.Rectangle) int {
	n := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			if int(c.R)+int(c.G)+int(c.B) > 60 {
				n++
			}
		}
	}
	return n
}

// bright counts the pixels in r as light as the gauge's ink: words, a mark, a bar's fill.
func bright(img image.Image, r image.Rectangle) int {
	n := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA); c.R > 170 && c.G > 170 {
				n++
			}
		}
	}
	return n
}

// A meter draws its title, its reading and its bar whole, and its corner shows a mark only when its key has one:
// the meter of 2026-12-11 drew an arrow nobody asked for, and dropped its title.
func TestAMeterHasItsTitleAndOnlyTheMarkItAsksFor(t *testing.T) {
	needFonts(t)
	k := face.Key{Kind: face.Meter, Name: "BUILD", Pct: pct(42), State: "42 OF 100"}
	if _, over := Draw(k); len(over) > 0 {
		t.Fatalf("overflow: %+v", over)
	}
	corner := image.Rect(108, 8, 138, 38)
	if n := bright(drawn(t, k), corner); n > 0 {
		t.Errorf("a meter with no mark drew %d light pixels in its corner", n)
	}
	k.Mark = face.MarkOut
	if n := bright(drawn(t, k), corner); n == 0 {
		t.Error("a meter with a mark drew none")
	}
	if n := bright(drawn(t, face.Key{Kind: face.Meter, Name: "BUILD", Pct: pct(42)}), image.Rect(14, 12, 70, 34)); n == 0 {
		t.Error("the meter's title is not where a title goes")
	}
}

// A Loading stretch glides from one end to the other and back once a turn, the same length all the way.
func TestALoadingStretchGoesThereAndBack(t *testing.T) {
	f0, l0 := slideStretch(0)
	fHalf, _ := slideStretch(0.5)
	fQ, lQ := slideStretch(0.25)
	f3Q, _ := slideStretch(0.75)
	if f0 != 0 || math.Abs(fHalf+l0-1) > 1e-9 || l0 != lQ {
		t.Fatalf("ends: from %v at 0, %v at a half (length %v)", f0, fHalf, l0)
	}
	if math.Abs(fQ-f3Q) > 1e-9 || fQ <= f0 || fQ >= fHalf {
		t.Fatalf("a quarter turn %v and three quarters %v: not halfway on the way there and back", fQ, f3Q)
	}
	if f, _ := slideStretch(-0.25); math.Abs(f-f3Q) > 1e-9 {
		t.Fatalf("a phase below 0 is %v, not as three quarters", f)
	}
}

// A gauge turns amber at WarnAt and red at AlertAt; else it takes its own colours at its value, else the key's. A
// filled key keeps its ink: the fill already says the state.
func TestAGaugeTakesItsColourFromItsValue(t *testing.T) {
	k := face.Key{WarnAt: 0.8, AlertAt: 0.95}
	for _, c := range []struct {
		v    float64
		want color.NRGBA
	}{{0.5, tInk}, {0.8, tAmber}, {0.94, tAmber}, {0.95, tRedInk}, {1, tRedInk}} {
		if got := gaugeInk(k, tonePlain, tInk, c.v, true); got != c.want {
			t.Errorf("at %v: %v, want %v", c.v, got, c.want)
		}
	}
	if got := gaugeInk(k, toneLit, tInkDark, 0.99, true); got != tInkDark {
		t.Errorf("an amber key's gauge took %v", got)
	}
	if got := gaugeInk(k, tonePlain, tInk, 0.99, false); got != tInk {
		t.Errorf("a gauge with no value turned %v", got)
	}
	two := face.Key{Colors: []string{"#000000", "#ff8040"}}
	if got := gaugeInk(two, tonePlain, tInk, 0.5, true); got != (color.NRGBA{R: 128, G: 64, B: 32, A: 255}) {
		t.Errorf("halfway between two colours: %v", got)
	}
	one := face.Key{Colors: []string{"nope", "#b48cff"}}
	if got := gaugeInk(one, tonePlain, tInk, 0.1, true); got != hex(0xb48cff) {
		t.Errorf("the one colour that is a colour: %v", got)
	}
}

// Across a block of keys, LED blocks stay whole in every key: the gaps between keys fall between blocks and between
// bars, never through them, and every key of the block shows its share of the bars.
func TestLevelsKeepEachKeysBlocksWhole(t *testing.T) {
	full := make([]float64, 30)
	for i := range full {
		full[i] = 1
	}
	edges := []image.Rectangle{image.Rect(0, 0, 9, 144), image.Rect(135, 0, 144, 144), image.Rect(0, 0, 144, 11), image.Rect(0, 133, 144, 144)}
	for row := 0; row < 3; row++ {
		for col := 0; col < 5; col++ {
			k := face.Key{Kind: face.Levels, Levels: full, Segments: true, Wide: 5, Tall: 3, Col: col, Row: row}
			img := drawn(t, k)
			for _, e := range edges {
				if n := lit(img, e); n > 0 {
					t.Errorf("key %d,%d: %d lit pixels at its edge %v", col, row, n, e)
				}
			}
			if lit(img, image.Rect(9, 11, 135, 133)) == 0 {
				t.Errorf("key %d,%d: no bars", col, row)
			}
		}
	}
}

// A bar takes the colour of its Colors at each height: the bottom of a full bar in the first, its top in the last.
func TestALevelsBarIsColouredByHeight(t *testing.T) {
	for _, seg := range []bool{false, true} {
		img := drawn(t, face.Key{Kind: face.Levels, Levels: []float64{1}, Segments: seg, Colors: []string{"#00ff00", "#ff0000"}})
		low := color.NRGBAModel.Convert(img.At(72, 126)).(color.NRGBA) // in the bottom block (y 119 to 132)
		high := color.NRGBAModel.Convert(img.At(72, 35)).(color.NRGBA) // in the top one (y 29 to 42)
		if low.G <= low.R || high.R <= high.G {
			t.Errorf("segments %v: the bottom is %v and the top %v", seg, low, high)
		}
	}
}

// More bars than a block draws are left out and said, and the other gauge numbers are kept in range.
func TestGaugesAreKeptInBounds(t *testing.T) {
	_, over := Draw(face.Key{Kind: face.Levels, Levels: make([]float64, maxLevels+5)})
	if len(over) != 1 || over[0].Where != "levels" {
		t.Errorf("65 and more bars: %+v", over)
	}
	nan := math.NaN()
	k := sanitize(face.Key{Kind: face.Tile, Progress: &nan, WarnAt: nan, AlertAt: 3, Phase: math.Inf(1),
		Levels: []float64{-1, 0.5, 2, nan}, Colors: make([]string, 12)})
	if k.Progress != nil || k.WarnAt != 0 || k.AlertAt != 1 || k.Phase != 0 || len(k.Colors) != maxColors {
		t.Errorf("kept as %+v", k)
	}
	if want := []float64{0, 0.5, 1, 0}; len(k.Levels) != 4 || k.Levels[0] != want[0] || k.Levels[2] != want[2] || k.Levels[3] != want[3] {
		t.Errorf("levels kept as %v, want %v", k.Levels, want)
	}
}

// A tile's progress is drawn round its frame from the top centre clockwise: half done lights the right side, not the
// left; an amber tile's ring stays readable against its fill.
func TestATilesRingShowsHowFar(t *testing.T) {
	needFonts(t)
	half := 0.5
	img := drawn(t, face.Key{Kind: face.Tile, Icon: "cloud", Name: "UPLOAD", Progress: &half})
	right, left := image.Rect(138, 40, 142, 100), image.Rect(2, 40, 6, 100)
	if bright(img, right) == 0 || bright(img, left) > 0 {
		t.Errorf("half done: %d light pixels on the right, %d on the left", bright(img, right), bright(img, left))
	}
	if _, over := Draw(face.Key{Kind: face.Tile, Icon: "cloud", Name: "UPLOAD", Progress: &half, Lane: face.Turn}); len(over) > 0 {
		t.Errorf("an amber tile with a ring: %+v", over)
	}
}

// A dial's reading shrinks to fit its middle, and one that cannot is said, not cut.
func TestADialFitsItsReading(t *testing.T) {
	needFonts(t)
	if _, over := Draw(face.Key{Kind: face.Dial, Name: "DOWNLOAD", Reading: "1.2 GB", Pct: pct(60)}); len(over) > 0 {
		t.Errorf("1.2 GB: %+v", over)
	}
	if _, over := Draw(face.Key{Kind: face.Dial, Name: "DOWNLOAD", Reading: "1234567890 MB", Pct: pct(60)}); len(over) != 1 || over[0].Where != "reading" {
		t.Errorf("a reading too long: %+v", over)
	}
}

// A dial draws in about the time a meter does: stroking its arc took some 200 ms a draw where a meter takes half a
// millisecond, which held up a deck whose dial moved (review of PR 62). Measured against a meter drawn in the same run,
// so a slower machine or the race detector slows both: a fixed bound failed in CI at 54 ms under -race.
func TestADialDrawsQuickly(t *testing.T) {
	timeOf := func(k face.Key) time.Duration {
		start := time.Now()
		for i := 0; i < 8; i++ {
			Draw(k)
		}
		return time.Since(start) / 8
	}
	meter := timeOf(face.Key{Kind: face.Meter, Name: "CPU", Pct: pct(63)})
	dial := timeOf(face.Key{Kind: face.Dial, Name: "CPU", Pct: pct(63)})
	loading := timeOf(face.Key{Kind: face.Dial, Name: "INDEX", Loading: true, SlidePhase: 0.3})
	if dial > 20*meter || loading > 20*meter {
		t.Fatalf("a dial takes %v and a loading one %v to draw, a meter %v", dial, loading, meter)
	}
}

// A bar's peak at its own height lights no block above it, and bars that do not split evenly across a block keep one
// width in every key.
func TestLevelsPeaksAndWidths(t *testing.T) {
	plain := drawn(t, face.Key{Kind: face.Levels, Levels: []float64{0.4}, Segments: true})
	peaked := drawn(t, face.Key{Kind: face.Levels, Levels: []float64{0.4}, Peaks: []float64{0.4}, Segments: true})
	if meanDiff(rgba(plain), rgba(peaked)) != 0 {
		t.Error("a peak at the bar's own height lit a block above it")
	}
	ten := []float64{1, 1, 1, 1, 1, 1, 1, 1, 1, 1}
	widths := map[int]bool{}
	for col := 0; col < 3; col++ {
		img := drawn(t, face.Key{Kind: face.Levels, Levels: ten, Wide: 3, Col: col})
		run, best := 0, 0
		for x := 0; x < 144; x++ { // the widest run of lit pixels across the middle row: one bar's width
			if lit(img, image.Rect(x, 72, x+1, 73)) > 0 {
				run++
				best = max(best, run)
			} else {
				run = 0
			}
		}
		widths[best] = true
	}
	if len(widths) != 1 {
		t.Errorf("10 bars over 3 keys: widths %v", widths)
	}
}

func rgba(img image.Image) *image.RGBA {
	out := image.NewRGBA(img.Bounds())
	for y := 0; y < 144; y++ {
		for x := 0; x < 144; x++ {
			out.Set(x, y, img.At(x, y))
		}
	}
	return out
}

// A levels key's blocks, bars and peaks stand on whole device pixels: every 2 x 2 square of the drawing is one colour,
// so the picture sent at the device's size (DrawAt) has no edge blurred across a device pixel.
func TestLevelsStandOnWholeDevicePixels(t *testing.T) {
	vals := []float64{0.13, 0.57, 0.91, 0.33, 0.72, 0.05, 0.48, 0.66, 0.21, 0.84}
	peaks := []float64{0.3, 0.61, 0.95, 0.4, 0.8, 0.12, 0.5, 0.7, 0.33, 0.9}
	for _, seg := range []bool{true, false} {
		for _, wide := range []int{1, 3, 5} {
			for row := 0; row < 2; row++ {
				for col := 0; col < wide; col++ {
					k := face.Key{Kind: face.Levels, Levels: vals, Peaks: peaks, Segments: seg, Wide: wide, Tall: 2, Col: col, Row: row}
					img := drawn(t, k)
					for y := 0; y < keySize; y += 2 {
						for x := 0; x < keySize; x += 2 {
							c := img.At(x, y)
							if img.At(x+1, y) != c || img.At(x, y+1) != c || img.At(x+1, y+1) != c {
								t.Fatalf("segments %v, %d wide, key %d,%d: the device pixel at %d,%d is split", seg, wide, col, row, x/2, y/2)
							}
						}
					}
				}
			}
		}
	}
}

// A picture sent at the device's size is the drawing halved, each pixel the mean of the four it covers.
func TestHalveTakesTheMeanOfFour(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 4, 2))
	for i, v := range []uint8{0, 10, 20, 30, 40, 50, 60, 70} {
		src.Pix[i*4], src.Pix[i*4+1], src.Pix[i*4+2], src.Pix[i*4+3] = v, 255-v, 7, 255
	}
	got := halve(src)
	if got.Rect.Dx() != 2 || got.Rect.Dy() != 1 {
		t.Fatalf("size %v, want 2 x 1", got.Rect)
	}
	// left: (0+10+40+50)/4 = 25; right: (20+30+60+70)/4 = 45
	if got.Pix[0] != 25 || got.Pix[4] != 45 || got.Pix[1] != 230 || got.Pix[2] != 7 || got.Pix[3] != 255 {
		t.Errorf("halved pixels %v", got.Pix)
	}
	png, _ := DrawAt(face.Key{Kind: face.Tile, Name: "TEST"}, DevicePixels)
	if img := decodePNG(t, png); img.Bounds().Dx() != DevicePixels || img.Bounds().Dy() != DevicePixels {
		t.Errorf("DrawAt made %v, want %d px square", img.Bounds(), DevicePixels)
	}
}

// The plain fill of a rectangle on whole pixels paints exactly what the rasterizer did, edges and clipping included.
func TestSolidRectPaintsWhatTheRasterizerDoes(t *testing.T) {
	col := color.NRGBA{0x8c, 0xc8, 0x3c, 0xff}
	for _, r := range [][4]float64{{10, 20, 24, 14}, {0, 0, 144, 144}, {-6, 130, 20, 30}, {100, 3, 1, 1}, {50, 50, 0, 9}} {
		a, b := newCanvas(), newCanvas()
		var p path
		p.rect(r[0], r[1], r[2], r[3])
		a.fill(&p, col)
		b.fillRect(r[0], r[1], r[2], r[3], col)
		if !bytes.Equal(a.img.Pix, b.img.Pix) {
			t.Errorf("rectangle %v: the plain fill differs from the rasterizer", r)
		}
	}
}
