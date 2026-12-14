package render

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Console theme files belong to the current user. Only read regular bounded
// PNGs below the theme root at startup. Drawing a frame never touches disk.
var themePNG map[string][]byte
var loadTheme sync.Once

func LoadTheme(path string) {
	loadTheme.Do(func() { themePNG = readTheme(path) })
}

func readTheme(path string) map[string][]byte {
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil
	}
	defer root.Close()
	out := map[string][]byte{}
	remaining := 32 << 20
	for _, folder := range []string{"art", "scenes"} {
		dir, err := root.Open(folder)
		if err != nil {
			continue
		}
		files, _ := dir.ReadDir(256)
		_ = dir.Close()
		for _, file := range files {
			name, ok := strings.CutSuffix(file.Name(), ".png")
			if !ok || !iconName(name) || !file.Type().IsRegular() {
				continue
			}
			rel := filepath.Join(folder, file.Name())
			st, err := root.Lstat(rel)
			if err != nil || !st.Mode().IsRegular() || st.Size() > 2<<20 || st.Size() > int64(remaining) {
				continue
			}
			f, err := root.Open(rel)
			if err != nil {
				continue
			}
			data, err := io.ReadAll(io.LimitReader(f, st.Size()))
			_ = f.Close()
			if err != nil {
				continue
			}
			cfg, err := png.DecodeConfig(bytes.NewReader(data))
			if err != nil || cfg.Width > 4096 || cfg.Height > 2048 || cfg.Width*cfg.Height > 2000000 {
				continue
			}
			out[folder+"/"+name] = data
			remaining -= len(data)
		}
	}
	return out
}

func themeImage(key string) image.Image {
	if raw := themePNG[key]; len(raw) > 0 {
		if im, err := png.Decode(bytes.NewReader(raw)); err == nil {
			return im
		}
	}
	return nil
}

// A deterministic waterfront for installations without a local panorama.
// The motion pass and reflection compositor are shared with custom skies.
func cityStrip(name string) *image.NRGBA {
	const w, h = 792, 65
	im := image.NewNRGBA(image.Rect(0, 0, w, h))
	accent := map[string]color.NRGBA{"working": hex(0x25e7f5), "waiting": hex(0xffb731), "failed": hex(0xff395d)}[name]
	if accent.A == 0 {
		accent = hex(0x9e80fa)
	}
	sky, base := hex(0x111331), hex(0x050c19)
	for x := range w {
		for y := range h {
			v := float64(y) / h
			col := consoleMix(sky, accent, .65*v*v)
			if (x-w/2)*(x-w/2)+(y-29)*(y-29) < 22*22 && (y < 30 || y%4 != 0) {
				col = consoleMix(accent, hex(0xffe6c1), .56)
			}
			for depth, unit := range []int{9, 15, 22} {
				n := (x + depth*7) / unit
				roof := h - 9 - ((n*n*17+depth*11+n*7)%37)*(4-depth)/4
				if y < roof {
					continue
				}
				col = consoleMix(base, accent, .05*float64(2-depth))
				if (x+depth*7)%unit < 2 {
					col = consoleMix(base, accent, .23)
				}
				if (x+depth*7)%unit%4 == 2 && y%4 == 2 && (n+3*y+x)%7 < 2 {
					col = consoleMix(accent, hex(0xf4ebd6), .18)
				}
				if y == roof && n%5 == 1 {
					col = accent
				}
			}
			im.SetNRGBA(x, y, col)
		}
	}
	return im
}
