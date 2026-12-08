package live

import (
	"time"

	"github.com/topazoo/deckd/internal/engine/model"
	"github.com/topazoo/deckd/internal/intake/safe"
)

// Replay is a hub fed recorded transcript lines instead of watched files, for deckd replay (the exchange in
// tools/replay/ADAPTER.md). A line reaches the session model the way the tailer hands it a live line (Feed inside
// safe.Do), and a session is read back through sessionSnap, the code Snapshot uses for the keys, so a replay scores
// the engine the deck runs. Claude Code's live status comes from the caller, in place of the registry and
// claude agents --json. A Replay reads no files, runs no programs and is not safe for concurrent use.
type Replay struct {
	h            *Hub
	turnDebounce time.Duration
	fed, bad     int
}

// NewReplay returns a replay hub with no sessions. turnDebounce is Config.TurnDebounce (zero: the deck's default).
func NewReplay(turnDebounce time.Duration) *Replay {
	r := &Replay{turnDebounce: turnDebounce}
	r.Reset()
	return r
}

// Reset forgets every session. The line counts stay.
func (r *Replay) Reset() {
	// With Home given, New cannot fail; a replay hub never runs, so nothing under Home is ever opened.
	r.h, _ = New(Config{Home: "/dev/null", NoPoll: true, TurnDebounce: r.turnDebounce})
}

// Feed applies one transcript line to session id, which starts on its first line.
func (r *Replay) Feed(id string, line []byte) {
	s := r.h.sessions[id]
	if s == nil {
		s = &Session{Reg: Registry{SessionID: id}, Model: model.New(id)}
		r.h.sessions[id] = s
	}
	bad := s.Model.BadLines
	r.fed++
	if !safe.Do("intake", func() { s.Model.Feed(line) }) || s.Model.BadLines > bad {
		r.bad++
	}
}

// View pictures session id at now as the live deck would, with agent in place of its entry in claude agents --json
// (nil: no entry, no status). ok is false for a session never fed.
func (r *Replay) View(id string, agent *Agent, now time.Time) (snap SessionSnap, ok bool) {
	s := r.h.sessions[id]
	if s == nil {
		return SessionSnap{}, false
	}
	s.Agent = agent
	return r.h.sessionSnap(s, now, false), true
}

// Lines reports how many lines were fed and how many of them the model could not read (not JSON of the shape it
// decodes, or a line it panicked on).
func (r *Replay) Lines() (fed, bad int) { return r.fed, r.bad }
