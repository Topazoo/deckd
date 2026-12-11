package pairing

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The code, the key and deckd's proof after a pairing, for one transcript, as Python's hmac works them out
// (integrations/browser-extension/test/worker.test.mjs checks the extension against the same three).
func TestPairingOnTheDeckVector(t *testing.T) {
	z := make([]byte, 32)
	for i := range z {
		z[i] = byte(i)
	}
	tr := Transcript("PUB-E", "PUB-D", "AAAAAAAAAAAAAAAAAAAAAA", "BBBBBBBBBBBBBBBBBBBBBB")
	if c := Code(z, tr); c != "762 217" {
		t.Errorf("code %q", c)
	}
	k := Derive(z, tr)
	if s := base64.RawURLEncoding.EncodeToString(k); s != "geOpt6iwtVTLGnx5R6YIu8EZN3yPiuW4nsQsy7wrGok" {
		t.Errorf("key %q", s)
	}
	if p := Prove(k, PairedSays, "ID", "AAAAAAAAAAAAAAAAAAAAAA|BBBBBBBBBBBBBBBBBBBBBB"); p != "6G1hUkuDErxKVBg_4IWQi8EYforc2XdJC8We7kGwCOM" {
		t.Errorf("paired proof %q", p)
	}
}

// The store keeps each pairing in a file only its owner can read, finds a key by id, keeps the newest 16, forgets by
// id or all at once, and reads back what it wrote. A file others can read, or that is not a plain file, is refused.
func TestTheStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "pairings.json")
	s, err := OpenStore(path)
	if err != nil || len(s.List()) != 0 {
		t.Fatalf("no file yet: %v %v", s, err)
	}
	key := func(b byte) []byte {
		k := make([]byte, KeyLen)
		k[0] = b
		return k
	}
	t0 := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	a, err := s.Add(key(1), "Google Chrome", t0)
	if err != nil || len(a.ID) != 22 {
		t.Fatalf("add: %+v %v", a, err)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("the file: %v %v", fi, err)
	}
	if k, ok := s.Key(a.ID); !ok || k[0] != 1 {
		t.Fatalf("key by id: %v %v", k, ok)
	}
	if _, ok := s.Key("nobody"); ok {
		t.Fatal("an id it does not keep")
	}
	if _, err := s.Add(make([]byte, 5), "x", t0); err == nil {
		t.Fatal("a short key")
	}
	for i := 2; i <= 17; i++ {
		if _, err := s.Add(key(byte(i)), "Dia", t0.Add(time.Duration(i)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	if l := s.List(); len(l) != MaxPairings || l[0].Key == a.Key {
		t.Fatalf("the newest 16 kept: %d, oldest %+v", len(l), l[0])
	}
	again, err := OpenStore(path)
	if err != nil || len(again.List()) != MaxPairings || again.List()[15].Browser != "Dia" {
		t.Fatalf("read back: %v", err)
	}
	last := again.List()[15]
	if n, err := again.Remove(last.ID[:6]); err != nil || n != 1 {
		t.Fatalf("forget one: %d %v", n, err)
	}
	if _, ok := again.Key(last.ID); ok {
		t.Fatal("a forgotten key")
	}
	if n, err := again.Remove(""); err != nil || n != MaxPairings-1 || len(again.List()) != 0 {
		t.Fatalf("forget all: %d %v", n, err)
	}

	// Another process (deckd unpair) changes the file: the running deckd's store reads it again at the next lookup.
	other, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	b, err := again.Add(key(9), "Brave", t0)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := other.Key(b.ID); !ok {
		t.Fatal("a pairing another store added")
	}
	if n, err := other.Remove(b.ID); err != nil || n != 1 {
		t.Fatalf("%d %v", n, err)
	}
	if _, ok := again.Key(b.ID); ok {
		t.Fatal("a pairing another store forgot")
	}

	for _, mode := range []os.FileMode{0o640, 0o604} {
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenStore(path); err == nil {
			t.Fatalf("a file others can read (mode %o)", mode)
		}
	}
	dir := filepath.Join(t.TempDir(), "pairings.json")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(dir); err == nil {
		t.Fatal("a folder")
	}
}
