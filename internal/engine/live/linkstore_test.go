package live

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/engine/model"
)

// The links files are the deck's own: written private, read only when a plain file of sane size, removed when old.
func TestTheLinksFilesAreKeptPrivateAndChecked(t *testing.T) {
	home := t.TempDir()
	now := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	h := &Hub{cfg: Config{Home: home, Now: func() time.Time { return now }, Log: func(string, ...any) {}}}
	const id = "11111111-2222-3333-4444-555555555555"
	s := &Session{Reg: Registry{SessionID: id}, Model: model.New(id)}
	s.Model.Recall([]model.Link{{URL: "https://claude.ai/artifact/aaaaaaaaaaaaaaaaaaaaaa", At: now}}, nil)
	h.saveLinks(s)
	p := filepath.Join(home, ".deckd", "links", id+".json")
	fi, err := os.Stat(p)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("links file: %v %v", fi, err)
	}
	if di, err := os.Stat(filepath.Dir(p)); err != nil || di.Mode().Perm() != 0o700 {
		t.Fatalf("links folder: %v %v", di, err)
	}
	read := func() int {
		r := &Session{Reg: Registry{SessionID: id}, Model: model.New(id)}
		h.loadLinks(r)
		return len(r.Model.Links)
	}
	if n := read(); n != 1 {
		t.Fatalf("read back %d links", n)
	}
	// A symlink in its place is not followed.
	other := filepath.Join(home, "elsewhere.json")
	b, _ := os.ReadFile(p)
	if err := os.WriteFile(other, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, p); err != nil {
		t.Fatal(err)
	}
	if n := read(); n != 0 {
		t.Errorf("followed a symlink: %d links", n)
	}
	// A file too large is not read.
	_ = os.Remove(p)
	if err := os.WriteFile(p, append(b, make([]byte, linksMaxFile)...), 0o600); err != nil {
		t.Fatal(err)
	}
	if n := read(); n != 0 {
		t.Errorf("read a file of %d bytes: %d links", linksMaxFile+len(b), n)
	}
	// Old files go; new ones and files of other names stay.
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(home, ".deckd", "links", "22222222-2222-3333-4444-555555555555.json")
	keep := filepath.Join(home, ".deckd", "links", "notes.txt")
	for _, f := range []string{old, keep} {
		if err := os.WriteFile(f, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	past := now.Add(-linksKeep - time.Hour)
	for _, f := range []string{old, keep} {
		if err := os.Chtimes(f, past, past); err != nil {
			t.Fatal(err)
		}
	}
	h.pruneLinks()
	for f, want := range map[string]bool{p: true, old: false, keep: true} {
		if _, err := os.Stat(f); (err == nil) != want {
			t.Errorf("%s: present %v, want %v", filepath.Base(f), err == nil, want)
		}
	}
}
