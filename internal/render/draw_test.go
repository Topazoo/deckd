package render

import (
	"bytes"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/face"
)

var sheetPath = flag.String("sheet", "", "write a contact sheet of the JS and Go keys to this PNG file")

type keyFixture struct {
	ID       string          `json:"id"`
	Key      face.Key        `json:"key"`
	Overflow []face.Overflow `json:"overflow"`
	PNG      string          `json:"png"`
}

func loadKeys(t testing.TB) []keyFixture {
	var fx struct {
		Keys []keyFixture `json:"keys"`
	}
	loadJSON(t, "testdata/local/keys.json", &fx)
	return fx.Keys
}

func decodePNG(t testing.TB, b []byte) *image.RGBA {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("decode png: %v", err)
	}
	out := image.NewRGBA(image.Rect(0, 0, img.Bounds().Dx(), img.Bounds().Dy()))
	draw.Draw(out, out.Bounds(), img, img.Bounds().Min, draw.Src)
	return out
}

// meanDiff is the mean absolute difference of the red, green and blue values of two pictures, from 0 to 1.
func meanDiff(a, b *image.RGBA) float64 {
	if a.Bounds() != b.Bounds() {
		return 1
	}
	var sum float64
	for i := 0; i < len(a.Pix); i += 4 {
		for c := 0; c < 3; c++ {
			sum += math.Abs(float64(a.Pix[i+c]) - float64(b.Pix[i+c]))
		}
	}
	return sum / (float64(len(a.Pix)/4) * 3 * 255)
}

func overflowKeys(of []face.Overflow) []string {
	out := make([]string, len(of))
	for i, o := range of {
		out[i] = fmt.Sprintf("%s|%q|%g|%g", o.Where, o.Text, o.Size, o.Over)
	}
	sort.Strings(out)
	return out
}

// TestKeysMatchJS draws every key of the fixture and compares it with the picture keys.mjs makes (rasterised by
// Chromium): mean difference at most 2.5% per key, and the same overflows.
func TestKeysMatchJS(t *testing.T) {
	needFonts(t)
	keys := loadKeys(t)
	if len(keys) < 60 {
		t.Fatalf("fixture has %d keys, want at least 60", len(keys))
	}
	type result struct {
		id       string
		js, gol  *image.RGBA
		diff     float64
		overflow []face.Overflow
	}
	var results []result
	worst, worstID, sum := 0.0, "", 0.0
	for _, k := range keys {
		want, err := os.ReadFile(filepath.Join("testdata", "local", k.PNG))
		if err != nil {
			t.Fatal(err)
		}
		js := decodePNG(t, want)
		b, of := Draw(k.Key)
		gol := decodePNG(t, b)
		d := meanDiff(js, gol)
		sum += d
		if d > worst {
			worst, worstID = d, k.ID
		}
		if d > 0.025 {
			t.Errorf("%s: mean difference %.2f%%, over 2.5%%", k.ID, d*100)
		}
		if g, w := overflowKeys(of), overflowKeys(k.Overflow); strings.Join(g, "\n") != strings.Join(w, "\n") {
			t.Errorf("%s: overflow\n  go %q\n  js %q", k.ID, g, w)
		}
		results = append(results, result{k.ID, js, gol, d, of})
	}
	t.Logf("%d keys; mean difference %.3f%%; worst %.3f%% (%s)", len(keys), sum/float64(len(keys))*100, worst*100, worstID)
	if *sheetPath == "" {
		return
	}
	var cells []sheetCell
	for _, r := range results {
		cells = append(cells, sheetCell{caption: fmt.Sprintf("%s  %.2f%%", r.id, r.diff*100), js: r.js, gol: r.gol})
	}
	for _, g := range goOnlyKeys() {
		b, _ := Draw(g.key)
		cells = append(cells, sheetCell{caption: g.id + "  Go only", gol: decodePNG(t, b)})
	}
	if err := writeSheet(*sheetPath, cells); err != nil {
		t.Fatal(err)
	}
	t.Logf("contact sheet: %s (%d pairs)", *sheetPath, len(cells))
}

