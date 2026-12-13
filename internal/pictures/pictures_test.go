package pictures

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/face"
)

// gifOf is an animated GIF of frames w x h, each a solid colour of its own and shown for delay hundredths of a second.
func gifOf(t *testing.T, frames, w, h, delay int) []byte {
	t.Helper()
	pal := color.Palette{color.Transparent}
	for i := range frames {
		pal = append(pal, color.RGBA{uint8(30 + 40*i), uint8(200 - 30*i), 90, 255})
	}
	g := &gif.GIF{}
	for i := range frames {
		m := image.NewPaletted(image.Rect(0, 0, w, h), pal)
		for j := range m.Pix {
			m.Pix[j] = uint8(i + 1)
		}
		g.Image = append(g.Image, m)
		g.Delay = append(g.Delay, delay)
	}
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, g); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// fakeCurl writes data where curl was told to write, and keeps each call.
type fakeCurl struct {
	mu    sync.Mutex
	calls [][]string
	data  []byte
	err   error
}

func (f *fakeCurl) run(_ context.Context, name string, args ...string) ([]byte, error) {
	f.mu.Lock()
	f.calls = append(f.calls, append([]string{name}, args...))
	data, err := f.data, f.err
	f.mu.Unlock()
	for i, a := range args {
		if a == "--output" && i+1 < len(args) {
			if werr := os.WriteFile(args[i+1], data, 0o600); werr != nil {
				return nil, werr
			}
			return nil, err // a failed fetch leaves what it got, as curl can
		}
	}
	return nil, errors.New("no --output")
}

// loaded makes a store with the gallery's items as its sequence, whose ready calls can be waited for.
func loaded(t *testing.T, items []config.GalleryItem, cache string, run Runner) (*Store, func()) {
	t.Helper()
	done := make(chan struct{}, 64)
	g := New(cache, run, func() { done <- struct{}{} }, nil)
	addrs := make([]string, 0, len(items))
	for _, it := range items {
		addrs = append(addrs, it.Image)
	}
	g.Sequence(addrs)
	return g, func() {
		t.Helper()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("no picture finished loading")
		}
	}
}

func keyOf(addr string, col, row int, phase float64) face.Key {
	return face.Key{Kind: face.Picture, Image: addr, Span: 3, Col: col, Row: row, Anim: face.AnimPlay, Phase: phase}
}

// An https picture is fetched once, with curl kept to https (redirects too), a size limit and a time limit, and the
// address after "--" so it can never be read as an option; it is kept, so the next start does not fetch it again.
func TestAnHTTPSPictureIsFetchedOnceAndKept(t *testing.T) {
	addr := "https://pictures.example.com/aurora.gif"
	cache := t.TempDir()
	curl := &fakeCurl{data: gifOf(t, 2, 4, 4, 10)}
	g, wait := loaded(t, []config.GalleryItem{{Name: "Aurora", Image: addr}}, cache, curl.run)
	if _, ok, why := g.Part(keyOf(addr, 1, 1, 0)); ok || why != "" {
		t.Fatalf("first draw: ok %v why %q, want loading", ok, why)
	}
	wait()
	part, ok, why := g.Part(keyOf(addr, 1, 1, 0))
	if !ok || why != "" || part.Bounds().Dx() != keyPx || part.Bounds().Dy() != keyPx {
		t.Fatalf("loaded: ok %v why %q part %v", ok, why, part)
	}
	if len(curl.calls) != 1 {
		t.Fatalf("%d fetches, want 1", len(curl.calls))
	}
	call := curl.calls[0]
	after := func(flag string) string {
		if i := slices.Index(call, flag); i >= 0 && i+1 < len(call) {
			return call[i+1]
		}
		return ""
	}
	if call[0] != curlPath || !slices.Contains(call, "--fail") {
		t.Errorf("curl call %q", call)
	}
	for flag, want := range map[string]string{"--proto": "=https", "--proto-redir": "=https", "--max-filesize": "8388608",
		"--max-time": "30", "--": addr} {
		if got := after(flag); got != want {
			t.Errorf("curl %s %q, want %q", flag, got, want)
		}
	}
	if call[len(call)-1] != addr || call[len(call)-2] != "--" {
		t.Errorf("the address is not last, after --: %q", call)
	}
	if out := curl.calls[0][slices.Index(curl.calls[0], "--output")+1]; filepath.Dir(out) != cache || !strings.HasSuffix(out, ".gif.part") {
		t.Errorf("curl writes to %s, want a .part file in the cache", out)
	}
	again, wait2 := loaded(t, []config.GalleryItem{{Name: "Aurora", Image: addr}}, cache, curl.run)
	again.Part(keyOf(addr, 0, 0, 0))
	wait2()
	if len(curl.calls) != 1 {
		t.Fatalf("a kept picture was fetched again: %d fetches", len(curl.calls))
	}
}

