// Package bundle builds what the Stream Deck app installs: the plugin folder (manifest, icons, the deckd binary and a
// three-line Node starter) and a profile that puts the deck's one action on every key.
package bundle

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/image/vector"
)

// IDs the Stream Deck app knows the plugin and its action by.
const (
	PluginUUID = "com.topazoo.deckd"
	ActionUUID = PluginUUID + ".tile"
	Version    = "0.2.0.0"
	// ProfileName is the profile the plugin bundles, as its manifest names it: profiles/deckd.streamDeckProfile in the
	// plugin folder. The app switches a device only to a profile its plugin's manifest lists, never to one imported by
	// hand (Elgato's SDK, switchToProfile), so the deck asks for this one when it starts to a device showing none of
	// its keys.
	ProfileName = "profiles/deckd"
)

// starter is the plugin's Node entry: it runs bin/deckd with the arguments the app gave it and stops with it, with 1
// when deckd was killed, so the app starts it again. The app documents Node plugins; a native CodePathMac binary is the
// other way (Plugin's native flag).
const starter = `// Runs the deck (bin/deckd) with the arguments the Stream Deck app passed, and stops when it stops: with its
// status, or 1 when it was killed, so the app starts it again.
const { spawn } = require('node:child_process')
const path = require('node:path')
const deck = spawn(path.join(__dirname, 'bin', 'deckd'), process.argv.slice(2), { stdio: 'inherit' })
deck.on('exit', code => process.exit(code ?? 1))
for (const sig of ['SIGTERM', 'SIGINT']) process.on(sig, () => deck.kill(sig))
`

// Plugin writes <out>/<PluginUUID>.sdPlugin with the binary at binPath. native makes the app run the binary itself.
func Plugin(out, binPath string, native bool) (string, error) {
	dir := filepath.Join(out, PluginUUID+".sdPlugin")
	if err := os.RemoveAll(dir); err != nil {
		return "", err
	}
	for _, d := range []string{"bin", "assets", filepath.Dir(ProfileName)} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o700); err != nil {
			return "", err
		}
	}
	m := map[string]any{
		"$schema":      "https://schemas.elgato.com/streamdeck/plugins/manifest.json",
		"UUID":         PluginUUID,
		"Name":         "deckd",
		"Version":      Version,
		"Author":       "Topazoo",
		"Description":  "Your Claude Code sessions, their PRs and gates on a Stream Deck. Place the Tile action on every key.",
		"Category":     "deckd",
		"CategoryIcon": "assets/category",
		"Icon":         "assets/plugin",
		"SDKVersion":   3, // as the app's own Node plugins use (observed 2026-12-08: an installed SDK 3 plugin, app 7.6.1)
		"Software":     map[string]string{"MinimumVersion": "7.1"},
		"OS":           []map[string]string{{"Platform": "mac", "MinimumVersion": "13"}},
		// Installed the first time the deck asks for it, after the app asks the user: that works whichever way the
		// plugin was installed (AutoInstall false). DeviceType 0 is the 5 x 3 Stream Deck; the app has shown such a
		// profile on an MK.2 (seen 2026-12-08).
		"Profiles": []map[string]any{{"Name": ProfileName, "DeviceType": 0, "Readonly": false, "AutoInstall": false,
			"DontAutoSwitchWhenInstalled": false}},
		"Actions": []map[string]any{{
			"Name": "Tile", "UUID": ActionUUID, "Icon": "assets/action", "Tooltip": "One key of the deck. Put it on every key.",
			"Controllers": []string{"Keypad"}, "UserTitleEnabled": false, "SupportedInMultiActions": false,
			// Nor in Key Logic, Action Wheel or Action Trigger, which take any action from Stream Deck 7.0 unless it
			// says no: a Tile there has no place on deckd's grid (plugins review of 2026-12-12).
			"SupportedInKeyLogicActions": false,
			"States":                     []map[string]any{{"Image": "assets/key", "ShowTitle": false}},
		}},
	}
	if native {
		m["CodePathMac"] = "bin/deckd"
		m["CodePath"] = "bin/deckd"
	} else {
		m["CodePath"] = "plugin.js"
		m["Nodejs"] = map[string]string{"Version": "24"} // the app ships Node 24 (observed: NodeJS/24.22.1)
		if err := os.WriteFile(filepath.Join(dir, "plugin.js"), []byte(starter), 0o600); err != nil {
			return "", err
		}
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), b, 0o600); err != nil {
		return "", err
	}
	if err := copyFile(binPath, filepath.Join(dir, "bin", "deckd"), 0o700); err != nil {
		return "", err
	}
	if err := Profile(filepath.Join(dir, ProfileName+".streamDeckProfile"), "mk2"); err != nil {
		return "", err
	}
	if err := icons(filepath.Join(dir, "assets")); err != nil {
		return "", err
	}
	return dir, nil
}

