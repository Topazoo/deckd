package layout

import (
	"encoding/json"
	"os"
	"sort"
	"time"

	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/engine/model"
)

// Memory is what layout keeps between frames: which chat sits on which home chat key, and what you have seen. Chat keys
// survive a restart (Save, Load), because positions are muscle memory.
type Memory struct {
	Sky         string               `json:"sky,omitempty"`
	EaselMode   string               `json:"easelMode,omitempty"`
	ReducedHome bool                 `json:"reducedHome,omitempty"`
	Chats       map[string]int       `json:"chats"` // session id -> its place in the home chat row (0 is the leftmost)
	Seen        map[string]SeenMark  `json:"seen"`  // session id -> the state it was in when you looked
	Later       map[string]SeenMark  `json:"later"` // session id -> the state you set it aside in (a hold on its key)
	Pressed     map[int]time.Time    `json:"-"`     // key index -> last press
	Flash       map[string]time.Time `json:"-"`     // ident -> flash until

	chatAt     []int // key index of each home chat key, from the grid
	front      string
	frontAt    time.Time
	waitingOff int        // chats waiting on you with no home key this frame; ALL CHATS says so
	marks      meetingLog // elapsed times only, never saved
}

// SeenMark is the state a session was in when you looked at it.
type SeenMark struct {
	State string    `json:"state"`
	At    time.Time `json:"at"`
}

// NewMemory returns empty memory.
func NewMemory() *Memory {
	return &Memory{Chats: map[string]int{}, Seen: map[string]SeenMark{}, Later: map[string]SeenMark{}, Pressed: map[int]time.Time{}, Flash: map[string]time.Time{}}
}

// Load reads memory saved by Save; a missing or bad file gives empty memory. Files from older versions load too:
// their other fields are ignored.
func Load(path string) *Memory {
	m := NewMemory()
	b, err := os.ReadFile(path) // #nosec G304 -- the deck's own memory file in ~/.deckd
	if err != nil {
		return m
	}
	var saved Memory
	if json.Unmarshal(b, &saved) != nil {
		return m
	}
	m.SetSky(saved.Sky)
	m.ReducedHome = saved.ReducedHome
	if saved.EaselMode == "manual" || saved.EaselMode == "off" {
		m.EaselMode = saved.EaselMode
	}
	for k, v := range saved.Chats {
		if v >= 0 && v < N && live.ValidSessionID(k) {
			m.Chats[k] = v
		}
	}
	for k, v := range saved.Seen {
		if live.ValidSessionID(k) {
			m.Seen[k] = v
		}
	}
	for k, v := range saved.Later {
		if live.ValidSessionID(k) {
			m.Later[k] = v
		}
	}
	return m
}