// A picture that cannot be shown says why on its key, in a few words; a failed fetch leaves nothing half-written.
func TestAPictureThatCannotBeShownSaysWhy(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	cases := map[string]string{
		filepath.Join(dir, "missing.gif"):                "not found",
		write("text.gif", []byte("hello")):               "not a picture",
		write("wide.gif", gifOf(t, 1, maxSide+1, 2, 10)): "too big",
		"https://pictures.example.com/gone.gif":          "could not fetch",
	}
	curl := &fakeCurl{data: []byte("half a pic"), err: errors.New("exit status 22: The requested URL returned error: 404")}
	for addr, want := range cases {
		cache := t.TempDir()
		g, wait := loaded(t, []config.GalleryItem{{Name: "x", Image: addr}}, cache, curl.run)
		g.Part(keyOf(addr, 1, 1, 0))
		wait()
		if _, ok, why := g.Part(keyOf(addr, 1, 1, 0)); ok || why != want {
			t.Errorf("%s: ok %v why %q, want %q", filepath.Base(addr), ok, why, want)
		}
		if left, _ := filepath.Glob(filepath.Join(cache, "*")); len(left) != 0 {
			t.Errorf("%s: left %v in the cache", filepath.Base(addr), left)
		}
	}
}

// A GIF's frames follow their delays and loop; a delay of 0 or 10 ms plays as 100 ms, as browsers play it; a still
// picture is its one frame at any time.
func TestFramesFollowTheirDelays(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "three.gif")
	if err := os.WriteFile(p, gifOf(t, 3, 2, 2, 5), 0o600); err != nil {
		t.Fatal(err)
	}
	frames, ends, err := decode(mustRead(t, p))
	if err != nil {
		t.Fatal(err)
	}
	pic := &picture{frames: frames, ends: ends, total: ends[len(ends)-1]}
	for at, want := range map[float64]int{0: 0, 0.049: 0, 0.051: 1, 0.11: 2, 0.151: 0, 1.11: 1, -3: 0} {
		if got := pic.frameAt(at); got != want {
			t.Errorf("at %v s: frame %d, want %d", at, got, want)
		}
	}
	_, quick, _ := decode(gifOf(t, 2, 2, 2, 1))
	if quick[0] != 100*time.Millisecond {
		t.Errorf("a 10 ms delay plays for %v, want 100 ms", quick[0])
	}
	still := &picture{frames: frames[:1], ends: []time.Duration{0}}
	if still.frameAt(12.3) != 0 {
		t.Error("a still picture changed frame")
	}
}

func mustRead(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Each key shows its share of the square the picture fills, gaps included: of a 3 x 3 picture drawn across 3 x 3
// keys, each key is one source pixel, whole, because what falls under the gaps is hidden.
func TestAKeyShowsItsShareOfTheSquare(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 3, 3))
	colour := func(c, r int) color.RGBA { return color.RGBA{uint8(20 + 80*c), uint8(20 + 80*r), 200, 255} }
	for r := range 3 {
		for c := range 3 {
			src.SetRGBA(c, r, colour(c, r))
		}
	}
	square := blockOf(src, 3, 3)
	if square.Bounds().Dx() != 3*keyPx+2*gapPx {
		t.Fatalf("square %v", square.Bounds())
	}
	for r := range 3 {
		for c := range 3 {
			x, y := c*(keyPx+gapPx), r*(keyPx+gapPx)
			part := square.SubImage(image.Rect(x, y, x+keyPx, y+keyPx)).(*image.RGBA)
			for _, at := range []image.Point{{x, y}, {x + keyPx - 1, y + keyPx - 1}, {x + keyPx/2, y + keyPx/2}} {
				if got := part.RGBAAt(at.X, at.Y); got != colour(c, r) {
					t.Fatalf("key %d,%d at %v: %v, want %v", c, r, at, got, colour(c, r))
				}
			}
		}
	}
}