type sheetCell struct {
	caption string
	js, gol *image.RGBA
}

// writeSheet lays the pairs out four to a row: the JS key on the left, the Go key on the right, a caption under.
func writeSheet(path string, cells []sheetCell) error {
	const (
		perRow = 4
		gap    = 4
		pad    = 18
		capH   = 22
	)
	cellW, cellH := 2*keySize+gap, keySize+capH
	rows := (len(cells) + perRow - 1) / perRow
	w, h := pad+perRow*(cellW+pad), pad+rows*(cellH+pad)
	c := newCanvasSize(w, h)
	draw.Draw(c.img, c.img.Bounds(), image.NewUniform(color.NRGBA{0x2b, 0x2d, 0x31, 0xff}), image.Point{}, draw.Src)
	for i, cell := range cells {
		x, y := pad+(i%perRow)*(cellW+pad), pad+(i/perRow)*(cellH+pad)
		for j, img := range []*image.RGBA{cell.js, cell.gol} {
			r := image.Rect(x+j*(keySize+gap), y, x+j*(keySize+gap)+keySize, y+keySize)
			if img == nil {
				draw.Draw(c.img, r, image.NewUniform(color.NRGBA{0x14, 0x15, 0x17, 0xff}), image.Point{}, draw.Src)
				continue
			}
			draw.Draw(c.img, r, img, image.Point{}, draw.Src)
		}
		c.text(cell.caption, float64(x), float64(y+keySize+16), 14, colInk, 600, anchorStart)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, c.img); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

func ptr[T any](v T) *T { return &v }

type namedKey struct {
	id  string
	key face.Key
}

// goOnlyKeys are the states with no JS face (Dim, Away, Ring) and the clamps for absurd input, for the contact sheet.
func goOnlyKeys() []namedKey {
	decide := face.Key{Kind: face.Session, Head: "repos", Name: "docs refresh", State: "MERGE #760", Lane: face.Decide, WaitMin: ptr(3.0)}
	turn := face.Key{Kind: face.Session, Head: "banking", Name: "invoices receipts", State: "YOUR TURN", Lane: face.Turn, WaitMin: ptr(8.0)}
	sign := face.Key{Kind: face.Object, Head: "SIGN", Name: "1Password", State: "AT THE MAC", Lane: face.Stall, Framed: true}
	gate := face.Key{Kind: face.Gate, Head: "api spec", Verb: "MERGE", Ref: "#760", Pips: []face.Pip{{OK: ptr(true)}, {OK: ptr(true)}, {OK: nil}}, WaitMin: ptr(2.0)}
	with := func(k face.Key, f func(*face.Key)) face.Key { f(&k); return k }
	var many []face.Pip
	for i := 0; i < 10; i++ {
		many = append(many, face.Pip{Name: fmt.Sprint("check", i), OK: ptr(i%2 == 0)})
	}
	return []namedKey{
		{"dim-decide", with(decide, func(k *face.Key) { k.Dim = true })},
		{"dim-turn", with(turn, func(k *face.Key) { k.Dim = true })},
		{"dim-gate", with(gate, func(k *face.Key) { k.Dim = true })},
		{"dim-usage", face.Key{Kind: face.Usage, Pct: ptr(80), Resets: "resets Tue", Dim: true}},
		{"away-decide", with(decide, func(k *face.Key) { k.Away = true })},
		{"away-turn", with(turn, func(k *face.Key) { k.Away = true })},
		{"away-work", face.Key{Kind: face.Session, Name: "globex finops", Lane: face.Work, Busy: true, Away: true}},
		{"away-stall", face.Key{Kind: face.Session, Name: "Dana PR", Lane: face.Stall, Away: true}},
		{"away-ok", face.Key{Kind: face.Big, Head: "NEXT", Name: "all clear", Lane: face.OK, Away: true}},
		{"away-quiet", face.Key{Kind: face.Session, Name: "initech", Lane: face.Quiet, Away: true}},
		{"away-stale", face.Key{Kind: face.Session, Name: "dev atlas", Lane: face.Work, StaleMin: ptr(6), Away: true}},
		{"away-gate", with(gate, func(k *face.Key) { k.Away = true })},
		{"away-usage-95", face.Key{Kind: face.Usage, Pct: ptr(95), Away: true}},
		{"away-dim-turn", with(turn, func(k *face.Key) { k.Away, k.Dim = true, true })},
		{"ring-1", with(sign, func(k *face.Key) { k.Ring = ptr(1.0) })},
		{"ring-0.8", with(sign, func(k *face.Key) { k.Ring = ptr(0.8) })},
		{"ring-0.5", with(sign, func(k *face.Key) { k.Ring = ptr(0.5) })},
		{"ring-0.1", with(sign, func(k *face.Key) { k.Ring = ptr(0.1) })},
		{"ring-0", with(sign, func(k *face.Key) { k.Ring = ptr(0.0) })},
		{"ring-unframed", face.Key{Kind: face.Object, Head: "SIGN", Name: "1Password", State: "AT THE MAC", Lane: face.Stall, Ring: ptr(0.62)}},
		{"ring-decide", with(decide, func(k *face.Key) { k.Ring = ptr(0.4) })},
		{"ring-dim", with(sign, func(k *face.Key) { k.Ring, k.Dim = ptr(0.7), true })},
		{"ring-away", with(sign, func(k *face.Key) { k.Ring, k.Away = ptr(0.7), true })},
		{"hold-dim", with(gate, func(k *face.Key) { k.HoldFill, k.Dim = 0.6, true })},
		{"flash-dim", with(turn, func(k *face.Key) { k.Flash, k.FlashOK, k.Dim = "SENT", true, true })},
		{"pct-1e15", face.Key{Kind: face.Usage, Pct: ptr(int(1e15)), Resets: "resets Mon"}},
		{"pct-neg", face.Key{Kind: face.Usage, Pct: ptr(-1), Resets: "resets Mon"}},
		{"wait-nan", with(turn, func(k *face.Key) { k.WaitMin = ptr(math.NaN()) })},
		{"wait-inf", with(decide, func(k *face.Key) { k.WaitMin = ptr(math.Inf(1)) })},
		{"wait-neg", with(decide, func(k *face.Key) { k.WaitMin = ptr(-5.0) })},
		{"pips-10", with(gate, func(k *face.Key) { k.Pips = many })},
		{"huge-name", face.Key{Kind: face.Session, Head: strings.Repeat("h", 5000), Name: strings.Repeat("word ", 20000), State: strings.Repeat("S", 3000), Lane: face.Work}},
		{"lane-unknown", face.Key{Kind: face.Object, Head: "LINK", Name: "Bank linking", State: "DOCS PAGE", Lane: "purple", HeadRight: "x", HeadRightLane: "teal"}},
		{"kind-unknown", face.Key{Kind: 42, Name: "nothing"}},
		{"stale-huge", face.Key{Kind: face.Session, Head: "repos", Name: "docs refresh", Lane: face.Work, StaleMin: ptr(math.MaxInt)}},
		{"limit-huge", face.Key{Kind: face.Usage, Limited: math.MaxInt, BackIn: "2:14"}},
		{"option-n-huge", face.Key{Kind: face.Option, N: -77777, Name: "Keep both tabs", Rec: true}},
		{"cjk-name", face.Key{Kind: face.Session, Head: "repos", Name: "東京 rollout", State: "WORKING", Lane: face.Work}},
		{"emoji-name", face.Key{Kind: face.Object, Head: "THREAD", Name: "launch \U0001F680 today", State: "READ"}},
	}
}

// TestGoOnlyKeys draws the states the JS has no face for and the clamps: no panic, a 144 x 144 PNG, overflow only
// where text did not fit.
func TestGoOnlyKeys(t *testing.T) {
	needFonts(t)
	for _, g := range goOnlyKeys() {
		b, of := Draw(g.key)
		img := decodePNG(t, b)
		if img.Bounds().Dx() != keySize || img.Bounds().Dy() != keySize {
			t.Errorf("%s: picture is %v", g.id, img.Bounds())
		}
		for _, o := range of {
			if o.Where == "panic" {
				t.Errorf("%s: panic: %s", g.id, o.Text)
			}
		}
		switch g.id {
		case "huge-name":
			if len(of) == 0 {
				t.Errorf("%s: no overflow recorded", g.id)
			}
		case "kind-unknown", "emoji-name":
			if len(of) == 0 {
				t.Errorf("%s: no overflow recorded", g.id)
			}
		case "pips-10":
			if len(of) != 1 || of[0].Where != "pips" {
				t.Errorf("%s: overflow %+v", g.id, of)
			}
		default:
			if len(of) > 0 {
				t.Errorf("%s: unexpected overflow %+v", g.id, of)
			}
		}
	}
}

// TestStates checks what Dim, Away and Ring do to the picture.
func TestStates(t *testing.T) {
	needFonts(t)
	base := face.Key{Kind: face.Session, Head: "repos", Name: "docs refresh", State: "MERGE #760", Lane: face.Decide, WaitMin: ptr(3.0)}
	full := decodePNG(t, must(Draw(base)))
	dimK := base
	dimK.Dim = true
	dim := decodePNG(t, must(Draw(dimK)))
	for i := 0; i < len(full.Pix); i += 4 {
		for c := 0; c < 3; c++ {
			if want := (int(full.Pix[i+c])*128 + 128) >> 8; int(dim.Pix[i+c]) != want {
				t.Fatalf("dim pixel %d: %d, want %d", i/4, dim.Pix[i+c], want)
			}
		}
	}
	awayK := base
	awayK.Away = true
	away := decodePNG(t, must(Draw(awayK)))
	// The away face of a decision is the frame alone, at 30%: the frame's top edge is lit, the middle is black.
	if r, g, b, _ := away.At(72, 3).RGBA(); r>>8 < 60 || r>>8 > 90 || g>>8 > 50 || b>>8 > 30 {
		t.Errorf("away frame colour %d %d %d", r>>8, g>>8, b>>8)
	}
	if r, g, b, _ := away.At(40, 90).RGBA(); r|g|b != 0 {
		t.Errorf("away face has text")
	}
	ringK := base
	ringK.Ring = ptr(0.5)
	ring := decodePNG(t, must(Draw(ringK)))
	// Half a ring: lit from the top centre clockwise to the bottom centre; the left side is the dark track.
	if c := ring.RGBAAt(140, 72); c.R != 0xff || c.G != 0x8a {
		t.Errorf("ring right side %v", c)
	}
	if c := ring.RGBAAt(3, 72); c != (color.RGBA{0x23, 0x27, 0x2e, 0xff}) {
		t.Errorf("ring left side %v, want the track", c)
	}
}

func must(b []byte, _ []face.Overflow) []byte { return b }

// TestDrawConcurrent draws keys from several goroutines at once (run with -race).
func TestDrawConcurrent(t *testing.T) {
	needFonts(t)
	keys := goOnlyKeys()
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				k := keys[(g*7+i)%len(keys)].key
				if b, _ := Draw(k); len(b) == 0 {
					t.Error("empty picture")
				}
			}
		}(g)
	}
	wg.Wait()
}

