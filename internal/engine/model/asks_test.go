package model

import (
	"testing"
	"time"
)

// A question you have not answered stays lit when the chat moves on without you. A task report, a peer or a /loop
// fire that ends with news used to turn the key grey, and 65 of 107 asking turns went dark before he acted (audit
// 2026-12-08). It holds until your prompt, a bang or a local slash command.
func TestAQuestionStaysLitUntilYouAnswer(t *testing.T) {
	now := t0.Add(30 * time.Minute)
	asked := []map[string]any{prompt(0, "check the runner"), reply(time.Minute, "The runner group is missing.\n\nShould I ask the platform team to add it?")}
	for _, c := range []struct {
		name string
		then []map[string]any
	}{
		{"a task report", []map[string]any{report(2 * time.Minute), reply(3*time.Minute, "The build finished.")}},
		{"a peer", []map[string]any{input(2*time.Minute, "peer", true, "fyi"), reply(3*time.Minute, "Thanks, noted.")}},
		{"a /loop fire", []map[string]any{fire(2 * time.Minute), input(2*time.Minute+time.Second, "scheduled", true, "/babysit"), reply(3*time.Minute, "Nothing new.")}},
	} {
		s := New("x")
		feedAll(t, s, asked...)
		feedAll(t, s, c.then...)
		v := s.View("idle", now)
		if v.Lane != LaneTurn || v.State != "YOUR TURN" || s.Asked == nil || !v.Since.Equal(t0.Add(time.Minute)) {
			t.Errorf("%s: %s %s since %v, asked %+v; want YOUR TURN since the question", c.name, v.Lane, v.State, v.Since, s.Asked)
		}
	}
	for _, c := range []struct {
		name  string
		then  []map[string]any
		state string
	}{
		{"your prompt", []map[string]any{prompt(4*time.Minute, "yes, ask them"), reply(5*time.Minute, "Asked."), report(6 * time.Minute), reply(7*time.Minute, "The build finished.")}, "UPDATED"},
		{"a bang", []map[string]any{bang(4*time.Minute, "gh api user"), bangOutput(4*time.Minute + time.Second)}, "IDLE"},
		{"a slash command", []map[string]any{localSlash(4 * time.Minute)}, "IDLE"},
	} {
		s := New("x")
		feedAll(t, s, asked...)
		feedAll(t, s, report(2*time.Minute), reply(3*time.Minute, "The build finished."))
		feedAll(t, s, c.then...)
		if v := s.View("idle", now); v.State != c.state || s.Asked != nil {
			t.Errorf("after %s: %s, asked %+v; want %s and the question closed", c.name, v.State, s.Asked, c.state)
		}
	}
}

// authError is an expired sign-in, as Claude Code writes it.
func authError(d time.Duration) map[string]any {
	return map[string]any{"type": "assistant", "timestamp": at(d), "isApiErrorMessage": true, "error": "authentication_failed",
		"message": map[string]any{"model": "<synthetic>", "content": []any{map[string]any{"type": "text", "text": "Please run /login · API Error: 401 OAuth access token has expired."}}}}
}

// A chat stopped by an API error shows it whoever started the turn, and for as long as it stays stopped. A /loop turn
// that hit "Can't reach the API server" sat grey for 12 hours, and a 401 just after a bang showed IDLE for 66 minutes
// (audit 2026-12-08). An expired sign-in says LOG IN. Anything you run after the error (a /login, a bang) closes it.
func TestAnAPIErrorShowsUntilYouSeeIt(t *testing.T) {
	late := t0.Add(13 * time.Hour)
	s := New("x")
	feedAll(t, s, fire(0), input(time.Second, "scheduled", true, "/babysit"), apiError(time.Minute))
	if v := s.View("idle", late); v.Lane != LaneStall || v.State != "API ERROR" {
		t.Errorf("a /loop turn's error 13 h on: %s %s, want API ERROR", v.Lane, v.State)
	}
	s = New("x")
	feedAll(t, s, prompt(0, "ship it"), reply(time.Minute, "Ready:\n\n! gh pr merge 12 --repo acme/app --squash"),
		bang(2*time.Minute, "gh pr merge 12 --repo acme/app --squash"), bangOutput(2*time.Minute+time.Second), authError(3*time.Minute))
	if v := s.View("idle", late); v.Lane != LaneStall || v.State != "LOG IN" {
		t.Errorf("a 401 after a bang: %s %s, want LOG IN", v.Lane, v.State)
	}
	feedAll(t, s, localSlash(4*time.Minute))
	if v := s.View("idle", late); v.State == "LOG IN" || v.Lane == LaneStall {
		t.Errorf("after /login: %s %s, want the error closed", v.Lane, v.State)
	}
}
