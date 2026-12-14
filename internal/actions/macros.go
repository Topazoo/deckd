package actions

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/topazoo/deckd/internal/layout"
)

func init() {
	Register("macro", Handler{Effect: Do, Run: runMacro})
	Register("macroMinutes", Handler{Effect: Look, Run: cycleFocus})
}

// The action goroutine never holds the state mutex across a launch or a copy.
// Only one multi-step sequence may own the clipboard and foreground at a time.
type macroRuntime struct {
	busy  atomic.Bool
	mu    sync.Mutex
	state layout.MacroState
}

func (e *Env) MacroState() layout.MacroState {
	m := &e.macros
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.state
	if s.Minutes == 0 {
		s.Minutes = 25
	}
	if !s.Until.IsZero() && !e.now().Before(s.Until) {
		s.Until = time.Time{}
		s.FocusRef = ""
		s.Last, s.Result, s.Failed = "Focus", "Time up", false
		m.state = s
	}
	return s
}

func cycleFocus(_ context.Context, e *Env, _ layout.Action) Result {
	if e.Cfg == nil || !e.Cfg.Console {
		return Result{Word: "OFF"}
	}
	m := &e.macros
	if !m.busy.CompareAndSwap(false, true) {
		return Result{Word: "BUSY"}
	}
	defer m.busy.Store(false)
	s := e.MacroState()
	if !s.Until.IsZero() {
		return Result{Word: "IN FOCUS"}
	}
	s.Minutes = map[int]int{25: 45, 45: 60, 60: 15, 15: 25}[s.Minutes]
	m.mu.Lock()
	m.state = s
	m.mu.Unlock()
	return Result{OK: true, Word: fmt.Sprintf("%d MIN", s.Minutes)}
}

func runMacro(ctx context.Context, e *Env, a layout.Action) (result Result) {
	if e.Cfg == nil || !e.Cfg.Console || e.MacroInputs == nil {
		return Result{Word: "NO DATA"}
	}
	m := &e.macros
	if !m.busy.CompareAndSwap(false, true) {
		return Result{Word: "BUSY"}
	}
	defer m.busy.Store(false)
	defer func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.state.Last, m.state.Result, m.state.Failed = a.Label, result.Word, !result.OK
	}()
	current := func() (layout.MacroTarget, bool) {
		in := layout.Input{Cfg: e.Cfg, Now: e.now(), Ext: e.MacroInputs()}
		if e.Apps != nil {
			in.Apps = e.Apps.State()
		}
		return layout.ResolveMacro(in, a.Want, a.ID)
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	target, ok := current()
	if !ok || ctx.Err() != nil {
		return Result{Word: "CHANGED"}
	}
	if e.DryRun {
		return Result{OK: true, Word: "DRY RUN"}
	}
	switch a.Want {
	case "stop":
		m.mu.Lock()
		m.state.Until = time.Time{}
		m.state.FocusRef = ""
		m.mu.Unlock()
		return Result{OK: true, Word: "STOPPED"}
	case "prep":
		return prepMeeting(ctx, e, target.Notes)
	}
	// Derive all arguments from the live, validated target. Neither raw action
	// text nor browser query strings are used as prompts or receipt metadata.
	var clip string
	dest := target.PR.URL()
	switch a.Want {
	case "ci":
		clip = "Diagnose failing checks for " + dest + ". Verify the current head and identify the earliest failing step. Explain the smallest fix and a test. Leave reruns and changes for my approval."
		dest += "/checks"
	case "review":
		clip = "Review " + dest + " at its current head. Check behavior changes, edge cases and tests. Give file and line references for findings. Leave the review here without posting it."
		dest += "/files"
	case "resume":
		clip = fmt.Sprintf("Resume work on %s. Last observed CI — %s. Confirm the current status and outline the next step.", dest, displayChecks(target.PR.Checks))
	case "focus":
		clip = fmt.Sprintf("Plan a %d-minute work block for %s. Check the current diff and CI, pick one concrete outcome, and include a way to verify it.", target.Minutes, dest)
	case "docker":
		clip = target.Container.LogsCommand()
	default:
		return Result{Word: "UNKNOWN"}
	}
	if r := copyText(ctx, e, layout.Action{Text: clip}); !r.OK {
		return Result{Word: "COPY FAILED"}
	}
	if _, ok := current(); !ok || ctx.Err() != nil {
		return Result{Word: "COPIED ONLY", Lines: []string{"COPIED", "TARGET CHANGED"}}
	}
	var opened Result
	switch a.Want {
	case "docker":
		opened = openDocker(ctx, e, layout.Action{})
	case "resume":
		opened = focusTab(ctx, e, layout.Action{ID: target.Tab.Ref(), TabURL: target.Tab.URL})
	default:
		opened = openURL(ctx, e, layout.Action{URL: dest})
	}
	if !opened.OK {
		return Result{Word: "COPIED ONLY", Lines: []string{"COPIED", "OPEN FAILED"}}
	}
	if a.Want == "focus" {
		m.mu.Lock()
		m.state.Until = e.now().Round(0).Add(time.Duration(target.Minutes) * time.Minute)
		m.state.FocusRef = target.FocusRef()
		m.mu.Unlock()
		return Result{OK: true, Word: "TIMER ON"}
	}
	return Result{OK: true, Word: "COPY + OPEN"}
}
func displayChecks(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}

func prepMeeting(ctx context.Context, e *Env, notes string) Result {
	if r := openMeetingApp(ctx, e, layout.Action{Text: "calendar"}); !r.OK {
		return Result{Word: "NO CALENDAR"}
	}
	if ctx.Err() != nil {
		return Result{Word: "CAL ONLY"}
	}
	var second Result
	if notes == "Granola" {
		second = granolaFront(ctx, e, layout.Action{})
	} else {
		second = openMeetingApp(ctx, e, layout.Action{Text: "notes"})
	}
	if !second.OK {
		return Result{Word: "CAL ONLY", Lines: []string{"CALENDAR ONLY", "NO " + notes}}
	}
	if e.Apps != nil {
		e.Apps.Refresh("call", "mic", "granola")
	}
	return Result{OK: true, Word: "APPS SENT"}
}
