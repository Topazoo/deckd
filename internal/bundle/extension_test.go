package bundle

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/topazoo/deckd/internal/pairing"
)

// deckd install writes the calls extension where the browser loads it from, with the pairing key beside it: the
// extension's files as they are in the repo, a key the bridge reads, all readable by their owner only. Installing
// again keeps the key, so the extension the browser has loaded stays paired; a key file that is bad is replaced.
func TestExtensionIsWrittenWithItsKey(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "browser-extension")
	made, err := Extension(dir)
	if err != nil || !made {
		t.Fatalf("first install: made %v, %v", made, err)
	}
	for _, name := range []string{"manifest.json", "worker.js", "calls.js"} {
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
	}
	if fi, _ := os.Stat(dir); fi.Mode().Perm() != 0o700 {
		t.Errorf("folder mode %o", fi.Mode().Perm())
	}
	key, err := pairing.ReadKey(filepath.Join(dir, pairing.KeyFile))
	if err != nil {
		t.Fatal(err)
	}
	made, err = Extension(dir)
	if err != nil || made {
		t.Fatalf("second install: made %v, %v", made, err)
	}
	if again, _ := pairing.ReadKey(filepath.Join(dir, pairing.KeyFile)); string(again) != string(key) {
		t.Fatal("installing again changed the key")
	}
	_ = os.Chmod(filepath.Join(dir, pairing.KeyFile), 0o644)
	if made, err = Extension(dir); err != nil || !made {
		t.Fatalf("a key readable by others was kept: made %v, %v", made, err)
	}
	if _, err := pairing.ReadKey(filepath.Join(dir, pairing.KeyFile)); err != nil {
		t.Fatal(err)
	}
}

// Web pages may read an extension's web-accessible resources; the pairing key must not be one.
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
