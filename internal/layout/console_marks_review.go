package layout

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/topazoo/deckd/internal/face"
)

// Prompts are plain text for the clipboard. The user chooses where to paste
// one and which notes to share. The deck doesn't read notes or contact an agent.
const recapInstructions = "The timestamps below are elapsed times from the first observed call or input activity. They may differ from the timestamps in my notes. Use only notes I supply. If you don't have them, ask me to paste them. Keep unknown details open and flag uncertain matches. Return a draft here without sending messages or changing files."

func (log meetingLog) reviewText(format string) string {
	switch format {
	case "all":
		return markMarkdown(log.rows, "")
	case "Decision", "Action":
		return markMarkdown(log.rows, format)
	case "claude":
		return "Draft a short meeting follow-up in Markdown. Summarize each decision and list action items with owners and due dates where stated. Keep the matching timestamps.\n\n" + recapInstructions + "\n\n" + markMarkdown(log.rows, "")
	case "codex":
		return "Turn the meeting notes into a Markdown implementation checklist. Connect each task to its decision or action timestamp, include a verification step, and list unresolved questions.\n\n" + recapInstructions + "\n\n" + markMarkdown(log.rows, "")
	}
	if n, ok := strings.CutPrefix(format, "mark-"); ok {
		if i, err := strconv.Atoi(n); err == nil && i >= 0 && i < len(log.rows) {
			return log.rows[i].markdown()
		}
	}
	return ""
}

func lastMeeting(in Input) (meetingLog, bool) {
	if in.Mem == nil {
		return meetingLog{}, false
	}
	in.Mem.observeMeeting(in.Apps, in.Now)
	log := in.Mem.marks
	return log, !in.Apps.Call.Multiple() && len(log.rows) > 0 && !log.ended.IsZero() && !in.Now.Before(log.ended)
}

func endedAgo(t, now time.Time) string {
	if d := now.Sub(t); d >= time.Minute {
		return itoa(int(d/time.Minute)) + "m ago"
	}
	return itoa(int(now.Sub(t)/time.Second)) + "s ago"
}

func meetingReviewKey(in Input) (Key, bool) {
	log, ok := lastMeeting(in)
	if !ok {
		return Key{}, false
	}
	k := hubKey("consolemeeting", "clock-counter-clockwise", "Review", endedAgo(log.ended, in.Now), face.Quiet)
	k.Tap.ID = "review:" + log.id
	k.Ident = "meeting:" + k.Tap.ID
	return k, true
}

func (log meetingLog) copyKey(format, icon, name, state string) Key {
	id := log.id + "/" + format
	text := log.reviewText(format)
	if text == "" {
		return flatKey(icon, name, "None marked", face.Quiet, "meeting:review:empty:"+format)
	}
	return Key{Ident: "meeting:recap:" + id,
		Face: face.Key{Kind: face.Tile, Icon: icon, Name: name, State: state, Lane: face.Quiet},
		Tap:  &Action{Kind: "copy", ID: id, Text: text, Label: "copy " + name}}
}

// The selected marker stays centered. Adjacent markers give the next press
// context. A new call or an expired recap returns to the live controls.
func meetingReviewPage(in Input) ([N]Key, bool) {
	var keys [N]Key
	if !strings.HasPrefix(in.View.ID, "review:") {
		return keys, false
	}
	log, ok := lastMeeting(in)
	if !ok || in.View.ID != "review:"+log.id {
		return keys, false
	}
	n := len(log.rows)
	pos := min(max(in.View.Page, 0), n-1)
	decisions := 0
	for _, mark := range log.rows {
		if mark.kind == "Decision" {
			decisions++
		}
	}
	keys[0] = backKey()
	keys[1] = titleKey("Review", endedAgo(log.ended, in.Now))
	keys[2] = log.copyKey("all", "copy", "Copy all", "Markdown")
	keys[3] = log.copyKey("claude", "agent-claude", "Claude", "Copy prompt")
	keys[4] = log.copyKey("codex", "agent-codex", "Codex", "Copy prompt")
	keys[5] = log.copyKey("Decision", "check-circle", "Decisions", "Copy "+itoa(decisions))
	keys[6] = log.copyKey("Action", "list-checks", "Actions", "Copy "+itoa(n-decisions))
	keys[7] = titleKey("Timeline", fmt.Sprintf("%d of %d", pos+1, n))
	keys[8] = flatKey("copy", "Tap a mark", "Copy one", face.Quiet, "review:hint")
	left := time.Hour - in.Now.Sub(log.ended)
	keys[9] = flatKey("hourglass-medium", "Expires", itoa(int((left+time.Minute-1)/time.Minute))+"m left", face.Quiet, "review:expires")
	keys[10] = reviewStep("Earlier", "caret-double-left", pos-1, n)
	keys[14] = reviewStep("Later", "caret-double-right", pos+1, n)
	for j := -1; j <= 1; j++ {
		i := pos + j
		switch {
		case i < 0:
			keys[12+j] = flatKey("clock-counter-clockwise", "Start", "00:00:00", face.Quiet, "review:start")
		case i >= n:
			seconds := int(log.ended.Sub(log.since) / time.Second)
			keys[12+j] = flatKey("clock-counter-clockwise", "End", markStamp(seconds), face.Quiet, "review:end")
		default:
			mark := log.rows[i]
			icon := "check-circle"
			if mark.kind == "Action" {
				icon = "list-checks"
			}
			k := log.copyKey("mark-"+itoa(i), icon, mark.kind, markStamp(mark.seconds))
			if j == 0 {
				k.Face.Lane = face.Work
			}
			keys[12+j] = k
		}
	}
	return keys, true
}

func reviewStep(label, icon string, to, n int) Key {
	id := "review:step:" + label
	if to < 0 || to >= n {
		return flatKey(icon, label, "No more", face.Quiet, id)
	}
	return Key{Ident: id, Face: face.Key{Kind: face.Tile, Icon: icon, Name: label, State: fmt.Sprintf("%d of %d", to+1, n), Lane: face.Quiet},
		Tap: &Action{Kind: "page", Page: to, Label: label + " marker"}}
}