// icons draws the plugin's images at the sizes the app's manifest schema asks for: the plugin icon in colour (256 and
// 512 px), the category and action icons in white on transparent (28 and 56, 20 and 40; the app tints them), and the
// key's own image (72 and 144), which the key shows until deckd draws it.
func icons(dir string) error {
	images := map[string]image.Image{
		"plugin": mark(256, false), "plugin@2x": mark(512, false),
		"category": mark(28, true), "category@2x": mark(56, true),
		"action": oneKey(20), "action@2x": oneKey(40),
		"key": mark(72, false), "key@2x": mark(144, false),
	}
	for name, img := range images {
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, name+".png"), buf.Bytes(), 0o600); err != nil {
			return err
		}
	}
	return nil
}

// Colours of the mark: the deck's background, its unlit keys and the your-turn lane.
var (
	markBack = color.RGBA{0x1c, 0x1f, 0x24, 0xff}
	markKey  = color.RGBA{0x00, 0x00, 0x00, 0xff}
	markLit  = color.RGBA{0xf0, 0xb4, 0x4c, 0xff}
	white    = color.RGBA{0xff, 0xff, 0xff, 0xff}
	faint    = color.RGBA{0x66, 0x66, 0x66, 0x66} // white at 40%, premultiplied
)

// mark draws the deck as a picture: the MK.2's five by three keys with one lit, the key that needs you. mono draws
// it in white on transparent (unlit keys at 40%); otherwise the keys sit on the deck's dark background.
func mark(px int, mono bool) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, px, px))
	f := float32(px)
	pad := f * 0.04
	if !mono {
		fill(img, markBack, func(z *vector.Rasterizer) { roundRect(z, 0, 0, f, f, f*0.2, true) })
		pad = f * 0.14
	}
	const cols, rows, gapShare = 5, 3, 0.22
	s := (f - 2*pad) / (cols + (cols-1)*gapShare)
	g := s * gapShare
	top := (f - (rows*s + (rows-1)*g)) / 2
	for r := 0; r < rows; r++ {
		for c := 0; c < cols; c++ {
			x, y := pad+float32(c)*(s+g), top+float32(r)*(s+g)
			col := markKey
			switch {
			case r == 0 && c == 3:
				col = markLit
				if mono {
					col = white
				}
			case mono:
				col = faint
			}
			fill(img, col, func(z *vector.Rasterizer) { roundRect(z, x, y, x+s, y+s, s*0.22, true) })
		}
	}
	return img
}

// oneKey draws a single key in white on transparent: its outline and the lane bar along the bottom, as the deck draws
// a key that needs you.
func oneKey(px int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, px, px))
	f := float32(px)
	m, w, r := f*0.08, f*0.1, f*0.2
	fill(img, white, func(z *vector.Rasterizer) {
		roundRect(z, m, m, f-m, f-m, r, true)
		roundRect(z, m+w, m+w, f-m-w, f-m-w, r-w, false) // the hole, wound the other way
	})
	fill(img, white, func(z *vector.Rasterizer) { roundRect(z, m+w*2, f-m-w*3.2, f-m-w*2, f-m-w*2, w*0.4, true) })
	return img
}

// fill draws the shapes add puts in a rasterizer, in col, anti-aliased.
func fill(img *image.RGBA, col color.RGBA, add func(z *vector.Rasterizer)) {
	b := img.Bounds()
	z := vector.NewRasterizer(b.Dx(), b.Dy())
	add(z)
	z.Draw(img, b, image.NewUniform(col), image.Point{})
}