// Save writes the parts of memory worth keeping across a restart.
func (m *Memory) Save(path string) error {
	b, err := json.Marshal(struct {
		Sky         string              `json:"sky,omitempty"`
		EaselMode   string              `json:"easelMode,omitempty"`
		ReducedHome bool                `json:"reducedHome,omitempty"`
		Chats       map[string]int      `json:"chats"`
		Seen        map[string]SeenMark `json:"seen"`
		Later       map[string]SeenMark `json:"later"`
	}{m.Sky, m.EaselMode, m.ReducedHome, m.Chats, m.Seen, m.Later})
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// MarkSeen records that you looked at a session (raised it from the deck, or its tab sat in front).
func (m *Memory) MarkSeen(s live.SessionSnap, now time.Time) {
	m.Seen[s.ID] = SeenMark{State: s.Lane + "|" + s.State, At: now}
}

// SetAside records a hold on a chat's key: the chat leaves the home row and turns grey until its state changes (an
// answer, a new turn, a new offer), as a mark as read does.
func (m *Memory) SetAside(id string, s live.SessionSnap, now time.Time) {
	if s.ID == id {
		m.Later[id] = SeenMark{State: s.Lane + "|" + s.State, At: now}
	}
}

// setAside reports whether you set s aside in the state it is still in.
func (m *Memory) setAside(s live.SessionSnap) bool {
	mk, ok := m.Later[s.ID]
	return ok && mk.State == s.Lane+"|"+s.State && (s.Since.IsZero() || !s.Since.After(mk.At))
}

// stillAsks reports whether a chat has stopped on something only you can move: a question, a permission prompt, a
// plan, an offered command, a usage limit or an API error, or a finished turn whose last reply asks you something.
// Looking at such a chat does not clear it, since a chat you looked at and left is still stalled on you; only the
// chat moving on does, or a hold that sets it aside. A finished turn that asks nothing (a report) is
// done once you have read it.
func stillAsks(s live.SessionSnap) bool {
	switch s.Lane {
	case model.LaneDecide, model.LaneStall:
		return true
	case model.LaneTurn:
		return s.State == "RESUME" || s.Ask != nil
	}
	return false
}

// Press records a press on key i.
func (m *Memory) Press(i int, now time.Time) { m.Pressed[i] = now }

// FlashKey makes the key about ident flash for a moment.
func (m *Memory) FlashKey(ident string, now time.Time) {
	m.Flash[ident] = now.Add(1500 * time.Millisecond)
}

// seen reports whether you have looked at s since it reached its current state. The state must match and must have
// begun before you looked: a chat that waited, worked while you were away and waits again is not seen.
func (m *Memory) seen(s live.SessionSnap) bool {
	mk, ok := m.Seen[s.ID]
	return ok && mk.State == s.Lane+"|"+s.State && (s.Since.IsZero() || !s.Since.After(mk.At))
}

// observe updates seen marks and the home chat row for a new frame. Until the sessions have been read once it
// changes nothing: a deck that has just started draws before its first read, and an empty list then would forget
// every chat's key and every seen mark the memory file brought back.
func (m *Memory) observe(in Input) {
	// A new call supersedes a recap even while another page is open or
	// the chat source has never been read.
	m.observeMeeting(in.Apps, in.Now)
	if src, ok := in.Snap.Sources["sessions"]; !ok || src.At.IsZero() {
		_, at := positions(gridOf(in))
		m.chatAt = at["chats"]
		return
	}
	now := in.Now
	front := ""
	for _, s := range in.Snap.Sessions {
		if s.Focused {
			front = s.ID
		}
	}
	if front != m.front {
		m.front, m.frontAt = front, now
	}
	if in.Away || in.IdleFor >= SeenIdle {
		// Nobody is there: a chat that finishes in the front tab now has not been seen. The count starts again when
		// someone is back, so it is seen SeenFront after the first input.
		m.frontAt = now
	}
	if front != "" && now.Sub(m.frontAt) >= SeenFront {
		for _, s := range in.Snap.Sessions {
			if s.ID == front && !m.seen(s) {
				m.MarkSeen(s, now)
			}
		}
	}
	_, at := positions(gridOf(in))
	m.chatAt = at["chats"]
	m.assignChats(in.Snap.Sessions, now)
	live := map[string]bool{}
	for _, s := range in.Snap.Sessions {
		live[s.ID] = true
	}
	for id, mk := range m.Later {
		if !live[id] && now.Sub(mk.At) > 24*time.Hour {
			delete(m.Later, id)
		}
	}
	for id, mk := range m.Seen {
		if !live[id] && now.Sub(mk.At) > 24*time.Hour {
			delete(m.Seen, id)
		}
	}
}

// Tiers of the home chat row: what a chat asks of you, most first. A blocked chat (a question, a permission prompt,
// a plan, a commit waiting to be signed) holds its key until it is answered. A chat still stopped on you after you
// looked keeps its key too, after the ones you have not seen; a finished report leaves once you have seen it.
const (
	tierBlocked = iota
	tierStopped // a usage limit or an API error
	tierWaiting // a finished turn, or a command offered at its end
	tierSeen    // seen, and still stopped on you
	tierNone    = -1
)

// blockedStates are the decide-lane states that stop a chat until you answer.
var blockedStates = map[string]bool{"APPROVE?": true, "ANSWER?": true, "PLAN OK?": true, "SIGN": true}

// rowTier says whether a chat belongs in the home chat row, and how much.
func rowTier(s live.SessionSnap, seen bool) int {
	if s.Tty == "" && !s.Signing {
		return tierNone // nothing to bring forward
	}
	switch {
	case s.Lane == model.LaneDecide && blockedStates[s.State]:
		return tierBlocked
	case s.Lane == model.LaneStall:
		return tierStopped // seen or not: it stays stopped until something moves it
	case seen && stillAsks(s):
		return tierSeen
	case seen:
		return tierNone
	case s.Lane == model.LaneDecide || s.Lane == model.LaneTurn:
		return tierWaiting
	}
	// A grey chat (a peer or task report that asked nothing) is not in the row: the row is what waits on you, and a
	// grey key there said IDLE beside chats that do wait.
	return tierNone
}

func (m *Memory) chatPressedRecently(place int, now time.Time) bool {
	if place < 0 || place >= len(m.chatAt) {
		return false
	}
	t, ok := m.Pressed[m.chatAt[place]]
	return ok && now.Sub(t) < SpotGuard
}

// assignChats keeps the home chat row stable: a chat keeps its key while it still belongs in the row; a new one
// takes the leftmost free key; when no key is free it takes the key of the chat that asks least (an update before a
// finished turn, then the one waiting longest), since the newest finished chat is the one you pick most. A key
// pressed in the last SpotGuard keeps its chat, so nothing moves under your finger.
func (m *Memory) assignChats(sessions []live.SessionSnap, now time.Time) {
	n := len(m.chatAt)
	type cand struct {
		s    live.SessionSnap
		tier int
	}
	elig := map[string]cand{}
	byID := map[string]live.SessionSnap{}
	for _, s := range sessions {
		byID[s.ID] = s
		if m.setAside(s) {
			continue
		}
		if t := rowTier(s, m.seen(s)); t != tierNone {
			elig[s.ID] = cand{s, t}
		}
	}
	owner := make([]string, n)
	for id, place := range m.Chats {
		_, ok := elig[id]
		_, alive := byID[id]
		switch {
		case place < 0 || place >= n || owner[place] != "":
			delete(m.Chats, id)
		case ok || (alive && m.chatPressedRecently(place, now)):
			owner[place] = id
		default:
			delete(m.Chats, id)
		}
	}
	var news []cand
	for id, c := range elig {
		if _, placed := m.Chats[id]; !placed {
			news = append(news, c)
		}
	}
	// Most asked first, then newest first; the id breaks ties so frames agree.
	sort.Slice(news, func(i, j int) bool {
		a, b := news[i], news[j]
		if a.tier != b.tier {
			return a.tier < b.tier
		}
		if !a.s.Since.Equal(b.s.Since) {
			return a.s.Since.After(b.s.Since)
		}
		return a.s.ID < b.s.ID
	})
	m.waitingOff = 0
	for _, c := range news {
		place := -1
		for p := 0; p < n; p++ {
			if owner[p] == "" && !m.chatPressedRecently(p, now) {
				place = p
				break
			}
		}
		if place < 0 { // no free key: replace the chat that asks least, if this one asks more or is newer
			worst := -1
			for p := 0; p < n; p++ {
				o, ok := elig[owner[p]]
				if !ok {
					continue
				}
				if worst < 0 {
					worst = p
					continue
				}
				w := elig[owner[worst]]
				if o.tier > w.tier || (o.tier == w.tier && o.s.Since.Before(w.s.Since)) {
					worst = p
				}
			}
			// The chat that asks least keeps its key while you have just pressed it: the newcomer waits for it rather
			// than displacing another chat that would then come back on a different key.
			if worst >= 0 && !m.chatPressedRecently(worst, now) {
				w := elig[owner[worst]]
				if c.tier < w.tier || (c.tier == w.tier && c.s.Since.After(w.s.Since)) {
					delete(m.Chats, owner[worst])
					if w.tier <= tierWaiting {
						m.waitingOff++
					}
					place = worst
				}
			}
		}
		if place < 0 {
			if c.tier <= tierWaiting {
				m.waitingOff++
			}
			continue
		}
		owner[place] = c.s.ID
		m.Chats[c.s.ID] = place
	}
}