// A small picture scaled up twice or more keeps sharp pixels; a large one is scaled smoothly.
func TestSmallPicturesStaySharp(t *testing.T) {
	colours := func(m *image.RGBA) int {
		seen := map[color.RGBA]bool{}
		for y := m.Bounds().Min.Y; y < m.Bounds().Max.Y; y++ {
			for x := m.Bounds().Min.X; x < m.Bounds().Max.X; x++ {
				seen[m.RGBAAt(x, y)] = true
			}
		}
		return len(seen)
	}
	checker := func(n int) *image.RGBA {
		m := image.NewRGBA(image.Rect(0, 0, n, n))
		for y := range n {
			for x := range n {
				if (x+y)%2 == 0 {
					m.SetRGBA(x, y, color.RGBA{255, 255, 255, 255})
				} else {
					m.SetRGBA(x, y, color.RGBA{0, 0, 0, 255})
				}
			}
		}
		return m
	}
	if n := colours(blockOf(checker(20), 3, 3)); n > 2 {
		t.Errorf("a 20-pixel picture across 3 x 3 keys has %d colours, want its own 2 (sharp)", n)
	}
	if n := colours(blockOf(checker(400), 3, 3)); n <= 2 {
		t.Errorf("a 400-pixel picture has %d colours, want blending (smooth)", n)
	}
}

// Frames are drawn as a browser draws them: a frame whose disposal clears its area leaves the next frame on an empty
// canvas there; one that keeps it leaves it under the next.
func TestFramesComeTogetherAsInABrowser(t *testing.T) {
	pal := color.Palette{color.Transparent, color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}}
	red := image.NewPaletted(image.Rect(0, 0, 2, 2), pal)
	for i := range red.Pix {
		red.Pix[i] = 1
	}
	dot := image.NewPaletted(image.Rect(0, 0, 1, 1), pal)
	dot.Pix[0] = 2
	for _, c := range []struct {
		disposal byte
		corner   color.RGBA // the frame-two pixel the dot does not cover
	}{
		{gif.DisposalNone, color.RGBA{255, 0, 0, 255}},
		{gif.DisposalBackground, color.RGBA{}},
	} {
		frames, _ := composite(&gif.GIF{Image: []*image.Paletted{red, dot}, Delay: []int{10, 10},
			Disposal: []byte{c.disposal, gif.DisposalNone}, Config: image.Config{Width: 2, Height: 2}})
		if got := frames[1].RGBAAt(0, 0); got != (color.RGBA{0, 0, 255, 255}) {
			t.Errorf("disposal %d: the dot is %v", c.disposal, got)
		}
		if got := frames[1].RGBAAt(1, 1); got != c.corner {
			t.Errorf("disposal %d: the corner is %v, want %v", c.disposal, got, c.corner)
		}
	}
}

// Drawing a gallery picture loads its two neighbours too, wrapping at the ends; what was loaded stays while it fits
// the budget.
func TestDrawingAPictureLoadsItsNeighbours(t *testing.T) {
	dir := t.TempDir()
	var items []config.GalleryItem
	for i := range 5 {
		p := filepath.Join(dir, string(rune('a'+i))+".gif")
		if err := os.WriteFile(p, gifOf(t, 1, 2, 2, 10), 0o600); err != nil {
			t.Fatal(err)
		}
		items = append(items, config.GalleryItem{Name: p, Image: p})
	}
	g, wait := loaded(t, items, t.TempDir(), (&fakeCurl{}).run)
	g.Part(keyOf(items[2].Image, 0, 0, 0))
	for range 3 {
		wait()
	}
	if got := strings.Join(held(g), " "); got != "b.gif c.gif d.gif" {
		t.Fatalf("on c: %s", got)
	}
	g.Part(keyOf(items[4].Image, 0, 0, 0))
	for range 2 {
		wait()
	}
	if got := strings.Join(held(g), " "); got != "a.gif b.gif c.gif d.gif e.gif" {
		t.Fatalf("on e: %s", got)
	}
}

