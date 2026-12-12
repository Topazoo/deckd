package model

import (
	"fmt"
	"time"

	"github.com/topazoo/deckd/internal/engine/ask"
)

// Lanes: what a session asks of you, in the order the deck ranks them.
const (
	LaneDecide = "decide" // a question, a plan, a permission prompt or an offered command
	LaneStall  = "stall"  // stopped by a usage limit or an API error
	LaneTurn   = "turn"   // finished and waiting for your next prompt
	LaneWork   = "work"   // working
	LaneQuiet  = "quiet"  // nothing asked
)

// QuietAfter is how long a finished turn counts as waiting before it goes quiet.
const QuietAfter = 180 * time.Minute

// View is the deck's reading of a session at one moment.
type View struct {
	Lane, State string
	Since       time.Time // when the state began; zero when unknown
	Background  bool      // Claude Code says busy but no turn is open (a background task)
}

// Busy reports whether a live status from Claude Code's session registry means the session is working.
func Busy(status string) bool { return status == "busy" || status == "shell" }

// bangSettle is how long after a bang's output a session still counts as busy: Claude Code hands the output to
// Claude, and its status can show that turn a moment after the transcript shows the output.
const bangSettle = 5 * time.Second

// BangRunning reports whether a bang typed in the session has not printed its output yet. Claude Code writes a bang's
// <bash-input> line as the command starts and its <bash-stdout> line as it ends: 1,145 of 1,160 bangs in 87
// transcripts (2026-11-20 to 12-11) were two lines, a median 5 s apart.
func (s *Session) BangRunning() bool { return s.LastBang != nil && s.LastBang.At.After(s.BangDoneAt) }

// AtPrompt reports whether the session waits at its prompt, where keys typed into its tab go in as a person's would:
// Claude Code says idle; or it says shell with no turn open, no bang still running and none that ended within
// bangSettle. Claude Code says shell for as long as background shells run after a turn ends, and its prompt takes
// keys then as it does when idle (2026-12-11: two sessions said shell with background Bash tasks still running, one
// for 46 hours after its last turn).
func (s *Session) AtPrompt(status string, now time.Time) bool {
	switch status {
	case "idle":
		return true
	case "shell":
		return s.Turn == nil && !s.BangRunning() && now.Sub(s.BangDoneAt) >= bangSettle
	}
	return false
}

// FinalAsks reports whether the last reply asks you something, by the deck's ask rules (package ask): its last
// paragraph, or a direct question in one of the two paragraphs above it (ask.AskAtEnd).
func (s *Session) FinalAsks() bool { return ask.AskAtEnd(s.LastText) != nil }

// View combines Claude Code's live status (busy, idle, shell, waiting; "" when unknown) with the transcript state.
//
// The light policy: a session asks for you (lanes decide, stall and turn) only for an exact wait (a permission
// prompt, a question, a plan), an offered command, a usage limit, an API error, the end of a turn you started, or the
// end of a turn someone else started (a peer, a task report, a /loop fire, auto-continue) whose last reply asks you
// something, or Claude's answer to the report that finishes background work your turn started. A question stays open through later turns you did not start, until your prompt, a bang or a local slash
// command (Session.Asked). Any other finished turn shows UPDATED in the quiet lane. A bang or a local slash command
// you run after a turn ends answers it. An API error shows for any turn, API ERROR or LOG IN for an expired sign-in,
// until Claude's next real output, your prompt or anything you run after it. A usage limit holds through task reports
// and /loop fires that run into it again, and ends with Claude's next real output or your prompt; past its reset time
// it shows RESUME until then. The deck holds the turn lane back for a few seconds after a turn ends
// (live.Config.TurnDebounce); View does not.
func (s *Session) View(status string, now time.Time) View {
	busy := Busy(status)
	v := View{Since: s.EndedAt, Background: busy && s.Turn == nil}
	switch {
	case status == "waiting" && s.Question == nil:
		v.Lane, v.State, v.Since = LaneDecide, "APPROVE?", s.LastTextAt
	case s.Question != nil:
		v.Lane, v.State, v.Since = LaneDecide, "ANSWER?", s.Question.At
		if s.Question.Tool == "ExitPlanMode" {
			v.State = "PLAN OK?"
		}
	case s.Limit != nil && (s.Limit.ResetsAt.IsZero() || now.Before(s.Limit.ResetsAt)):
		// Held through task reports and /loop fires that start a turn and run into the limit again.
		v.Lane, v.State, v.Since = LaneStall, "LIMIT", s.Limit.At
	case s.Limit != nil && !busy:
		// Past the reset, until Claude's next real output or your prompt.
		v.Lane, v.State, v.Since = LaneTurn, "RESUME", s.Limit.ResetsAt
	case busy && s.Turn != nil:
		v.Lane, v.State, v.Since = LaneWork, "WORKING", s.Turn.StartedAt
		if s.Todo != nil && s.Todo.Total > 0 {
			v.State = fmt.Sprintf("STEP %d/%d", min(s.Todo.Done+1, s.Todo.Total), s.Todo.Total)
		}
	case s.Error != nil && !busy:
		// Whoever started the turn, and until Claude's next real output or something you do after it: a /loop turn
		// that could not reach the API sat grey for 12 hours, and a 401 just after a bang showed IDLE (audit
		// 2026-12-08). It comes before Answered, which a bang before the error would otherwise win.
		v.Lane, v.State, v.Since = LaneStall, "API ERROR", s.Error.At
		if s.Error.Kind == "authentication_failed" {
			v.State = "LOG IN"
		}
	case s.Answered():
		v.Lane, v.State, v.Since = LaneQuiet, "IDLE", s.AnsweredAt
	case len(s.Offers) > 0 && s.EndReason == "done":
		v.Lane, v.State = LaneDecide, s.Offers[0].Verb
		if len(s.Offers) > 1 {
			v.State += fmt.Sprintf(" +%d", len(s.Offers)-1)
		}
	case s.EndReason == "done" && (s.LastOrigin == Person || s.reports || s.FinalAsks() || s.Asked != nil):
		end := s.EndedAt
		if s.Asked != nil && s.LastOrigin != Person && !s.FinalAsks() {
			// An earlier question still open after a turn you did not start: it has waited since it was asked.
			end, v.Since = s.AskedAt, s.AskedAt
		}
		if end.IsZero() {
			end = now
		}
		if now.Sub(end) > QuietAfter {
			v.Lane, v.State = LaneQuiet, "QUIET"
		} else {
			v.Lane, v.State = LaneTurn, "YOUR TURN"
		}
	case busy:
		v.Lane, v.State = LaneWork, "BACKGROUND"
	case s.EndReason == "done":
		v.Lane, v.State = LaneQuiet, "UPDATED"
	default:
		v.Lane, v.State = LaneQuiet, "IDLE"
	}
	return v
}

// NeedsYou reports whether a lane asks something of you.
func NeedsYou(lane string) bool { return lane == LaneDecide || lane == LaneStall || lane == LaneTurn }
