package layout

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/face"
)

// A mark contains no call link, meeting title, audio, or note contents.
type meetingMark struct {
	kind    string
	seconds int
}

type meetingLog struct {
	id                 string
	since, last, ended time.Time
	rows               []meetingMark
}

func meetingTarget(state apps.State, now time.Time) (id string, since time.Time, reason string) {
	c, g := state.Call, state.Granola
	switch {
	case c.Multiple():
		reason = "Multiple calls"
	case meetingLive(c):
		id, since = c.ID(), c.Since
	case g.Recording && g.Known && g.Fresh(now):
		id, since = "granola:"+g.Since.UTC().Format(time.RFC3339Nano), g.Since
	case g.Recording || g.Installed && (!g.Known || !g.Fresh(now)):
		reason = "Check input"
	default:
		reason = "No meeting"
	}
	if id != "" && (since.IsZero() || since.After(now)) {
		id, reason = "", "No timer"
	}
	return
}

func (m *Memory) observeMeeting(state apps.State, now time.Time) {
	log := &m.marks
	if log.id == "" {
		return
	}
	id, since, _ := meetingTarget(state, now)
	if !log.ended.IsZero() && now.Sub(log.ended) >= time.Hour {
		*log = meetingLog{}
		return
	}
	if id == log.id {
		log.last = now
		log.ended = time.Time{}
		return
	}
	if log.ended.IsZero() {
		log.ended = now.Round(0) // include time the Mac spends asleep
	}
	// Granola can keep using the input after a call. Its ongoing input
	// cannot extend the old call's clock. Keep the old recap available
	// until the first standalone mark, or a genuinely new session.
	newCall := !state.Call.Multiple() && meetingLive(state.Call)
	newInput := id != "" && (strings.HasPrefix(log.id, "granola:") || since.After(log.last))
	if newCall || newInput {
		*log = meetingLog{}
	}
}

// MarkMeeting checks the displayed target again at release but uses the
// key-down timestamp. Ordered insertion handles two keys released in reverse.
func (m *Memory) MarkMeeting(state apps.State, target, kind string, down, now time.Time) bool {
	m.observeMeeting(state, now)
	id, since, _ := meetingTarget(state, now)
	if id == "" || id != target || down.Before(since) || down.After(now) || (kind != "Decision" && kind != "Action") {
		return false
	}
	if m.marks.id != id {
		m.marks = meetingLog{id: id, since: since, last: now}
	}
	mark := meetingMark{kind: kind, seconds: int(down.Sub(since) / time.Second)}
	rows := m.marks.rows
	pos := len(rows)
	for pos > 0 && rows[pos-1].seconds > mark.seconds {
		pos--
	}
	m.marks.rows = slices.Insert(rows, pos, mark)
	return true
}

// MeetingRecap is checked again on a copy press. It never writes a file.
func (m *Memory) MeetingRecap(state apps.State, target string, now time.Time) string {
	m.observeMeeting(state, now)
	if m.marks.id == "" || state.Call.Multiple() {
		return ""
	}
	if target == m.marks.id {
		return markMarkdown(m.marks.rows, "")
	}
	// All follow-up copies go through the same release-time guard as the
	// one-tap recap. They are valid only for the specified completed session.
	format, ok := strings.CutPrefix(target, m.marks.id+"/")
	if !ok || m.marks.ended.IsZero() || now.Before(m.marks.ended) {
		return ""
	}
	return m.marks.reviewText(format)
}

func markMarkdown(rows []meetingMark, filter string) string {
	var b strings.Builder
	b.WriteString("## Meeting markers\n\n")
	found := false
	for _, mark := range rows {
		if filter == "" || mark.kind == filter {
			b.WriteString(mark.markdown())
			found = true
		}
	}
	if !found {
		return ""
	}
	return b.String()
}

func markStamp(seconds int) string {
	return fmt.Sprintf("%02d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
}

func (mark meetingMark) markdown() string {
	check := ""
	if mark.kind == "Action" {
		check = "[ ] "
	}
	return fmt.Sprintf("- %s`%s` **%s**\n", check, markStamp(mark.seconds), mark.kind)
}

func meetingMarks(in Input) (Key, Key, Key) {
	m := in.Mem
	if m == nil {
		m = NewMemory()
	}
	id, _, reason := meetingTarget(in.Apps, in.Now)
	markKey := func(icon, label string) Key {
		key := "meeting:mark:" + label + ":" + id
		if id == "" {
			return flatKey(icon, label, reason, face.Quiet, key)
		}
		n := 0
		if m.marks.id == id {
			for _, mark := range m.marks.rows {
				if mark.kind == label {
					n++
				}
			}
		}
		state := "Tap to mark"
		if n > 0 {
			state = itoa(n) + " marked"
		}
		return Key{Ident: key, Face: face.Key{Kind: face.Tile, Icon: icon, Name: label, State: state, Lane: face.Quiet},
			Tap: &Action{Kind: "meetingMark", ID: id, Text: label, Label: "mark " + label}}
	}
	state := "No marks"
	if id == "" {
		state = reason
	}
	copyKey := flatKey("copy", "Copy recap", state, face.Quiet, "meeting:recap:empty")
	if text := m.MeetingRecap(in.Apps, m.marks.id, in.Now); text != "" {
		n := len(m.marks.rows)
		state = itoa(n) + plural(n, " mark", " marks")
		if !m.marks.ended.IsZero() {
			state = "Last · " + state
		}
		copyKey = Key{Ident: "meeting:recap:" + m.marks.id, Face: face.Key{Kind: face.Tile, Icon: "copy", Name: "Copy recap", State: state, Lane: face.OK},
			Tap: &Action{Kind: "copy", ID: m.marks.id, Text: text, Label: "copy meeting markers"}}
	}
	return markKey("check-circle", "Decision"), markKey("list-checks", "Action"), copyKey
}