// held is the pictures a store keeps, by file name.
func held(g *Store) []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []string
	for a := range g.pics {
		out = append(out, filepath.Base(a))
	}
	sort.Strings(out)
	return out
}

// A picture not drawn for ten minutes is let go; over the budget, the least lately drawn goes first, but never one
// drawn in the last moments.
func TestPicturesNotDrawnAreLetGo(t *testing.T) {
	dir := t.TempDir()
	var addrs []string
	for i := range 3 {
		p := filepath.Join(dir, string(rune('a'+i))+".png")
		if err := os.WriteFile(p, pngOf(t, 10, 10), 0o600); err != nil {
			t.Fatal(err)
		}
		addrs = append(addrs, p)
	}
	g, wait := loaded(t, nil, t.TempDir(), (&fakeCurl{}).run)
	clock := time.Date(2026, 3, 4, 10, 0, 0, 0, time.UTC)
	g.now = func() time.Time { return clock }
	tile := func(a string) face.Key { return face.Key{Kind: face.Tile, Image: a} }
	g.Part(tile(addrs[0]))
	wait()
	clock = clock.Add(11 * time.Minute)
	g.Part(tile(addrs[1]))
	wait()
	if got := strings.Join(held(g), " "); got != "b.png" {
		t.Fatalf("after ten minutes without a: %s", got)
	}
	g.budget = 250 // room for two 10 x 10 pictures and a half
	clock = clock.Add(5 * time.Second)
	g.Part(tile(addrs[0])) // a again, 5 s after b
	wait()
	clock = clock.Add(5 * time.Second)
	g.Part(tile(addrs[2])) // c, 5 s after that: three pictures, over the budget
	wait()
	g.Part(tile(addrs[2]))
	if got := strings.Join(held(g), " "); got != "a.png c.png" {
		t.Fatalf("over the budget, b (drawn 10 s ago) should go before a (5 s ago): %s", got)
	}
	g.budget = 150 // room for one and a half
	clock = clock.Add(time.Second)
	g.Part(tile(addrs[1]))
	wait()
	g.Part(tile(addrs[1]))
	if got := strings.Join(held(g), " "); got != "b.png c.png" {
		t.Fatalf("c was drawn a second ago, so it stays over the budget; a goes: %s", got)
	}
}

// pngOf is a w x h PNG of one colour.
func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range m.Pix {
		m.Pix[i] = 200
	}
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// A tile gets its picture's frame whole, to fit in its icon's place; a picture key gets its share of the square.
func TestATileGetsTheWholeFrame(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sprite.gif")
	if err := os.WriteFile(p, gifOf(t, 2, 12, 8, 10), 0o600); err != nil {
		t.Fatal(err)
	}
	g, wait := loaded(t, nil, t.TempDir(), (&fakeCurl{}).run)
	g.Part(face.Key{Kind: face.Tile, Image: p})
	wait()
	whole, ok, _ := g.Part(face.Key{Kind: face.Tile, Image: p, Phase: 0.15})
	if !ok || whole.Bounds().Dx() != 12 || whole.Bounds().Dy() != 8 {
		t.Fatalf("a tile's picture: %v %v", ok, whole.Bounds())
	}
	if got := color.RGBAModel.Convert(whole.At(0, 0)); got != (color.RGBA{70, 170, 90, 255}) {
		t.Fatalf("at 0.15 s the second frame shows: %v", got)
	}
	part, ok, _ := g.Part(face.Key{Kind: face.Picture, Image: p})
	if !ok || part.Bounds().Dx() != keyPx || part.Bounds().Dy() != keyPx {
		t.Fatalf("a picture key's share: %v %v", ok, part.Bounds())
	}
}

