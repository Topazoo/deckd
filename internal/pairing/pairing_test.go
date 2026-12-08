package pairing

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// testKey is the bytes 0 to 31.
var testKey = func() []byte {
	k := make([]byte, KeyLen)
	for i := range k {
		k[i] = byte(i)
	}
	return k
}()

// The proofs are HMAC-SHA256 of fixed words and both nonces, in base64url: the same vector is checked by the
// extension's own test (integrations/browser-extension/test/worker.test.mjs), worked out with Python's hmac.
func TestTheProofsMatchTheExtensions(t *testing.T) {
	c, s := strings.Repeat("A", 22), strings.Repeat("B", 22)
	if got := Prove(testKey, ServerSays, c, s); got != "FhvKFHdTsP_N6UkqhOuaM09Ld0jR6E9RL7-0b6yD-C4" {
		t.Errorf("server proof %s", got)
	}
	if got := Prove(testKey, ExtensionSays, s, c); got != "HcUNxV3KQ1b9fCKeE_xsemsZAfOMoCk96HpVDE5uBKc" {
		t.Errorf("extension proof %s", got)
	}
}

// The key file is read only when it is a plain file only its owner can read, holding a 32-byte key.
func TestReadKey(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, KeyFile)
	write := func(s string, mode os.FileMode) {
		_ = os.Remove(p)
		if err := os.WriteFile(p, []byte(s), mode); err != nil {
			t.Fatal(err)
		}
		_ = os.Chmod(p, mode)
	}
	good := `{"key":"` + base64.RawURLEncoding.EncodeToString(testKey) + `"}`
	write(good, 0o600)
	if k, err := ReadKey(p); err != nil || string(k) != string(testKey) {
		t.Fatalf("good key: %v", err)
	}
	for name, f := range map[string]func(){
		"readable by others": func() { write(good, 0o644) },
		"short":              func() { write(`{"key":"AAEC"}`, 0o600) },
		"not json":           func() { write("key", 0o600) },
		"a link":             func() { _ = os.Remove(p); _ = os.Symlink(filepath.Join(dir, "elsewhere"), p) },
		"missing":            func() { _ = os.Remove(p) },
	} {
		f()
		if _, err := ReadKey(p); err == nil {
			t.Errorf("%s: read", name)
		}
	}
}

// A new key file reads back as a key, and two new keys differ.
func TestNewKey(t *testing.T) {
	dir := t.TempDir()
	var keys []string
	for i := range 2 {
		b, err := NewKey()
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, KeyFile+string(rune('a'+i)))
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
		k, err := ReadKey(p)
		if err != nil {
			t.Fatal(err)
		}
		keys = append(keys, string(k))
	}
	if keys[0] == keys[1] {
		t.Fatal("two new keys are the same")
	}
}
