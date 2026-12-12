package device

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/layout"
	"github.com/topazoo/deckd/internal/preview"
	"github.com/topazoo/deckd/internal/render"
)

// BenchmarkEqualizerPage is an equalizer page at 120 frames a second: a 5 x 2 block of levels keys that move every
// frame, a meter, and three still keys, drawn and sent as deckd does, with the deck mirror. It reports the process's
// CPU per frame (the collector and the mirror's writes included) and the pictures sent per frame.
//
//	go test ./internal/device/ -run '^$' -bench EqualizerPage -benchtime 1200x
func BenchmarkEqualizerPage(b *testing.B) {
	for _, small := range []bool{false, true} {
		b.Run(fmt.Sprintf("small=%v", small), func(b *testing.B) {
			now := time.Date(2026, 12, 12, 4, 0, 0, 0, time.UTC)
			var keys [layout.N]layout.Key
			sends := 0
			draw := func(f face.Key) ([]byte, error) { p, _ := render.Draw(f); return p, nil }
			cfg := Config{
				Send:         func(msg any) error { sends++; return json.NewEncoder(io.Discard).Encode(msg) },
				Draw:         draw,
				Sent:         preview.NewMirror(filepath.Join(b.TempDir(), "deck.png"), layout.N, layout.Cols).Key,
				Snap:         func() live.Snapshot { return live.Snapshot{} },
				Now:          func() time.Time { return now },
				Log:          func(string, ...any) {},
				Layout:       func(layout.Input) [layout.N]layout.Key { return keys },
				PictureClock: func(k face.Key, t float64) (float64, bool) { return t, true },
			}
			if small {
				cfg.DrawSmall = func(f face.Key) ([]byte, error) { p, _ := render.DrawAt(f, render.DevicePixels); return p, nil }
			}
			r := New(cfg)
			r.Handle(connect("mk2", 0, 5, 3))
			for i := 0; i < layout.N; i++ {
				ev := Event{Event: "willAppear", Context: fmt.Sprintf("ctx%d", i)}
				ev.Payload.Coordinates = &struct {
					Column int `json:"column"`
					Row    int `json:"row"`
				}{i % 5, i / 5}
				r.Handle(ev)
			}
			set := func(frame int) {
				lv := make([]float64, 20)
				for j := range lv {
					lv[j] = 0.5 + 0.45*math.Sin(float64(frame)/9+float64(j)*0.7)
				}
				level := int(52 + 30*math.Sin(float64(frame)/40))
				keys[0] = layout.Key{Ident: "back", Face: face.Key{Kind: face.Tile, Name: "BACK", Icon: "arrow-left"}}
				keys[1] = layout.Key{Ident: "sound", Face: face.Key{Kind: face.Flat, Name: "SOUND"}}
				keys[2] = layout.Key{Ident: "level", Face: face.Key{Kind: face.Meter, Name: "LEVEL", Pct: &level}}
				keys[3] = layout.Key{Ident: "play", Face: face.Key{Kind: face.Tile, Name: "PLAY", State: "THE SIGNAL"}}
				keys[4] = layout.Key{Face: face.Key{Kind: face.Blank}}
				for i := 5; i < layout.N; i++ {
					c, row := (i-5)%5, (i-5)/5
					keys[i] = layout.Key{Ident: fmt.Sprintf("eq@%d.%d", c, row), Face: face.Key{Kind: face.Levels, Levels: lv,
						HoldPeaks: true, Segments: true, Wide: 5, Tall: 2, Col: c, Row: row}}
				}
			}
			set(0)
			r.Frame()
			sends = 0
			cpu := func() time.Duration {
				var u syscall.Rusage
				_ = syscall.Getrusage(syscall.RUSAGE_SELF, &u)
				return time.Duration(u.Utime.Nano() + u.Stime.Nano())
			}
			start := cpu()
			b.ResetTimer()
			for n := 0; n < b.N; n++ {
				if n%4 == 0 { // the extension sends new levels 30 times a second; the deck eases between them
					set(n)
				}
				now = now.Add(time.Second / 120)
				r.Frame()
			}
			b.StopTimer()
			time.Sleep(400 * time.Millisecond) // the mirror's last write
			b.ReportMetric(float64(sends)/float64(b.N), "pictures/frame")
			b.ReportMetric(float64((cpu()-start).Microseconds())/float64(b.N), "cpu-us/frame")
		})
	}
}
