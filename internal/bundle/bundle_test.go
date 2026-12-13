package bundle

import (
	"archive/zip"
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFolderNameMatchesTheApp(t *testing.T) {
	// The same UUID through the JS port of the app's naming (tools/profile.mjs, 2026-12-07).
	if got := folderOf("3f2504e0-4f89-41d3-9a0c-0305e82c3301"); got != "7SIG9O2FH50T76GC0C2VGB1J04Z" {
		t.Fatalf("folderOf = %s", got)
	}
}

func TestPluginFolder(t *testing.T) {
	out := t.TempDir()
	bin := filepath.Join(out, "deckd")
	os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755)
	dir, err := Plugin(out, bin, false)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	b, _ := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err := json.Unmarshal(b, &m); err != nil || m["CodePath"] != "plugin.js" || m["UUID"] != PluginUUID {
		t.Fatalf("manifest %v %v", err, m)
	}
	for _, f := range []string{"plugin.js", "bin/deckd", "assets/plugin.png", "assets/plugin@2x.png", "assets/action.png", "assets/category@2x.png"} {
		if st, err := os.Stat(filepath.Join(dir, f)); err != nil || st.Size() == 0 {
			t.Errorf("%s: %v", f, err)
		}
	}
	if st, _ := os.Stat(filepath.Join(dir, "bin/deckd")); st.Mode()&0o111 == 0 {
		t.Error("deckd is not executable")
	}
	// The Tile is one key of deckd's grid: never part of a Multi Action, or of Key Logic, Action Wheel or Action
	// Trigger, where it would have no place.
	acts, _ := m["Actions"].([]any)
	tile, _ := acts[0].(map[string]any)
	if tile["SupportedInMultiActions"] != false || tile["SupportedInKeyLogicActions"] != false {
		t.Errorf("the Tile may be put in a Multi Action or Key Logic: %v", tile)
	}
}

func TestProfileHasTheActionOnEveryKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "deck.streamDeckProfile")
	if err := Profile(path, "mk2"); err != nil {
		t.Fatal(err)
	}
	z, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	tiles := 0
	for _, f := range z.File {
		if !strings.HasSuffix(f.Name, "manifest.json") || strings.Count(f.Name, "/") != 3 {
			continue
		}
		r, _ := f.Open()
		var page struct {
			Controllers []struct {
				Actions map[string]struct{ UUID string }
			}
		}
		json.NewDecoder(r).Decode(&page)
		r.Close()
		for _, a := range page.Controllers[0].Actions {
			if a.UUID == ActionUUID {
				tiles++
			}
		}
	}
	if tiles != 15 {
		t.Fatalf("%d tiles, want 15", tiles)
	}
}

// The app's manifest schema sets each image's size, and wants the category and action icons in white on a transparent
// background so it can tint them.
func TestImagesMeetTheAppsRules(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "deckd")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	dir, err := Plugin(t.TempDir(), bin, false)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"plugin": 256, "category": 28, "action": 20, "key": 72}
	for name, px := range want {
		for _, v := range []struct {
			suffix string
			px     int
		}{{"", px}, {"@2x", px * 2}} {
			f, err := os.Open(filepath.Join(dir, "assets", name+v.suffix+".png"))
			if err != nil {
				t.Fatal(err)
			}
			img, err := png.Decode(f)
			_ = f.Close()
			if err != nil {
				t.Fatal(err)
			}
			if b := img.Bounds(); b.Dx() != v.px || b.Dy() != v.px {
				t.Errorf("%s%s is %dx%d, want %dx%d", name, v.suffix, b.Dx(), b.Dy(), v.px, v.px)
			}
			if name != "category" && name != "action" {
				continue
			}
			b := img.Bounds()
			for y := b.Min.Y; y < b.Max.Y; y++ {
				for x := b.Min.X; x < b.Max.X; x++ {
					r, g, bl, a := img.At(x, y).RGBA()
					if r != a || g != a || bl != a { // premultiplied: white at any opacity has r = g = b = a
						t.Fatalf("%s%s pixel (%d,%d) is not white: %d %d %d %d", name, v.suffix, x, y, r, g, bl, a)
					}
				}
			}
		}
	}
	m, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var man struct {
		Actions []struct{ States []struct{ Image string } }
	}
	if err := json.Unmarshal(m, &man); err != nil {
		t.Fatal(err)
	}
	if len(man.Actions) != 1 || len(man.Actions[0].States) != 1 || man.Actions[0].States[0].Image != "assets/key" {
		t.Errorf("the key's state image is not assets/key: %+v", man.Actions)
	}
}
