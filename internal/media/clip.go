package media

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/device"
	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/layout"
	"github.com/topazoo/deckd/internal/pictures"
	"github.com/topazoo/deckd/internal/preview"
	"github.com/topazoo/deckd/internal/render"
)

// Clip is a short animation of the deck: a scene, then presses and changes, drawn frame by frame by the real runtime
// (package device) on a fake clock, so the GIF shows what the device shows, hold fills and flashes included.
type Clip struct {
	Name  string // the file's name, without .gif
	Alt   string // what it shows, for the README
	Scene Scene
	Steps []Step
	// Result is what an action reports when it runs, as the real one would (the deck runs nothing here).
	Result func(a layout.Action, hold bool) layout.Outcome
}

// Step is one moment of a clip: after Wait, press a key (Down) or let it go (Up), by its index plus one (key 1 is
// the top left), and change what the deck reads (Change).
type Step struct {
	Wait     time.Duration
	Down, Up int
	Change   func(s *Scene)
}

// clipEnd is how long the last frame stays before the GIF starts again.
const clipEnd = 2 * time.Second

// Animate plays a clip and returns its frames, one per runtime frame, with identical frames joined.
func Animate(c Clip) (*gif.GIF, error) {
	in, err := c.Scene.Input()
	if err != nil {
		return nil, fmt.Errorf("%s: settings: %w", c.Name, err)
	}
	var mu sync.Mutex
	now, scene := T0, c.Scene
	var drawn []face.Key                     // every face the runtime drew; Draw returns its index as the "picture"
	store := pictures.New("", nil, nil, nil) // the clips' pictures are sent as data: nothing is fetched or kept
	render.SetPictures(store.Part)
	defer render.SetPictures(nil)
	shown := map[int]face.Key{}
	r := device.New(device.Config{
		Send: func(msg any) error {
			m, ok := msg.(map[string]any)
			if !ok || m["event"] != "setImage" {
				return nil
			}
			p, _ := m["payload"].(map[string]any)
			img, _ := p["image"].(string)
			ctx, _ := m["context"].(string)
			raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(img, "data:image/png;base64,"))
			if err != nil {
				return err
			}
			id, err := strconv.Atoi(string(raw))
			key, err2 := strconv.Atoi(strings.TrimPrefix(ctx, "k"))
			if err != nil || err2 != nil {
				return fmt.Errorf("picture %q for %q", raw, ctx)
			}
			mu.Lock()
			shown[key] = drawn[id]
			mu.Unlock()
			return nil
		},
		Draw: func(f face.Key) ([]byte, error) {
			mu.Lock()
			defer mu.Unlock()
			drawn = append(drawn, f)
			return []byte(strconv.Itoa(len(drawn) - 1)), nil
		},
		Snap: func() live.Snapshot { mu.Lock(); defer mu.Unlock(); return scene.Snap },
		Apps: func() apps.State { mu.Lock(); defer mu.Unlock(); return scene.Apps },
		Perform: func(ctx context.Context, a layout.Action, hold bool) device.Outcome {
			if c.Result == nil {
				return device.Outcome{OK: true}
			}
			return c.Result(a, hold)
		},
		Now:          func() time.Time { mu.Lock(); defer mu.Unlock(); return now },
		Memory:       in.Mem,
		Cfg:          in.Cfg,
		PictureClock: store.Clock,
	})
	for i := 0; i < layout.N; i++ {
		ev := device.Event{Event: "willAppear", Context: "k" + strconv.Itoa(i)}
		ev.Payload.Coordinates = &struct {
			Column int `json:"column"`
			Row    int `json:"row"`
		}{i % layout.Cols, i / layout.Cols}
		r.Handle(ev)
	}
	var frames []*image.RGBA
	var over []face.Overflow
	snapshot := func() {
		mu.Lock()
		faces := make([]face.Key, layout.N)
		for i := range faces {
			faces[i] = shown[i]
		}
		mu.Unlock()
		img, of := preview.Grid(faces, layout.Cols)
		over = append(over, of...)
		frames = append(frames, img)
	}
	step := func() { // one runtime frame: the clock moves, an action's result lands, the deck draws
		mu.Lock()
		now = now.Add(device.Frame)
		mu.Unlock()
		r.Settle() // an action the last frame started has its result now, on every machine
		r.Frame()
		snapshot()
	}
	r.Frame()
	mu.Lock()
	first := append([]face.Key(nil), drawn...)
	mu.Unlock()
	loadPictures(store, first)
	r.Frame() // the keys whose pictures arrived
	snapshot()
	for _, s := range c.Steps {
		for d := time.Duration(0); d < s.Wait; d += device.Frame {
			step()
		}
		if s.Change != nil {
			mu.Lock()
			s.Change(&scene)
			mu.Unlock()
			r.Kick()
		}
		if s.Down > 0 {
			r.Handle(device.Event{Event: "keyDown", Context: "k" + strconv.Itoa(s.Down-1)})
		}
		if s.Up > 0 {
			r.Handle(device.Event{Event: "keyUp", Context: "k" + strconv.Itoa(s.Up-1)})
		}
	}
	for d := time.Duration(0); d < clipEnd; d += device.Frame {
		step()
	}
	if len(over) > 0 {
		return nil, fmt.Errorf("%s: %q does not fit (%s)", c.Name, over[0].Text, over[0].Where)
	}
	return encode(frames), nil
}

