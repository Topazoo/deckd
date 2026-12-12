package model

import (
	"testing"
	"time"
)

// A session waits at its prompt when Claude Code says idle, or says shell after its turn with only background shells
// running: not while a turn is open, a bang typed into it still runs, or one ended a moment ago.
func TestAtPrompt(t *testing.T) {
	at := func(s string) time.Time {
		tm, err := time.Parse(time.RFC3339Nano, s)
		if err != nil {
			t.Fatal(err)
		}
		return tm
	}
	s := New("aa01")
	s.Feed([]byte(`{"type":"user","timestamp":"2026-12-11T10:00:00Z","message":{"role":"user","content":"start the dev server in the background"}}`))
	if !s.AtPrompt("idle", at("2026-12-11T10:00:01Z")) {
		t.Error("idle is at the prompt")
	}
	if s.AtPrompt("shell", at("2026-12-11T10:00:01Z")) || s.AtPrompt("busy", at("2026-12-11T10:00:01Z")) {
		t.Error("a turn is open: not at the prompt")
	}
	s.Feed([]byte(`{"type":"assistant","timestamp":"2026-12-11T10:00:09Z","message":{"role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"Started it in the background."}]}}`))
	now := at("2026-12-11T12:00:00Z")
	if s.Turn != nil {
		t.Fatalf("the turn did not end: %+v", s.Turn)
	}
	if !s.AtPrompt("shell", now) {
		t.Error("shell after the turn, background shells only: at the prompt")
	}
	for _, st := range []string{"busy", "waiting", ""} {
		if s.AtPrompt(st, now) {
			t.Errorf("%q: at the prompt", st)
		}
	}

	// A bang runs from its <bash-input> line to its <bash-stdout> line, and Claude takes the output a moment later.
	s.Feed([]byte(`{"type":"user","timestamp":"2026-12-11T12:00:00Z","message":{"role":"user","content":"<bash-input>npm test</bash-input>"}}`))
	if !s.BangRunning() || s.AtPrompt("shell", at("2026-12-11T12:00:30Z")) {
		t.Errorf("bang running: %v, at the prompt %v", s.BangRunning(), s.AtPrompt("shell", at("2026-12-11T12:00:30Z")))
	}
	s.Feed([]byte(`{"type":"user","timestamp":"2026-12-11T12:01:00Z","message":{"role":"user","content":"<bash-stdout>ok</bash-stdout><bash-stderr></bash-stderr>"}}`))
	if s.BangRunning() {
		t.Error("the bang printed: not running")
	}
	if s.AtPrompt("shell", at("2026-12-11T12:01:02Z")) {
		t.Error("2 s after a bang's output: Claude may be taking it, not at the prompt")
	}
	if !s.AtPrompt("shell", at("2026-12-11T12:01:06Z")) {
		t.Error("6 s after a bang's output, background shells only: at the prompt")
	}
	// A bang that prints only to stderr ends too.
	s.Feed([]byte(`{"type":"user","timestamp":"2026-12-11T12:05:00Z","message":{"role":"user","content":"<bash-input>false</bash-input>"}}`))
	s.Feed([]byte(`{"type":"user","timestamp":"2026-12-11T12:05:01Z","message":{"role":"user","content":"<bash-stderr>exit 1</bash-stderr>"}}`))
	if s.BangRunning() || !s.AtPrompt("idle", at("2026-12-11T12:05:01Z")) {
		t.Errorf("stderr only: running %v", s.BangRunning())
	}
}
