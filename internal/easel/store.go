package easel

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"time"
)

const Lifetime = 30 * time.Minute
const MaxBoards = 6

// Store lives in a single device runtime and is synchronized by that runtime.
// The id namespace separates the two providers even when their slugs match.
type Store struct {
	items  []Entry
	Pinned string
}

func (s *Store) Reset() { *s = Store{} }
func (s *Store) Prune(now time.Time) {
	s.items = slices.DeleteFunc(s.items, func(e Entry) bool {
		if now.Sub(e.At) < Lifetime {
			return false
		}
		if s.Pinned == e.ID {
			s.Pinned = ""
		}
		return true
	})
}
func (s *Store) Snapshot(mode string) Snapshot {
	return Snapshot{Items: s.items, Mode: mode, Pinned: s.Pinned}
}
func (s *Store) Find(id string) (Entry, bool) { return s.Snapshot("").Find(id) }
func (s *Store) Hide(id string) {
	for i := range s.items {
		if s.items[i].ID == id {
			s.items[i].Hidden = true
		}
	}
	if s.Pinned == id {
		s.Pinned = ""
	}
}
func (s *Store) Remove(id string) bool {
	n := len(s.items)
	s.items = slices.DeleteFunc(s.items, func(e Entry) bool { return e.ID == id })
	if s.Pinned == id {
		s.Pinned = ""
	}
	return n != len(s.items)
}

// Identical retries do not reopen a dismissed drawing or inflate revisions.
// An older chat cannot evict the drawing currently under the user's finger.
func (s *Store) Put(source string, b Board, now time.Time, protected string) (Entry, bool, error) {
	if !SourceOK(source) {
		return Entry{}, false, errors.New("unknown drawing source")
	}
	b, err := Validate(b)
	if err != nil {
		return Entry{}, false, err
	}
	b.Source = source
	b.ID = source + ":" + b.ID
	entry := Entry{Board: b, Revision: 1, At: now}
	if old, ok := s.Find(b.ID); ok {
		if reflect.DeepEqual(old.Board, b) {
			return old, false, nil
		}
		entry.Cursor, entry.LastView = old.Cursor, old.LastView
		entry.Revision = old.Revision + 1
		// One chat reuses its board ID. A heading edit or a measurement
		// patch must not undo Back. A genuinely new drawing changes both
		// the question and the subject, or swaps the diagram entirely.
		entry.Hidden = old.Hidden && !newTopic(old.Board, b)
		s.items = slices.DeleteFunc(s.items, func(e Entry) bool { return e.ID == b.ID })
	}
	if len(s.items) >= MaxBoards {
		for i := len(s.items) - 1; i >= 0; i-- {
			if s.items[i].ID != protected && s.items[i].ID != s.Pinned {
				s.items = slices.Delete(s.items, i, i+1)
				break
			}
		}
	}
	s.items = append([]Entry{entry}, s.items...)
	return entry, true, nil
}

// Observe is scoped to one provider and board. The cursor advances for
// navigation only. Content updates never masquerade as a reader's tap.
func (s *Store) Observe(id, view string) int {
	for i := range s.items {
		item := &s.items[i]
		if item.ID != id {
			continue
		}
		if view != item.LastView || item.Cursor == 0 {
			item.Cursor++
			item.LastView = view
		}
		return item.Cursor
	}
	return 0
}

func newTopic(old, next Board) bool {
	if old.Purpose == "" || next.Purpose == "" || strings.EqualFold(old.Purpose, next.Purpose) || strings.EqualFold(old.Title, next.Title) {
		return false
	}
	if old.Kind != next.Kind {
		return true
	}
	for _, n := range next.Nodes {
		for _, o := range old.Nodes {
			if strings.EqualFold(n.Label, o.Label) {
				return false
			}
		}
	}
	return len(next.Nodes) > 0 || !reflect.DeepEqual(old.Ink, next.Ink)
}
