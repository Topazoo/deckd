package app

import (
	"bytes"
	"errors"
	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/easel"
	"github.com/topazoo/deckd/internal/layout"
	"github.com/topazoo/deckd/internal/render"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"path/filepath"
	"time"
)

// Render only caller-supplied content, using an isolated memory store.
// No real deck, active chat, AWS credentials or device snapshot is consulted.
func easelPreview(b easel.Board) ([]byte, string, error) {
	render.LoadTheme(filepath.Join(filepath.Dir(config.Path()), "theme"))
	now := time.Now()
	var store easel.Store
	entry, _, err := store.Put("Local", b, now, "")
	if err != nil {
		return nil, "", err
	}
	s := store.Snapshot("auto")
	_, scene, note := layout.PrepareEasel(entry.Board, s, now)
	msg := "Preview only. Scene " + scene + "."
	if note != "" {
		msg += " " + note + "."
	}
	if why := easel.ManualReason(entry.Board); why != "" {
		msg += " Library only. " + why + "."
	}
	keys := layout.Layout(layout.Input{Cfg: &config.Config{Console: true, ConsoleStill: true}, Now: now, View: layout.View{Name: "consoleeasel", ID: entry.ID, Entered: now}, Ext: map[string]any{easel.ExtKey: s}})
	const gap = 9
	const step = render.DevicePixels + gap
	sheet := image.NewRGBA(image.Rect(0, 0, 5*step+gap, 2*step+gap))
	draw.Draw(sheet, sheet.Bounds(), image.NewUniform(color.RGBA{20, 21, 28, 255}), image.Point{}, draw.Src)
	for i, key := range keys[5:] {
		data, over := render.DrawAt(key.Face, render.DevicePixels)
		if len(over) > 0 {
			return nil, "", errors.New("shorten labels to fit the drawing")
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, "", errors.New("key preview unavailable")
		}
		dst := image.Pt(gap+i%5*step, gap+i/5*step)
		draw.Draw(sheet, img.Bounds().Add(dst), img, image.Point{}, draw.Src)
	}
	var out bytes.Buffer
	if err := png.Encode(&out, sheet); err != nil {
		return nil, "", err
	}
	return out.Bytes(), msg, nil
}
