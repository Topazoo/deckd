package bundle

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/topazoo/deckd/internal/pairing"
)

// deckd install writes the calls extension where the browser loads it from: the extension's files as they are in
// the repo, readable by their owner only, and no key file (each browser pairs on the deck). A key file an older
// install wrote stays, so a copy a browser loaded before keeps working until it reloads.
func TestExtensionIsWrittenWithoutAKey(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "browser-extension")
	if err := Extension(dir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"manifest.json", "worker.js", "calls.js", "pair.html", "pair.js"} {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		want, err := os.ReadFile(filepath.Join("..", "..", "integrations", "browser-extension", name))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s differs from the repo's", name)
		}
		if fi, _ := os.Stat(filepath.Join(dir, name)); fi.Mode().Perm() != 0o600 {
			t.Errorf("%s mode %o", name, fi.Mode().Perm())
		}
	}
	if fi, _ := os.Stat(dir); fi.Mode().Perm() != 0o700 {
		t.Errorf("folder mode %o", fi.Mode().Perm())
	}
	if _, err := os.Stat(filepath.Join(dir, pairing.KeyFile)); !os.IsNotExist(err) {
		t.Fatalf("a key file was made: %v", err)
	}
	old, err := pairing.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, pairing.KeyFile), old, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Extension(dir); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, pairing.KeyFile)); err != nil || !bytes.Equal(b, old) {
		t.Fatalf("an older install's key file was not left as it was: %v", err)
	}
}

// Web pages may read an extension's web-accessible resources; none of its files need to be, and an older install's
// key file must never be one.
func TestTheKeyIsNotWebAccessible(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "integrations", "browser-extension", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if _, ok := m["web_accessible_resources"]; ok {
		t.Fatal("the manifest lists web-accessible resources: the pairing key must never be among them")
	}
}
