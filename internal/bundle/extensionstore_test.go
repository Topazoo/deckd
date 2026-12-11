package bundle

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	browserextension "github.com/topazoo/deckd/integrations/browser-extension"
)

// repoManifest is the extension's manifest as the repo has it, and its icons by path with their sizes.
func repoManifest(t *testing.T) (map[string]any, map[string]int) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "integrations", "browser-extension", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	icons := map[string]int{}
	named := []any{m["icons"]}
	if a, ok := m["action"].(map[string]any); ok {
		named = append(named, a["default_icon"])
	}
	for _, set := range named {
		set, _ := set.(map[string]any)
		for size, path := range set {
			var px int
			if err := json.Unmarshal([]byte(size), &px); err != nil {
				t.Fatalf("icon size %q", size)
			}
			icons[path.(string)] = px
		}
	}
	if icons["icons/128.png"] != 128 || icons["icons/16.png"] != 16 {
		t.Fatalf("the manifest's icons: %v", icons)
	}
	return m, icons
}

// pngSize decodes a PNG and returns its width and height.
func pngSize(t *testing.T, name string, r io.Reader) (int, int) {
	t.Helper()
	img, err := png.Decode(r)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return img.Bounds().Dx(), img.Bounds().Dy()
}

// deckd install draws every icon the manifest names, at its size, readable by its owner only. A link standing where
// the icons go is replaced, never followed.
func TestExtensionIconsAreDrawn(t *testing.T) {
	_, icons := repoManifest(t)
	dir := filepath.Join(t.TempDir(), "browser-extension")
	elsewhere := t.TempDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, filepath.Join(dir, "icons")); err != nil {
		t.Fatal(err)
	}
	if err := Extension(dir); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(elsewhere); len(left) != 0 {
		t.Fatalf("icons were written through a link: %v", left)
	}
	if fi, err := os.Lstat(filepath.Join(dir, "icons")); err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 {
		t.Fatalf("the icons folder: %v %v", fi, err)
	}
	for path, px := range icons {
		f, err := os.Open(filepath.Join(dir, filepath.FromSlash(path)))
		if err != nil {
			t.Fatal(err)
		}
		w, h := pngSize(t, path, f)
		fi, _ := f.Stat()
		_ = f.Close()
		if w != px || h != px || fi.Mode().Perm() != 0o600 {
			t.Errorf("%s: %d x %d, mode %o; want %d px, 600", path, w, h, fi.Mode().Perm(), px)
		}
	}
}

// The zip for the Chrome Web Store holds the extension's files and every icon its manifest names, and the manifest
// as the repo has it but for "key", which the store sets itself. No key file of any kind is in it.
func TestTheStoreZip(t *testing.T) {
	m, icons := repoManifest(t)
	var buf bytes.Buffer
	if err := ExtensionZip(&buf); err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var got, want []string
	want = append(want, browserextension.Names...)
	for path := range icons {
		want = append(want, path)
	}
	files := map[string]*zip.File{}
	for _, f := range z.File {
		got = append(got, f.Name)
		files[f.Name] = f
	}
	sort.Strings(got)
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("the zip holds %v, want %v", got, want)
	}
	r, err := files["manifest.json"].Open()
	if err != nil {
		t.Fatal(err)
	}
	var zm map[string]any
	err = json.NewDecoder(r).Decode(&zm)
	_ = r.Close()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := zm["key"]; ok {
		t.Fatal("the store's manifest has a key")
	}
	if _, ok := m["key"]; !ok {
		t.Fatal("the repo's manifest lost its key: unpacked copies would get another id")
	}
	delete(m, "key")
	if !reflect.DeepEqual(zm, m) {
		t.Fatalf("the store's manifest differs from the repo's beyond its key:\n%v\n%v", zm, m)
	}
	for path, px := range icons {
		r, err := files[path].Open()
		if err != nil {
			t.Fatal(err)
		}
		w, h := pngSize(t, path, r)
		_ = r.Close()
		if w != px || h != px {
			t.Errorf("%s: %d x %d, want %d", path, w, h, px)
		}
	}
}

// A manifest's icons are drawn only where it can mean them: sizes from 16 to 512 px, .png files inside the extension,
// one size to a path.
func TestIconsInRefusesWhatCannotBe(t *testing.T) {
	for _, bad := range []string{
		`{"icons": {"large": "icons/a.png"}}`,
		`{"icons": {"8": "icons/a.png"}}`,
		`{"icons": {"16": "../a.png"}}`,
		`{"icons": {"16": "/tmp/a.png"}}`,
		`{"icons": {"16": "icons/a.jpg"}}`,
		`{"icons": {"16": "a.png"}, "action": {"default_icon": {"32": "a.png"}}}`,
		`{"icons": `,
	} {
		if _, err := iconsIn([]byte(bad)); err == nil {
			t.Errorf("drew the icons of %s", bad)
		}
	}
	got, err := iconsIn([]byte(`{"icons": {"16": "icons/16.png"}, "action": {"default_icon": {"16": "icons/16.png"}}}`))
	if err != nil || len(got) != 1 || got[0].path != "icons/16.png" {
		t.Fatalf("one icon named twice at one size: %v %v", got, err)
	}
}