// TestDrawTime keeps every key, absurd ones included, well inside the budget of a few milliseconds.
func TestDrawTime(t *testing.T) {
	needFonts(t)
	if testing.Short() || raceEnabled {
		t.Skip("timing is not meaningful here")
	}
	for _, g := range goOnlyKeys() {
		Draw(g.key) // load fonts and caches
		start := time.Now()
		const n = 5
		for i := 0; i < n; i++ {
			Draw(g.key)
		}
		if per := time.Since(start) / n; per > 20*time.Millisecond {
			t.Errorf("%s: %v per key", g.id, per)
		}
	}
}

func BenchmarkDraw(b *testing.B) {
	if err := FontError(); err != nil {
		b.Skip(err)
	}
	keys := loadKeys(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Draw(keys[i%len(keys)].Key)
	}
}

func FuzzDraw(f *testing.F) {
	f.Add(1, "decide", "repos", "docs refresh", "MERGE #760", 3.0, 0, 50, 0.5, uint16(0), uint8(3))
	f.Add(2, "", "api spec", "#760", "UNAPPROVED", math.NaN(), -1, 1<<40, math.Inf(1), uint16(0xffff), uint8(255))
	f.Add(3, "ok", "", "", "", -1.0, 1<<30, -5, -1.0, uint16(0x0f0f), uint8(0))
	f.Add(6, "work", "a b c", strings.Repeat("long words ", 50), "x", 1e300, 7, 75, 2.0, uint16(0x00f0), uint8(9))
	f.Add(7, "turn", "\xff\xfe", "\u0301\u200d\U0001F600", "\x00", 0.0, 0, 90, 0.0, uint16(0x3333), uint8(1))
	f.Fuzz(func(t *testing.T, kind int, lane, head, name, state string, wait float64, stale, pct int, ring float64, flags uint16, npips uint8) {
		k := face.Key{
			Kind: face.Kind(kind % 10), Lane: face.Lane(lane), HeadRightLane: face.Lane(state),
			Head: head, HeadRight: state, Name: name, State: state, Verb: head, Ref: name, Refusal: state,
			Resets: name, BackIn: head, Lines: strings.Split(name, "\n"), N: stale, Limited: pct % 5, Flash: state,
			HoldFill: ring, Framed: flags&1 != 0, Busy: flags&2 != 0, Rec: flags&4 != 0, Chosen: flags&8 != 0,
			Dim: flags&16 != 0, Away: flags&32 != 0, FlashOK: flags&64 != 0,
		}
		if flags&128 != 0 {
			k.WaitMin = &wait
		}
		if flags&256 != 0 {
			k.StaleMin = &stale
		}
		if flags&512 != 0 {
			k.Pct = &pct
		}
		if flags&1024 != 0 {
			k.Ring = &ring
		}
		if flags&2048 == 0 {
			k.Flash = ""
		}
		if flags&4096 == 0 {
			k.Refusal = ""
		}
		for i := 0; i < int(npips); i++ {
			p := face.Pip{Name: head}
			if i%3 != 2 {
				p.OK = ptr(i%3 == 0)
			}
			k.Pips = append(k.Pips, p)
		}
		b, of := Draw(k)
		img, err := png.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatalf("bad png: %v", err)
		}
		if img.Bounds().Dx() != keySize || img.Bounds().Dy() != keySize {
			t.Fatalf("picture is %v", img.Bounds())
		}
		for _, o := range of {
			if o.Where == "panic" {
				t.Fatalf("panic: %s", o.Text)
			}
		}
	})
}

// BenchmarkDrawEdgeCases draws the Go-only keys: the states and the absurd input (a 100 kB name, 10 pips).
func BenchmarkDrawEdgeCases(b *testing.B) {
	if err := FontError(); err != nil {
		b.Skip(err)
	}
	keys := goOnlyKeys()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Draw(keys[i%len(keys)].key)
	}
}

func BenchmarkDrawHugeName(b *testing.B) {
	if err := FontError(); err != nil {
		b.Skip(err)
	}
	var k face.Key
	for _, g := range goOnlyKeys() {
		if g.id == "huge-name" {
			k = g.key
		}
	}
	for i := 0; i < b.N; i++ {
		Draw(k)
	}
}
