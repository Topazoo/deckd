package live

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/topazoo/deckd/internal/engine/model"
)

// Each open chat's links are kept in ~/.deckd/links/<session id>.json: a deck start reads only the end of a
// transcript, and 40 of 49 chat link sightings left that part within an hour, so a restart lost what a chat still
// open had published (audit 2026-12-08). The files hold only links and their titles, are private to the user, and
// are read back as untrusted (model.Recall checks each link).

const (
	linksKeep    = 30 * 24 * time.Hour // a links file untouched this long is removed when the deck starts
	linksMaxFile = 1 << 20             // a links file larger than this is not read
	linksMaxRead = 400                 // at most this many links are read from one file (a chat keeps 200)
)

type keptLink struct {
	URL string    `json:"url"`
	At  time.Time `json:"at"`
}

type keptLinks struct {
	Links  []keptLink        `json:"links"`
	Titles map[string]string `json:"titles,omitempty"`
}

func (h *Hub) linksDir() string { return filepath.Join(h.cfg.Home, ".deckd", "links") }

// loadLinks gives a session the links kept for it by an earlier run, if any.
func (h *Hub) loadLinks(s *Session) {
	if s.Model == nil || !ValidSessionID(s.ID()) {
		return
	}
	p := filepath.Join(h.linksDir(), s.ID()+".json")
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > linksMaxFile {
		return
	}
	b, err := os.ReadFile(p) // #nosec G304 -- a path built from a checked session id
	if err != nil {
		return
	}
	var k keptLinks
	if json.Unmarshal(b, &k) != nil {
		return
	}
	links := make([]model.Link, 0, min(len(k.Links), linksMaxRead))
	for _, l := range k.Links[:min(len(k.Links), linksMaxRead)] {
		links = append(links, model.Link{URL: l.URL, At: l.At})
	}
	s.Model.Recall(links, k.Titles)
	s.keptSig = linksSig(s.Model)
}

// saveLinks keeps a session's links when they changed since they were last kept.
func (h *Hub) saveLinks(s *Session) {
	if s.Model == nil || !ValidSessionID(s.ID()) {
		return
	}
	sig := linksSig(s.Model)
	if sig == s.keptSig {
		return
	}
	k := keptLinks{Links: make([]keptLink, 0, len(s.Model.Links)), Titles: map[string]string{}}
	for _, l := range s.Model.Links {
		k.Links = append(k.Links, keptLink{URL: l.URL, At: l.At})
		if t := s.Model.Titles[l.URL]; t != "" {
			k.Titles[l.URL] = t
		}
	}
	sort.Slice(k.Links, func(i, j int) bool { return k.Links[i].At.Before(k.Links[j].At) })
	b, err := json.Marshal(k)
	if err != nil {
		return
	}
	if err := writePrivate(h.linksDir(), s.ID()+".json", b); err != nil {
		h.cfg.Log("keep links: %v", err)
		return
	}
	s.keptSig = sig
}

// writePrivate writes name in dir (made private if new) through a temporary file, so a reader never sees half of it.
func writePrivate(dir, name string, b []byte) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "."+name+".*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, werr := f.Write(b)
	cerr := f.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("write %s: %v %v", name, werr, cerr)
	}
	if err := os.Rename(tmp, filepath.Join(dir, name)); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// linksSig changes whenever a session's links or titles do: their count, the newest sighting and the titles' count.
func linksSig(m *model.Session) string {
	var newest time.Time
	for _, l := range m.Links {
		if l.At.After(newest) {
			newest = l.At
		}
	}
	return fmt.Sprintf("%d %d %d", len(m.Links), newest.UnixNano(), len(m.Titles))
}

// pruneLinks removes the links files of chats untouched for linksKeep.
func (h *Hub) pruneLinks() {
	es, err := os.ReadDir(h.linksDir())
	if err != nil {
		return
	}
	now := h.cfg.Now()
	for _, e := range es {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || !ValidSessionID(id) {
			continue
		}
		if fi, err := e.Info(); err == nil && fi.Mode().IsRegular() && now.Sub(fi.ModTime()) > linksKeep {
			_ = os.Remove(filepath.Join(h.linksDir(), e.Name()))
		}
	}
}
