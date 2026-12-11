package media

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"math"
	"sync"
	"time"

	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/layout"
	"github.com/topazoo/deckd/internal/pictures"
	"github.com/topazoo/deckd/internal/wire"
)

// The pictures clip's own keys: pictures drawn here in code, as an extension in any language would send them (data:
// addresses), so the README's animation needs no file and shows nothing anyone owns.
func init() {
	wire.RegisterTile("media-sky", func(wire.State, int) []wire.Key {
		return []wire.Key{{Face: wire.Face{Frames: pics().sun, Fps: 8, Words: "21°", State: "OUTSIDE"}, ID: "sky"}}
	})
	wire.RegisterTile("media-build", func(wire.State, int) []wire.Key {
		return []wire.Key{{Face: wire.Face{Frames: pics().ring, Fps: 12, Words: "BUILD", State: "RUNNING", Lane: wire.Work}, ID: "build"}}
	})
	wire.RegisterTile("media-game", func(wire.State, int) []wire.Key {
		return []wire.Key{{Face: wire.Face{Frames: pics().sprite, Fps: 4, Words: "LEVEL 3"}, ID: "game"}}
	})
	wire.RegisterTile("media-music", func(wire.State, int) []wire.Key {
		return []wire.Key{{Face: wire.Face{Kind: wire.Picture, Image: pics().cover}, ID: "music"}}
	})
}

type drawn struct {
	sun, ring, sprite []string
	cover             string
}

var (
	picsOnce sync.Once
	picsMade drawn
)

func pics() drawn {
	picsOnce.Do(func() {
		for i := range 8 {
			picsMade.sun = append(picsMade.sun, dataOf(sunFrame(i)))
		}
		for i := range 24 {
			picsMade.ring = append(picsMade.ring, dataOf(ringFrame(i, 24)))
		}
		for i := range 2 {
			picsMade.sprite = append(picsMade.sprite, dataOf(spriteFrame(i)))
		}
		picsMade.cover = dataOf(coverPicture())
	})
	return picsMade
}

func dataOf(m *image.RGBA) string {
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		panic(err) // an in-memory picture always encodes
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
}

func disc(m *image.RGBA, cx, cy, r float64, c color.RGBA) {
	for y := range m.Bounds().Dy() {
		for x := range m.Bounds().Dx() {
			if math.Hypot(float64(x)+0.5-cx, float64(y)+0.5-cy) <= r {
				m.SetRGBA(x, y, c)
			}
		}
	}
}

// sunFrame is a sun whose rays turn an eighth of the way between two of them each frame.
func sunFrame(i int) *image.RGBA {
	m := image.NewRGBA(image.Rect(0, 0, 96, 96))
	for k := range 8 {
		a := float64(k)*math.Pi/4 + float64(i)*math.Pi/32
		for t := 30.0; t < 44; t += 0.5 {
			disc(m, 48+t*math.Cos(a), 48+t*math.Sin(a), 3, color.RGBA{255, 190, 40, 255})
		}
	}
	disc(m, 48, 48, 24, color.RGBA{255, 214, 64, 255})
	return m
}

// ringFrame is a progress ring i/n of the way round.
func ringFrame(i, n int) *image.RGBA {
	m := image.NewRGBA(image.Rect(0, 0, 96, 96))
	done := float64(i+1) / float64(n)
	for y := range 96 {
		for x := range 96 {
			dx, dy := float64(x)+0.5-48, float64(y)+0.5-48
			if r := math.Hypot(dx, dy); r < 34 || r > 44 {
				continue
			}
			c := color.RGBA{70, 78, 92, 255}
			if math.Mod(math.Atan2(dx, -dy)/(2*math.Pi)+1, 1) <= done {
				c = color.RGBA{90, 170, 255, 255}
			}
			m.SetRGBA(x, y, c)
		}
	}
	return m
}

var invader = []string{
	"..X.....X..",
	"...X...X...",
	"..XXXXXXX..",
	".XX.XXX.XX.",
	"XXXXXXXXXXX",
	"X.XXXXXXX.X",
	"X.X.....X.X",
	"...XX.XX...",
}

// spriteFrame is a small invader, a pixel lower every other frame.
func spriteFrame(i int) *image.RGBA {
	m := image.NewRGBA(image.Rect(0, 0, 13, 11))
	for y, row := range invader {
		for x, ch := range row {
			if ch == 'X' {
				m.SetRGBA(x+1, y+1+i%2, color.RGBA{120, 230, 120, 255})
			}
		}
	}
	return m
}

// coverPicture is a record on a purple sleeve.
func coverPicture() *image.RGBA {
	m := image.NewRGBA(image.Rect(0, 0, 144, 144))
	for y := range 144 {
		for x := range 144 {
			m.SetRGBA(x, y, color.RGBA{uint8(60 + y/2), uint8(30 + x/5), uint8(150 + x/3), 255})
		}
	}
	disc(m, 72, 72, 44, color.RGBA{20, 20, 30, 255})
	disc(m, 72, 72, 10, color.RGBA{230, 90, 120, 255})
	return m
}

// picturesClip shows keys with pictures: frames turning and filling at their own pace, a sprite, a cover across a key.
func picturesClip() Clip {
	snap, st := busyDay()
	grid := `"grid": [["chats", "chats", "allchats", "commands", "newchat"], ` +
		`["media-sky", "media-build", "media-game", "media-music", "prs"], ["slack", "browser", "mic", "camera", "more"]]`
	return Clip{Name: "pictures", Alt: "Keys with pictures and animations: a sun turning, a build's progress ring filling, " +
		"a pixel-art sprite and an album cover across a key, each playing at its own pace",
		Scene: Scene{Settings: everything[:len(everything)-2] + ",\n  " + grid + "\n}", Snap: snap, Apps: st, View: layout.View{Name: "home"}},
		Steps: []Step{{Wait: time.Second}}}
}

// loadPictures loads the pictures faces show into store, waiting for them, so the clip's first frame has them on
// every machine.
func loadPictures(store *pictures.Store, faces []face.Key) {
	for _, f := range faces {
		if f.Image != "" {
			store.Part(f)
		}
	}
	for until := time.Now().Add(10 * time.Second); time.Now().Before(until); time.Sleep(5 * time.Millisecond) {
		waiting := false
		for _, f := range faces {
			if ph, _ := store.Clock(f, 0); f.Image != "" && ph == pictures.PhaseLoading {
				waiting = true
			}
		}
		if !waiting {
			return
		}
	}
}
