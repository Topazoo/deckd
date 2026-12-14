package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/topazoo/deckd/internal/easel"
)

// The client sends a prompt envelope to this hook. Only a one-way short
// session tag is used. No user text goes to the plugin or the hook response.
// Failure, a locked screen or a missing deck must never delay or block chat.
func easelHint(path, source string, in io.Reader, out io.Writer) {
	if !easel.SourceOK(source) {
		return
	}
	var input struct {
		Session string `json:"session_id"`
		Event   string `json:"hook_event_name"`
	}
	if json.NewDecoder(io.LimitReader(in, 4<<20)).Decode(&input) != nil || input.Event != "UserPromptSubmit" {
		return
	}
	id := ""
	if input.Session != "" {
		h := sha256.Sum256([]byte(source + "\x00" + input.Session))
		id = fmt.Sprintf("chat-%x", h[:6])
	}
	answer := make(chan easel.Response, 1)
	go func() { answer <- sendOne(path, easel.Request{Op: "status", Source: source, ID: id}) }()
	var s easel.Response
	select {
	case s = <-answer:
	case <-time.After(300 * time.Millisecond):
		return
	}
	if !s.OK || !s.Ready {
		return
	}
	var b bytes.Buffer
	fmt.Fprint(&b, "Local Stream Deck ready. ")
	if id != "" {
		fmt.Fprintf(&b, "Use board %s. ", id)
	}
	if s.Revision > 0 {
		fmt.Fprintf(&b, "Revision %d. ", s.Revision)
	}
	if s.Mode == "manual" {
		fmt.Fprint(&b, "Manual mode queues drawings. ")
	}
	if s.Reason == easel.MeetingPriority {
		fmt.Fprint(&b, "Call controls have priority. Drawings update in the library only. Do not claim they are on screen or retry to show them. ")
	}
	if s.Reason == "board dismissed" {
		fmt.Fprint(&b, "The user dismissed this drawing. Do not try to reopen it. ")
	}
	if s.Visible && len(s.Selection) > 0 {
		fmt.Fprint(&b, "A branch is open. Check deck_status for the selected path. ")
	}
	// Name the actual tool so clients with deferred tool discovery can
	// resolve it without guessing. Never inspect the user's prompt here.
	draw := "deck_draw"
	if source == "Claude" {
		draw = "mcp__deck_easel__deck_draw"
	}
	fmt.Fprintf(&b, "Before answering, if the work OR your answer has ordered steps, call %s now with kind=plan. This includes short advice about what comes next. Mark completed steps done and the current step active. ", draw)
	fmt.Fprint(&b, "Draw other useful visuals early too (flow for branches, orbit for dependencies, compare or trend for evidence). Give a stable purpose. At milestones use deck_patch or redraw the same ID. Skip trivial facts, duplicates, sensitive data and private reasoning. Respect dismissal. Answer in chat too.")
	_ = json.NewEncoder(out).Encode(map[string]any{"hookSpecificOutput": map[string]string{"hookEventName": "UserPromptSubmit", "additionalContext": b.String()}})
}