// encode makes a looping GIF of frames 100 ms apart: one palette for every frame (the 256 colours the frames use
// most), a frame that repeats the one before only lengthening it, and each later frame only the rectangle that
// changed, drawn over the one before: what a browser shows is every frame whole, at a fraction of the size.
func encode(frames []*image.RGBA) *gif.GIF {
	pal := paletteOf(frames)
	g := &gif.GIF{LoopCount: 0}
	if len(frames) > 0 {
		b := frames[0].Bounds()
		g.Config = image.Config{ColorModel: pal, Width: b.Dx(), Height: b.Dy()}
	}
	var last *image.RGBA
	for _, f := range frames {
		if last != nil && bytes.Equal(last.Pix, f.Pix) {
			g.Delay[len(g.Delay)-1] += int(device.Frame / (10 * time.Millisecond))
			continue
		}
		r := f.Bounds()
		if last != nil {
			r = changedRect(last, f)
		}
		p := image.NewPaletted(r, pal)
		draw.Draw(p, r, f, r.Min, draw.Src)
		g.Image = append(g.Image, p)
		g.Disposal = append(g.Disposal, gif.DisposalNone)
		g.Delay = append(g.Delay, int(device.Frame/(10*time.Millisecond)))
		last = f
	}
	if n := len(g.Delay); n > 0 {
		g.Delay[n-1] += int(clipEnd / (10 * time.Millisecond))
	}
	return g
}

// paletteOf is the 256 colours the frames use most, each the average of the colours that round to it. Ties go to the
// lower bin, so the palette, and the file, are the same on every run.
func paletteOf(frames []*image.RGBA) color.Palette {
	type bin struct {
		key        uint32
		n, r, g, b int
	}
	bins := map[uint32]*bin{}
	for _, f := range frames {
		for i := 0; i+3 < len(f.Pix); i += 4 {
			p := f.Pix[i : i+3]
			k := uint32(p[0]>>3)<<10 | uint32(p[1]>>3)<<5 | uint32(p[2]>>3)
			x := bins[k]
			if x == nil {
				x = &bin{key: k}
				bins[k] = x
			}
			x.n++
			x.r += int(p[0])
			x.g += int(p[1])
			x.b += int(p[2])
		}
	}
	all := make([]*bin, 0, len(bins))
	for _, b := range bins {
		all = append(all, b)
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].n != all[j].n {
			return all[i].n > all[j].n
		}
		return all[i].key < all[j].key
	})
	pal := color.Palette{}
	for _, b := range all {
		if len(pal) == 256 {
			break
		}
		pal = append(pal, color.RGBA{meanByte(b.r, b.n), meanByte(b.g, b.n), meanByte(b.b, b.n), 0xff})
	}
	return pal
}

// meanByte is the mean of n byte values that add up to sum.
func meanByte(sum, n int) uint8 {
	return uint8(sum / n) // #nosec G115 -- the mean of byte values is a byte
}

// changedRect is the smallest rectangle holding every pixel that differs between two frames of one size.
func changedRect(a, b *image.RGBA) image.Rectangle {
	w, h := b.Bounds().Dx(), b.Bounds().Dy()
	minX, minY, maxX, maxY := w, h, -1, -1
	for y := range h {
		ra, rb := a.Pix[y*a.Stride:y*a.Stride+w*4], b.Pix[y*b.Stride:y*b.Stride+w*4]
		if bytes.Equal(ra, rb) {
			continue
		}
		minY, maxY = min(minY, y), y
		for x := range w {
			if !bytes.Equal(ra[x*4:x*4+4], rb[x*4:x*4+4]) {
				minX, maxX = min(minX, x), max(maxX, x)
			}
		}
	}
	if maxX < 0 {
		return image.Rect(0, 0, 1, 1)
	}
	return image.Rect(minX, minY, maxX+1, maxY+1).Add(b.Bounds().Min)
}
