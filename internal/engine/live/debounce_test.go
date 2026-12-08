package live

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/engine/model"
)

var d0 = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

func dts(d time.Duration) string { return d0.Add(d).Format("2006-01-02T15:04:05.000Z") }

func rec(t *testing.T, m map[string]any) []byte {
	t.Helper()
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func hisPrompt(d time.Duration) map[string]any {
	return map[string]any{"type": "user", "timestamp": dts(d), "turnOrigin": "human", "message": map[string]any{"role": "user", "content": "go on"}}
}

func taskReport(d time.Duration) map[string]any {
	return map[string]any{"type": "user", "timestamp": dts(d), "turnOrigin": "task_notification",
		"message": map[string]any{"role": "user", "content": "<task-notification><status>completed</status></task-notification>"}}
}

func lastReply(d time.Duration, text string) map[string]any {
	return map[string]any{"type": "assistant", "timestamp": dts(d), "message": map[string]any{"model": "claude-test", "stop_reason": "end_turn",
		"content": []any{map[string]any{"type": "text", "text": text}}}}
}

func viewAt(t *testing.T, r *Replay, status string, d time.Duration) SessionSnap {
	t.Helper()
	s, ok := r.View("s1", &Agent{Status: status}, d0.Add(d))
	if !ok {
		t.Fatal("no session")
	}
	return s
}

func TestTurnLaneLightsOnlyAfterTheTurnStayedFinished(t *testing.T) {
	r := NewReplay(20 * time.Second)
	r.Feed("s1", rec(t, hisPrompt(0)))
	r.Feed("s1", rec(t, lastReply(time.Minute, "Done.")))
	if s := viewAt(t, r, "idle", time.Minute+5*time.Second); s.Lane != model.LaneWork || s.State != "WORKING" {
		t.Errorf("5 s after the end: %s %s, want WORKING (held)", s.Lane, s.State)
	}
	if s := viewAt(t, r, "idle", time.Minute+21*time.Second); s.Lane != model.LaneTurn || s.State != "YOUR TURN" {
		t.Errorf("21 s after the end: %s %s, want YOUR TURN", s.Lane, s.State)
	}
}

func TestDecideLaneNeverWaits(t *testing.T) {
	r := NewReplay(20 * time.Second)
	r.Feed("s1", rec(t, hisPrompt(0)))
	r.Feed("s1", rec(t, lastReply(time.Minute, "Ready:\n\n! gh pr merge 12 --repo acme/app --squash")))
	if s := viewAt(t, r, "idle", time.Minute+time.Second); s.Lane != model.LaneDecide || s.State != "MERGE" {
		t.Errorf("1 s after the end: %s %s, want MERGE at once", s.Lane, s.State)
	}
	if s := viewAt(t, r, "waiting", time.Minute+2*time.Second); s.State != "APPROVE?" {
		t.Errorf("a permission prompt: %s, want APPROVE? at once", s.State)
	}
}

func TestASessionThatCarriesOnWithinTheDebounceNeverLights(t *testing.T) {
	r := NewReplay(20 * time.Second)
	r.Feed("s1", rec(t, hisPrompt(0)))
	r.Feed("s1", rec(t, lastReply(time.Minute, "Started the build in the background.")))
	for _, step := range []struct {
		d      time.Duration
		status string
		feed   map[string]any
	}{
		{time.Minute + 2*time.Second, "idle", nil},
		{time.Minute + 8*time.Second, "busy", taskReport(time.Minute + 8*time.Second)},
		{time.Minute + 30*time.Second, "busy", nil},
		{time.Minute + 40*time.Second, "idle", lastReply(time.Minute+40*time.Second, "The build is green.")},
		{time.Minute + 90*time.Second, "idle", nil},
	} {
		if step.feed != nil {
			r.Feed("s1", rec(t, step.feed))
		}
		if s := viewAt(t, r, step.status, step.d); model.NeedsYou(s.Lane) {
			t.Errorf("at %v: %s %s lit; the session carried on by itself", step.d, s.Lane, s.State)
		}
	}
}

func TestNegativeDebounceLightsAtOnce(t *testing.T) {
	r := NewReplay(-1)
	r.Feed("s1", rec(t, hisPrompt(0)))
	r.Feed("s1", rec(t, lastReply(time.Minute, "Done.")))
	if s := viewAt(t, r, "idle", time.Minute); s.State != "YOUR TURN" {
		t.Errorf("at the end: %s, want YOUR TURN at once", s.State)
	}
}
