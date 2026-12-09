package model

import (
	"testing"
	"time"
)

// bgShell is a tool call that starts a shell in the background, and its result as Claude Code writes it.
func bgShell(d time.Duration, use, id string) []map[string]any {
	return []map[string]any{
		{"type": "assistant", "timestamp": at(d), "message": map[string]any{"model": "claude-test", "stop_reason": "tool_use",
			"content": []any{map[string]any{"type": "tool_use", "id": use, "name": "Bash", "input": map[string]any{"command": "make release", "run_in_background": true}}}}},
		{"type": "user", "timestamp": at(d + time.Second), "toolUseResult": map[string]any{"backgroundTaskId": id, "stdout": "", "stderr": ""},
			"message": map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": use,
				"content": "Command running in background with ID: " + id + ". Output is being written to: /tmp/x"}}}},
	}
}

// bgAgent is a tool call that starts an agent in the background, and its result.
func bgAgent(d time.Duration, use, id string) []map[string]any {
	return []map[string]any{
		{"type": "assistant", "timestamp": at(d), "message": map[string]any{"model": "claude-test", "stop_reason": "tool_use",
			"content": []any{map[string]any{"type": "tool_use", "id": use, "name": "Agent", "input": map[string]any{"prompt": "check it", "run_in_background": true}}}}},
		{"type": "user", "timestamp": at(d + time.Second), "toolUseResult": map[string]any{"isAsync": true, "status": "async_launched", "agentId": id},
			"message": map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": use,
				"content": "Async agent launched successfully.\nagentId: " + id}}}},
	}
}

// reportOf is a task report on one task, delivered while the chat waits (it starts a turn).
func reportOf(d time.Duration, id string) map[string]any {
	return map[string]any{"type": "user", "timestamp": at(d), "turnOrigin": "task_notification", "origin": map[string]any{"kind": "task-notification"},
		"message": map[string]any{"role": "user", "content": "<task-notification>\n<task-id>" + id + "</task-id>\n<status>completed</status>\n</task-notification>"}}
}

// queuedReport is a task report delivered into a running turn.
func queuedReport(d time.Duration, id string) map[string]any {
	return map[string]any{"type": "attachment", "timestamp": at(d), "attachment": map[string]any{"type": "queued_command",
		"prompt": "<task-notification>\n<task-id>" + id + "</task-id>\n<status>completed</status>\n</task-notification>", "origin": map[string]any{"kind": "task-notification"}}}
}

// taskStatus is Claude Code's note of a background task's state inside a running turn.
func taskStatus(d time.Duration, id, status string) map[string]any {
	return map[string]any{"type": "attachment", "timestamp": at(d), "attachment": map[string]any{"type": "task_status", "taskId": id, "status": status}}
}

