package pairing

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Pairing is one browser's key, made by pairing on the deck.
type Pairing struct {
	ID      string    `json:"id"`      // 16 random bytes, unpadded base64url: how the browser names its key
	Key     string    `json:"key"`     // 32 bytes, unpadded base64url
	Browser string    `json:"browser"` // what the extension said it runs in, for deckd doctor
	Added   time.Time `json:"added"`
}

// MaxPairings is the most browsers deckd keeps a key for; a new one beyond it replaces the oldest.
const MaxPairings = 16

// Store is the pairings deckd keeps, in a file only its owner can read or write (~/.deckd/pairings.json). It reads
// the file again when the file changes, so deckd unpair, another process, takes effect at the next connection.
type Store struct {
	path string
	mu   sync.Mutex
	list []Pairing
	seen os.FileInfo // the file as last read or written; nil: none
}

// OpenStore reads the pairings file at path; a file that is not there is no pairings yet.
func OpenStore(path string) (*Store, error) {
	s := &Store{path: path}
	if err := s.reload(); err != nil {
		return nil, err
	}
	return s, nil
}

// reload reads the file if it changed since it was last read or written (with s.mu held, or before s is shared). A
// file that went away is no pairings; one that cannot be used keeps the pairings as they were and says why.
func (s *Store) reload() error {
	fi, err := os.Lstat(s.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		s.list, s.seen = nil, nil
		return nil
	case err != nil:
		return err
	case s.seen != nil && fi.ModTime().Equal(s.seen.ModTime()) && fi.Size() == s.seen.Size():
		return nil
	case !fi.Mode().IsRegular():
		return fmt.Errorf("%s is not a plain file", s.path)
	case fi.Mode().Perm()&0o077 != 0:
		return fmt.Errorf("%s can be read by others (mode %o): chmod 600 it", s.path, fi.Mode().Perm())
	}
	f, err := os.Open(s.path) // #nosec G304 -- deckd's own pairings file, checked above
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 64<<10))
	if err != nil {
		return err
	}
	var list []Pairing
	if err := json.Unmarshal(b, &list); err != nil {
		return fmt.Errorf("%s: %w", s.path, err)
	}
	s.list, s.seen = list, fi
	return nil
}

// Key is the key of the pairing named id.
func (s *Store) Key(id string) ([]byte, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.reload() // a file that cannot be read now keeps the keys as they were
	for _, p := range s.list {
		if p.ID == id {
			k, err := base64.RawURLEncoding.DecodeString(p.Key)
			return k, err == nil && len(k) == KeyLen
		}
	}
	return nil, false
}

// List is the pairings, oldest first.
func (s *Store) List() []Pairing {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.reload()
	return append([]Pairing(nil), s.list...)
}

// Add keeps a new pairing and writes the file.
func (s *Store) Add(key []byte, browser string, now time.Time) (Pairing, error) {
	if len(key) != KeyLen {
		return Pairing{}, errors.New("a pairing key is 32 bytes")
	}
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return Pairing{}, err
	}
	p := Pairing{ID: base64.RawURLEncoding.EncodeToString(id), Key: base64.RawURLEncoding.EncodeToString(key),
		Browser: browser, Added: now.UTC()}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.reload(); err != nil {
		return Pairing{}, err
	}
	list := append(append([]Pairing(nil), s.list...), p)
	sort.SliceStable(list, func(i, j int) bool { return list[i].Added.Before(list[j].Added) })
	if len(list) > MaxPairings {
		list = list[len(list)-MaxPairings:]
	}
	if err := s.write(list); err != nil {
		return Pairing{}, err
	}
	s.list = list
	return p, nil
}

// Remove forgets the pairings whose id begins with prefix ("" forgets all) and writes the file; it returns how many.
func (s *Store) Remove(prefix string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.reload(); err != nil {
		return 0, err
	}
	var keep []Pairing
	for _, p := range s.list {
		if prefix != "" && !strings.HasPrefix(p.ID, prefix) {
			keep = append(keep, p)
		}
	}
	gone := len(s.list) - len(keep)
	if gone == 0 {
		return 0, nil
	}
	if err := s.write(keep); err != nil {
		return 0, err
	}
	s.list = keep
	return gone, nil
}

// write replaces the file whole: a new file only its owner can read, renamed over the old one.
func (s *Store) write(list []Pairing) error {
	if list == nil {
		list = []Pairing{}
	}
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".pairings-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), s.path); err != nil {
		return err
	}
	if fi, err := os.Lstat(s.path); err == nil {
		s.seen = fi
	}
	return nil
}