// roundRect adds a rectangle with corners of radius r, clockwise when cw is true. The rasterizer subtracts a shape
// wound the other way, which is how oneKey cuts its hole.
func roundRect(z *vector.Rasterizer, x0, y0, x1, y1, r float32, cw bool) {
	const k = 0.5523 // the control distance that makes a cubic close to a quarter circle
	kr := k * r
	if cw {
		z.MoveTo(x0+r, y0)
		z.LineTo(x1-r, y0)
		z.CubeTo(x1-r+kr, y0, x1, y0+r-kr, x1, y0+r)
		z.LineTo(x1, y1-r)
		z.CubeTo(x1, y1-r+kr, x1-r+kr, y1, x1-r, y1)
		z.LineTo(x0+r, y1)
		z.CubeTo(x0+r-kr, y1, x0, y1-r+kr, x0, y1-r)
		z.LineTo(x0, y0+r)
		z.CubeTo(x0, y0+r-kr, x0+r-kr, y0, x0+r, y0)
	} else {
		z.MoveTo(x0+r, y0)
		z.CubeTo(x0+r-kr, y0, x0, y0+r-kr, x0, y0+r)
		z.LineTo(x0, y1-r)
		z.CubeTo(x0, y1-r+kr, x0+r-kr, y1, x0+r, y1)
		z.LineTo(x1-r, y1)
		z.CubeTo(x1-r+kr, y1, x1, y1-r+kr, x1, y1-r)
		z.LineTo(x1, y0+r)
		z.CubeTo(x1, y0+r-kr, x1-r+kr, y0, x1-r, y0)
	}
	z.ClosePath()
}

func copyFile(from, to string, mode os.FileMode) error {
	in, err := os.Open(from) // #nosec G304 -- the person's own build output
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode) // #nosec G304 -- inside the plugin folder this command writes
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// CopyTree copies the plugin folder from to to (which must not exist yet, or is replaced). It copies folders and
// regular files only and refuses symlinks and anything else, so the installed plugin holds exactly what was built.
func CopyTree(from, to string) error {
	if err := os.RemoveAll(to); err != nil {
		return err
	}
	return filepath.WalkDir(from, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, p)
		if err != nil {
			return err
		}
		dst := filepath.Join(to, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			return os.MkdirAll(dst, 0o700)
		case info.Mode().IsRegular():
			return copyFile(p, dst, info.Mode().Perm()&0o700)
		}
		return fmt.Errorf("%s is not a plain file or folder; nothing was installed past it", p)
	})
}

// Models the profile can be made for (device model codes as the Elgato app exports them).
var Models = map[string]struct {
	Code       string
	Cols, Rows int
}{
	"mk2": {"20GBA9901", 5, 3},
}

// Profile writes a .streamDeckProfile with the Tile action on every key of the model, in the format the Elgato app
// exports (observed 2026-12-07: manifest Version 2.0, page folders named by base32 of the page UUID).
func Profile(path, model string) error {
	m, ok := Models[model]
	if !ok {
		return fmt.Errorf("unknown model %q", model)
	}
	profile, main, blank := strings.ToUpper(uuid()), uuid(), uuid()
	page := func(actions map[string]any) map[string]any {
		return map[string]any{"Controllers": []map[string]any{{"Type": "Keypad", "Actions": actions}}, "Icon": "", "Name": ""}
	}
	actions := map[string]any{}
	for r := 0; r < m.Rows; r++ {
		for c := 0; c < m.Cols; c++ {
			actions[fmt.Sprintf("%d,%d", c, r)] = map[string]any{"ActionID": uuid(), "LinkedTitle": false, "State": 0, "Name": "Tile",
				"Settings": map[string]any{}, "States": []map[string]any{{}}, "UUID": ActionUUID}
		}
	}
	files := map[string]any{
		"manifest.json": map[string]any{"Device": map[string]string{"Model": m.Code, "UUID": ""}, "Name": "deckd",
			"Pages": map[string]any{"Current": main, "Default": blank, "Pages": []string{main}}, "Version": "2.0"},
		"Profiles/" + folderOf(main) + "/manifest.json":  page(actions),
		"Profiles/" + folderOf(blank) + "/manifest.json": page(map[string]any{}),
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for name, v := range files {
		w, err := z.Create(profile + ".sdProfile/" + name)
		if err != nil {
			return err
		}
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		if _, err := w.Write(b); err != nil {
			return err
		}
	}
	if err := z.Close(); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o600)
}

const alpha = "0123456789ABCDEFGHIJKLMNOPQRSTVW"

// folderOf is the app's folder name for a page: the UUID's 128 bits padded to 130, in base32 over alpha, plus "Z".
func folderOf(u string) string {
	n, _ := new(big.Int).SetString(strings.ReplaceAll(u, "-", ""), 16)
	n.Lsh(n, 2)
	out := make([]byte, 26)
	mask := big.NewInt(31)
	for i := 25; i >= 0; i-- {
		out[i] = alpha[new(big.Int).And(n, mask).Int64()]
		n.Rsh(n, 5)
	}
	return string(out) + "Z"
}

func uuid() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
