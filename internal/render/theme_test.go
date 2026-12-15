package render

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestUserThemeAndDefaultSky(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "scenes"), 0700); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := png.Encode(&b, cityStrip("idle")); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"idle.png": b.Bytes(), "bad.png": []byte("bad data")} {
		if err := os.WriteFile(filepath.Join(dir, "scenes", name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("idle.png", filepath.Join(dir, "scenes", "linked.png")); err != nil {
		t.Fatal(err)
	}
	data := readTheme(dir)
	if len(data) != 1 || !bytes.Equal(data["scenes/idle"], b.Bytes()) {
		t.Fatal("theme must skip corrupt or linked files")
	}
	if bytes.Equal(cityStrip("idle").Pix, cityStrip("failed").Pix) {
		t.Fatal("default scenes lost live states")
	}
}