// The clock moves a key only when its picture's frame changes, and not at all for a still picture or one that has
// not arrived; each of those has a phase of its own, so the key is drawn again when the picture arrives.
func TestTheClockFollowsTheFrames(t *testing.T) {
	dir := t.TempDir()
	anim, still := filepath.Join(dir, "anim.gif"), filepath.Join(dir, "still.png")
	g2 := gifOf(t, 2, 4, 4, 10)
	// frames of 100 ms and 200 ms: ends at 0.1 and 0.3 s
	gg, err := gif.DecodeAll(bytes.NewReader(g2))
	if err != nil {
		t.Fatal(err)
	}
	gg.Delay = []int{10, 20}
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, gg); err != nil {
		t.Fatal(err)
	}
	for f, data := range map[string][]byte{anim: b.Bytes(), still: pngOf(t, 4, 4)} {
		if err := os.WriteFile(f, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	g, wait := loaded(t, nil, t.TempDir(), (&fakeCurl{}).run)
	k := face.Key{Kind: face.Tile, Image: anim}
	if ph, moves := g.Clock(k, 0.5); ph != PhaseLoading || moves {
		t.Fatalf("before it is drawn: %v %v", ph, moves)
	}
	g.Part(k)
	wait()
	for _, c := range []struct{ t, want float64 }{{0, 0}, {0.05, 0}, {0.15, 0.1}, {0.29, 0.1}, {0.35, 0.3}, {0.45, 0.4}} {
		ph, moves := g.Clock(k, c.t)
		if !moves || ph < c.want-1e-9 || ph > c.want+1e-9 {
			t.Errorf("at %.2f s: %v %v, want %v", c.t, ph, moves, c.want)
		}
	}
	s := face.Key{Kind: face.Tile, Image: still}
	g.Part(s)
	wait()
	if ph, moves := g.Clock(s, 7.3); ph != 0 || moves {
		t.Fatalf("a still picture: %v %v", ph, moves)
	}
	gone := face.Key{Kind: face.Tile, Image: filepath.Join(dir, "missing.png")}
	g.Part(gone)
	wait()
	if ph, moves := g.Clock(gone, 1); ph != PhaseFailed || moves {
		t.Fatalf("a picture that cannot be shown: %v %v", ph, moves)
	}
}

// A picture that failed is tried again once 30 s have passed, when it is drawn.
func TestAFailedPictureIsTriedAgain(t *testing.T) {
	p := filepath.Join(t.TempDir(), "later.png")
	g, wait := loaded(t, nil, t.TempDir(), (&fakeCurl{}).run)
	clock := time.Date(2026, 3, 4, 10, 0, 0, 0, time.UTC)
	g.now = func() time.Time { return clock }
	k := face.Key{Kind: face.Tile, Image: p}
	g.Part(k)
	wait()
	if _, ok, why := g.Part(k); ok || why != "not found" {
		t.Fatalf("before the file: %v %q", ok, why)
	}
	if err := os.WriteFile(p, pngOf(t, 3, 3), 0o600); err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(10 * time.Second)
	if _, ok, _ := g.Part(k); ok {
		t.Fatal("tried again before 30 s")
	}
	clock = clock.Add(25 * time.Second)
	g.Part(k)
	wait()
	if _, ok, why := g.Part(k); !ok {
		t.Fatalf("after 30 s: %q", why)
	}
}

// A picture sent as data is kept under a short name and shown from it; one that is not base64 image data says so.
// A picture made of frames plays them at its frame rate; frames of different sizes, or frames made of frames, cannot
// be shown.
func TestPicturesSentAsDataAndMadeOfFrames(t *testing.T) {
	data := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngOf(t, 5, 5))
	addr := Name(data)
	if !strings.HasPrefix(addr, "data:") || len(addr) > 40 || Name(data) != addr {
		t.Fatalf("name %q", addr)
	}
	if Name("~/pictures/sun.png") != "~/pictures/sun.png" || Name("data:text/plain;base64,aGk=") != "data:invalid" ||
		Name("data:image/png,raw") != "data:invalid" {
		t.Fatal("names of other addresses")
	}
	g, wait := loaded(t, nil, t.TempDir(), (&fakeCurl{}).run)
	g.Part(face.Key{Kind: face.Tile, Image: addr})
	wait()
	if m, ok, why := g.Part(face.Key{Kind: face.Tile, Image: addr}); !ok || m.Bounds().Dx() != 5 {
		t.Fatalf("a picture sent as data: %v %q", ok, why)
	}
	g.Part(face.Key{Kind: face.Tile, Image: "data:invalid"})
	wait()
	if _, ok, why := g.Part(face.Key{Kind: face.Tile, Image: "data:invalid"}); ok || why != "not a picture" {
		t.Fatalf("an address that is not a picture: %q", why)
	}

	dir := t.TempDir()
	var srcs []string
	for i := range 3 {
		f := filepath.Join(dir, string(rune('a'+i))+".png")
		if err := os.WriteFile(f, pngOf(t, 6, 6), 0o600); err != nil {
			t.Fatal(err)
		}
		srcs = append(srcs, f)
	}
	frames := Frames(append(srcs, "data:image/png;base64,"+base64.StdEncoding.EncodeToString(pngOf(t, 6, 6))), 10)
	k := face.Key{Kind: face.Tile, Image: frames}
	g.Part(k)
	wait()
	if ph, moves := g.Clock(k, 0.25); !moves || ph < 0.2-1e-9 || ph > 0.2+1e-9 {
		t.Fatalf("4 frames at 10 a second, at 0.25 s: %v %v", ph, moves)
	}
	if Frames(srcs, 500) != Frames(srcs, 120) || Frames(srcs, 121) != Frames(srcs, 120) || Frames(srcs, 0) != Frames(srcs, 1) ||
		Frames(srcs, 119) == Frames(srcs, 120) || Frames(srcs, 60) == Frames(srcs, 120) {
		t.Fatal("a frame rate is 1 to 120: over 120 is 120, under 1 is 1")
	}
	big := filepath.Join(dir, "big.png")
	if err := os.WriteFile(big, pngOf(t, 7, 6), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{Frames([]string{srcs[0], big}, 10), Frames([]string{frames}, 10), Frames(nil, 10)} {
		g.Part(face.Key{Kind: face.Tile, Image: bad})
		wait()
		if _, ok, why := g.Part(face.Key{Kind: face.Tile, Image: bad}); ok || why != "not a picture" {
			t.Errorf("%s: %v %q", bad, ok, why)
		}
	}
}

// Part hands each key of the square its own share: a 3 x 3 picture across 3 x 3 keys gives each key one source pixel.
func TestPartIsTheKeysShare(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 3, 3))
	colour := func(c, r int) color.RGBA { return color.RGBA{uint8(20 + 80*c), uint8(20 + 80*r), 200, 255} }
	for r := range 3 {
		for c := range 3 {
			src.SetRGBA(c, r, colour(c, r))
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, src); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "grid.png")
	if err := os.WriteFile(p, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	g, wait := loaded(t, []config.GalleryItem{{Name: "grid", Image: p}}, t.TempDir(), (&fakeCurl{}).run)
	g.Part(keyOf(p, 0, 0, 0))
	wait()
	for r := range 3 {
		for c := range 3 {
			part, ok, why := g.Part(keyOf(p, c, r, 0))
			if !ok {
				t.Fatalf("key %d,%d: %q", c, r, why)
			}
			min, max := part.Bounds().Min, part.Bounds().Max
			for _, at := range []image.Point{min, {max.X - 1, max.Y - 1}} {
				if got := color.RGBAModel.Convert(part.At(at.X, at.Y)); got != colour(c, r) {
					t.Fatalf("key %d,%d at %v: %v, want %v", c, r, at, got, colour(c, r))
				}
			}
		}
	}
	if _, ok, why := g.Part(keyOf(p, 3, 0, 0)); ok || why == "" {
		t.Fatalf("a key outside the square: ok %v why %q", ok, why)
	}
}

// A frame's start in float seconds finds that frame, whole frame after whole frame: cutting the nanoseconds found the
// frame before 34 times in 1,200 frames of a 24 fps animation, which showed it twice and skipped the next.
func TestFrameAtFindsEachWholeFrame(t *testing.T) {
	step := time.Second / 24
	p := &picture{frames: make([]*image.RGBA, 120)}
	for i := range p.frames {
		p.ends = append(p.ends, time.Duration(i+1)*step)
	}
	p.total = p.ends[len(p.ends)-1]
	for n := 0; n < 1200; n++ {
		if got := p.frameAt(float64(n) * step.Seconds()); got != n%120 {
			t.Fatalf("frame %d: found %d", n, got)
		}
	}
}
