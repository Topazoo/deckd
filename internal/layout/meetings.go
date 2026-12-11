package layout

import (
	"strings"
	"time"

	"github.com/topazoo/deckd/internal/calendar"
	"github.com/topazoo/deckd/internal/face"
)

// Meetings from the calendar feed (package calendar): a MEETINGS key on MORE and its page with the rest of today's
// meetings, and a JOIN key in the call's place on home (callSpot) from five minutes before a meeting with a video link
// until ten minutes after it starts. That is the key that becomes the call's once the call is on, so the press that
// joins and the press that goes back to the call are in the same place.

const (
	joinBefore = 5 * time.Minute
	joinAfter  = 10 * time.Minute
)

func init() {
	RegisterPage("meetings", meetingsPage)
}

// upcoming is the meetings that have not ended, by start.
func upcoming(in Input) []calendar.Event {
	var out []calendar.Event
	for _, e := range in.Calendar.Events {
		if e.End.After(in.Now) {
			out = append(out, e)
		}
	}
	return out
}

// meetingWords is a meeting's title for a key; a meeting with no title is MEETING.
func meetingWords(e calendar.Event) string {
	if t := strings.TrimSpace(e.Title); t != "" {
		return strings.ToUpper(t)
	}
	return "MEETING"
}

// startWords says when a meeting starts, or how long since it did.
func startWords(e calendar.Event, now time.Time) string {
	switch d := e.Start.Sub(now); {
	case d > 59*time.Minute:
		return clock(e.Start)
	case d >= time.Minute:
		return "IN " + strings.ToUpper(Age(d))
	case d > -time.Minute:
		return "STARTS NOW"
	default:
		return strings.ToUpper(Age(-d)) + " IN, " + strings.ToUpper(Age(e.End.Sub(now))) + " LEFT"
	}
}

// joinKey is the JOIN key in the call's place on home; ok is false when no meeting with a link is about to start.
func joinKey(in Input) (Key, bool) {
	if callOn(in) {
		return Key{}, false
	}
	for _, e := range upcoming(in) {
		if e.Link == "" || in.Now.Before(e.Start.Add(-joinBefore)) || !in.Now.Before(e.Start.Add(joinAfter)) {
			continue
		}
		var state string
		switch since := in.Now.Sub(e.Start); {
		case since >= time.Minute:
			state = "STARTED " + strings.ToUpper(Age(since)) + " AGO"
		case since > -time.Minute: // the minute either side of the start
			state = "STARTS NOW"
		default: // a minute or more to go: startWords says IN 3M (its own STARTS NOW is the case above)
			state = "STARTS " + startWords(e, in.Now)
		}
		if macMuted(in) && !onHome(in, "mic") { // without MIC on home only MORE shows a muted Mac mic, a press away
			state = "MAC MIC MUTED"
		}
		return Key{Face: face.Key{Kind: face.Tile, Icon: "video-camera", Name: "JOIN " + meetingWords(e), State: state, Lane: face.Turn, Mark: face.MarkOut},
			Tap: &Action{Kind: "url", URL: e.Link, Label: "join " + e.Title}, Ident: "meet:join:" + e.UID + e.Start.Format(time.RFC3339)}, true
	}
	return Key{}, false
}

// meetingsKey is MORE's MEETINGS key; ok is false with no feed set up.
func meetingsKey(in Input) (Key, bool) {
	c := in.Calendar
	if !c.Enabled {
		return Key{}, false
	}
	k := Key{Face: face.Key{Kind: face.Tile, Icon: "users", Name: "MEETINGS", State: "NONE TODAY", Lane: face.Quiet, Mark: face.MarkPage},
		Tap: &Action{Kind: "view", View: "meetings", Label: "meetings"}, Ident: "more:meetings"}
	switch up := upcoming(in); {
	case c.Err != "" && c.At.IsZero():
		k.Face.State, k.Face.Lane = c.Err, face.Stall
	case len(up) > 0:
		k.Face.State = "NEXT " + clock(up[0].Start)
		if !up[0].Start.After(in.Now) {
			k.Face.State = "ONE ON NOW"
		}
	}
	return k, true
}

// meetingsPage lists the meetings ahead in the next day, the one on now first; a tap opens a meeting's video link.
func meetingsPage(in Input) (title, state string, keys []Key) {
	c := in.Calendar
	state = "NEXT 24 HOURS"
	if c.Err != "" {
		keys = append(keys, flatKey("warning", c.Err, "TRIES AGAIN SOON", face.Stall, "meet:err"))
	}
	for _, e := range upcoming(in) {
		k := Key{Face: face.Key{Kind: face.Tile, Icon: "users", Name: meetingWords(e), State: startWords(e, in.Now), Lane: face.Quiet},
			Ident: "meet:" + e.UID + e.Start.Format(time.RFC3339)}
		if e.Start.Sub(in.Now) > 12*time.Hour || e.Start.Local().Day() != in.Now.Local().Day() {
			k.Face.State = dayClock(e.Start)
		}
		if e.Link != "" {
			k.Face.Icon, k.Face.Mark = "video-camera", face.MarkOut
			k.Tap = &Action{Kind: "url", URL: e.Link, Label: "join " + e.Title}
		}
		if !e.Start.After(in.Now) {
			k.Face.Lane = face.Work
		}
		keys = append(keys, k)
	}
	if len(keys) == 0 {
		keys = append(keys, flatKey("check-circle", "NO MEETINGS", "IN THE NEXT DAY", face.Quiet, "meet:none"))
	}
	if c.Skipped > 0 {
		keys = append(keys, flatKey("warning", itoa(c.Skipped)+" REPEATS NOT READ", "ONLY THEIR FIRST SHOWS", face.Quiet, "meet:skipped"))
	}
	return "MEETINGS", state, keys
}