func joinRecs(parts ...[]map[string]any) []map[string]any {
	var out []map[string]any
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// A turn of yours that ends on background work it started stays YOUR TURN: in 7 days of real chats he acted before
// the work's report on 175 of 336 such turn ends, so holding the light back would hide more than it saves. When the
// report comes and Claude's answer to it ends, that is your turn's real end, and it lights YOUR TURN again: he acted
// next on 58 of 90 of those (median 6.3 minutes later), and the deck showed every one of them grey UPDATED.
func TestTheAnswerToYourTurnsBackgroundWorkLights(t *testing.T) {
	s := New("x")
	feedAll(t, s, joinRecs([]map[string]any{prompt(0, "cut the release")}, bgShell(30*time.Second, "tu1", "bx1"),
		[]map[string]any{reply(time.Minute, "The release build is running in the background. I'll report when it finishes.")})...)
	if v := s.View("idle", t0.Add(3*time.Minute)); v.Lane != LaneTurn || v.State != "YOUR TURN" {
		t.Fatalf("your turn ended: %s %s; want YOUR TURN", v.Lane, v.State)
	}
	feedAll(t, s, reportOf(10*time.Minute, "bx1"), reply(11*time.Minute, "The release build passed. v1.4.0 is tagged."))
	if v := s.View("idle", t0.Add(12*time.Minute)); v.Lane != LaneTurn || v.State != "YOUR TURN" {
		t.Fatalf("the answer to its report: %s %s; want YOUR TURN", v.Lane, v.State)
	}
	feedAll(t, s, report(20*time.Minute), reply(21*time.Minute, "An old check finished."))
	if v := s.View("idle", t0.Add(22*time.Minute)); v.State != "UPDATED" {
		t.Fatalf("a later report on nothing you are waiting for: %s %s; want UPDATED", v.Lane, v.State)
	}
}

// With two agents out, the answer to the first report is news; the answer to the last one ends your turn.
func TestTheLastReportEndsYourTurn(t *testing.T) {
	s := New("x")
	feedAll(t, s, joinRecs([]map[string]any{prompt(0, "review both PRs")}, bgAgent(10*time.Second, "tu1", "a1"), bgAgent(12*time.Second, "tu2", "a2"),
		[]map[string]any{reply(time.Minute, "Both reviews are running. I'll report when they finish.")})...)
	feedAll(t, s, reportOf(5*time.Minute, "a1"), reply(6*time.Minute, "The first review is in: two nits. Waiting on the second."))
	if v := s.View("idle", t0.Add(7*time.Minute)); v.State != "UPDATED" {
		t.Fatalf("one of two reported: %s %s; want UPDATED", v.Lane, v.State)
	}
	feedAll(t, s, reportOf(8*time.Minute, "a2"), reply(9*time.Minute, "Both reviews are in. Two nits in total, both fixed."))
	if v := s.View("idle", t0.Add(10*time.Minute)); v.Lane != LaneTurn || v.State != "YOUR TURN" {
		t.Fatalf("both reported: %s %s; want YOUR TURN", v.Lane, v.State)
	}
}

// Work that reported inside your turn, by a report delivered into it or a finished status, leaves nothing to wait
// for; and once you prompt again, a report on the earlier turn's work is news, not your turn.
func TestOnlyOpenWorkOfYourLastTurnCounts(t *testing.T) {
	for _, c := range []struct {
		name string
		recs []map[string]any
	}{
		{"a report delivered into the turn", joinRecs([]map[string]any{prompt(0, "run the tests")}, bgShell(10*time.Second, "tu1", "bx1"),
			[]map[string]any{queuedReport(40*time.Second, "bx1"), reply(time.Minute, "All 212 tests pass.")})},
		{"a finished status inside the turn", joinRecs([]map[string]any{prompt(0, "run the tests")}, bgAgent(10*time.Second, "tu1", "bx1"),
			[]map[string]any{taskStatus(40*time.Second, "bx1", "completed"), reply(time.Minute, "The review found nothing.")})},
		{"a prompt since", joinRecs([]map[string]any{prompt(0, "start the build")}, bgShell(10*time.Second, "tu1", "bx1"),
			[]map[string]any{reply(20*time.Second, "It is running."), prompt(time.Minute, "fix the header"), reply(2*time.Minute, "The header is fixed.")})},
	} {
		s := New("x")
		feedAll(t, s, c.recs...)
		feedAll(t, s, reportOf(5*time.Minute, "bx1"), reply(6*time.Minute, "It finished."))
		if v := s.View("idle", t0.Add(7*time.Minute)); v.State != "UPDATED" {
			t.Errorf("%s: %s %s; want UPDATED", c.name, v.Lane, v.State)
		}
	}
}

// A report without a final status (a monitor's event) does not end the work it names.
func TestAnEventIsNotTheEnd(t *testing.T) {
	s := New("x")
	feedAll(t, s, joinRecs([]map[string]any{prompt(0, "cut the release")}, bgShell(30*time.Second, "tu1", "bx1"),
		[]map[string]any{reply(time.Minute, "The release build is running.")})...)
	feedAll(t, s, map[string]any{"type": "user", "timestamp": at(5 * time.Minute), "turnOrigin": "task_notification", "origin": map[string]any{"kind": "task-notification"},
		"message": map[string]any{"role": "user", "content": "<task-notification>\n<task-id>bx1</task-id>\n<summary>Monitor event: step 3 of 9</summary>\n</task-notification>"}},
		reply(6*time.Minute, "Step 3 of 9 passed."))
	if v := s.View("idle", t0.Add(7*time.Minute)); v.State != "UPDATED" {
		t.Fatalf("an event: %s %s; want UPDATED", v.Lane, v.State)
	}
	feedAll(t, s, reportOf(10*time.Minute, "bx1"), reply(11*time.Minute, "The release build passed."))
	if v := s.View("idle", t0.Add(12*time.Minute)); v.State != "YOUR TURN" {
		t.Fatalf("its end: %s %s; want YOUR TURN", v.Lane, v.State)
	}
}
