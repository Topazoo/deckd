package bundle

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	browserextension "github.com/topazoo/deckd/integrations/browser-extension"
	"github.com/topazoo/deckd/internal/render"
)

// ExtensionDir is the folder in deckd's state folder that deckd install writes the calls browser extension to.
const ExtensionDir = "browser-extension"

// Extension writes the deckd calls browser extension into dir. Each browser that loads it pairs with deckd on the
// deck; it makes no key file. A key file an older install wrote (pairing.KeyFile) is left where it is, so a copy
// loaded before this one keeps working until its browser reloads it.
func Extension(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0o700); err != nil { // #nosec G302 -- a folder: 0700 is its owner only, x lets them in
		return err
	}
	for _, name := range browserextension.Names {
		b, err := browserextension.Files.ReadFile(name)
		if err != nil {
			return err
		}
		if err := writeWhole(dir, name, b); err != nil {
			return err
		}
	}
	icons, err := extensionIcons()
	if err != nil {
		return err
	}
	for _, ic := range icons {
		folder := filepath.Join(dir, filepath.Dir(ic.path))
		if fi, err := os.Lstat(folder); err == nil && fi.Mode()&os.ModeSymlink != 0 {
			if err := os.Remove(folder); err != nil { // a link where the icons go is replaced, never followed
				return err
			}
		}
		if err := os.MkdirAll(folder, 0o700); err != nil {
			return err
		}
		if err := os.Chmod(folder, 0o700); err != nil { // #nosec G302 -- a folder: 0700 is its owner only
			return err
		}
		if err := writeWhole(folder, filepath.Base(ic.path), ic.png); err != nil {
			return err
		}
	}
	return nil
}

// ExtensionZip writes the calls extension as the zip the Chrome Web Store takes: its files and icons, with the
// manifest's "key" left out. The key gives a copy loaded unpacked the id deckd accepts; the store gives the extension
// a key and an id of its own.
func ExtensionZip(w io.Writer) error {
	z := zip.NewWriter(w)
	add := func(name string, b []byte) error {
		f, err := z.Create(name)
		if err == nil {
			_, err = f.Write(b)
		}
		return err
	}
	for _, name := range browserextension.Names {
		b, err := browserextension.Files.ReadFile(name)
		if err == nil && name == "manifest.json" {
			b, err = withoutKey(b)
		}
		if err == nil {
			err = add(name, b)
		}
		if err != nil {
			return err
		}
	}
	icons, err := extensionIcons()
	if err != nil {
		return err
	}
	for _, ic := range icons {
		if err := add(ic.path, ic.png); err != nil {
			return err
		}
	}
	return z.Close()
}

// withoutKey is a manifest without its "key".
func withoutKey(manifest []byte) ([]byte, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(manifest, &m); err != nil {
		return nil, fmt.Errorf("manifest.json: %w", err)
	}
	delete(m, "key")
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(m); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// extensionIcon is one of the extension's icons: where the manifest names it, and the picture.
type extensionIcon struct {
	path string
	png  []byte
}

// extensionIcons draws the icons the extension's manifest names ("icons" and the toolbar's "default_icon"), each at
// the size it is named for, in path order. deckd draws them (render.ExtensionIcon), as it draws the plugin's, so the
// manifest is the one list of them.
func extensionIcons() ([]extensionIcon, error) {
	b, err := browserextension.Files.ReadFile("manifest.json")
	if err != nil {
		return nil, err
	}
	return iconsIn(b)
}

// iconsIn draws the icons a manifest names. A size that is not a number of pixels from 16 to 512, a path that is not
// a .png inside the extension, or one path named at two sizes, is an error.
func iconsIn(manifest []byte) ([]extensionIcon, error) {
	var m struct {
		Icons  map[string]string `json:"icons"`
		Action struct {
			DefaultIcon map[string]string `json:"default_icon"`
		} `json:"action"`
	}
	if err := json.Unmarshal(manifest, &m); err != nil {
		return nil, fmt.Errorf("manifest.json: %w", err)
	}
	sizes := map[string]int{}
	for _, named := range []map[string]string{m.Icons, m.Action.DefaultIcon} {
		for size, path := range named {
			px, err := strconv.Atoi(size)
			if err != nil || px < 16 || px > 512 {
				return nil, fmt.Errorf("manifest.json: an icon size of %q", size)
			}
			if !filepath.IsLocal(path) || !strings.HasSuffix(path, ".png") {
				return nil, fmt.Errorf("manifest.json: an icon at %q", path)
			}
			if was, ok := sizes[path]; ok && was != px {
				return nil, fmt.Errorf("manifest.json: %s named at %d and %d px", path, was, px)
			}
			sizes[path] = px
		}
	}
	var out []extensionIcon
	for path, px := range sizes {
		var buf bytes.Buffer
		if err := png.Encode(&buf, render.ExtensionIcon(px)); err != nil {
			return nil, err
		}
		out = append(out, extensionIcon{path: filepath.ToSlash(path), png: buf.Bytes()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].path < out[j].path })
	return out, nil
}

// writeWhole writes name in dir through a new file renamed into place, readable by its owner only: a reader never
// sees half a file, and a link standing at name is replaced, never followed.
func writeWhole(dir, name string, b []byte) error {
	f, err := os.CreateTemp(dir, "."+name+".*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // nothing once renamed
	if _, err := f.Write(b); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, name))
}
