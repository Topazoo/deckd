package live

import (
	"testing"
	"time"
)

// A chat's offered commands wait for you: until your next prompt, a merge or apply that is done, or a bang that runs
// them. Turns you did not start (a Stop hook's follow-up, a task report, a /loop fire, a peer) add their commands
// and take none away. In 7 days of real chats, 20 of 137 turns lost their commands to such turns before he acted,
// 12 of them to his own Stop hook (audit 2026-12-08).

func bangIn(d time.Duration, cmd string) map[string]any {
	return map[string]any{"type": "user", "timestamp": dts(d), "turnOrigin": "human",
		"message": map[string]any{"role": "user", "content": "<bash-input>" + cmd + "</bash-input>"}}
}

func bangOut(d time.Duration, out string) map[string]any {
	return map[string]any{"type": "user", "timestamp": dts(d), "turnOrigin": "human",
		"message": map[string]any{"role": "user", "content": "<bash-stdout>" + out + "</bash-stdout><bash-stderr></bash-stderr>"}}
}

func stopHookSays(d time.Duration) map[string]any {
	return map[string]any{"type": "user", "timestamp": dts(d), "isMeta": true,
		"message": map[string]any{"role": "user", "content": "Stop hook feedback: tag each claim with the check behind it."}}
}

func toolCall(d time.Duration, id, command string) map[string]any {
	return map[string]any{"type": "assistant", "timestamp": dts(d), "message": map[string]any{"model": "claude-test",
		"content": []any{map[string]any{"type": "tool_use", "id": id, "name": "Bash", "input": map[string]any{"command": command}}}}}
}

func toolResult(d time.Duration, id, text string) map[string]any {
	return map[string]any{"type": "user", "timestamp": dts(d), "message": map[string]any{"role": "user",
		"content": []any{map[string]any{"type": "tool_result", "tool_use_id": id, "content": text}}}}
}

func feedRecords(t *testing.T, r *Replay, recs ...map[string]any) {
	t.Helper()
	for _, x := range recs {
		r.Feed("s1", rec(t, x))
	}
}

func TestACommandSurvivesAStopHookFollowUp(t *testing.T) {
	r := NewReplay(20 * time.Second)
	feedRecords(t, r, hisPrompt(0),
		lastReply(time.Minute, "Ready to merge:\n\n! gh pr merge 12 --repo acme/app --squash"),
		stopHookSays(time.Minute+3*time.Second),
		toolCall(time.Minute+5*time.Second, "t1", "gh pr checks 12 --repo acme/app"),
		toolResult(time.Minute+7*time.Second, "t1", "all checks passed"),
		lastReply(time.Minute+9*time.Second, "Checked: every check on #12 passed [VERIFIED: gh pr checks 12]."))
	if s := viewAt(t, r, "idle", 3*time.Minute); s.State != "MERGE" || len(s.Gates) != 1 {
		t.Fatalf("after the Stop hook's follow-up: %s %s, %d gates; want MERGE (the command was never run)", s.Lane, s.State, len(s.Gates))
	}
}

func TestACommandSurvivesATaskReport(t *testing.T) {
	r := NewReplay(20 * time.Second)
	feedRecords(t, r, hisPrompt(0),
		lastReply(time.Minute, "Ready to merge:\n\n! gh pr merge 12 --repo acme/app --squash"),
		taskReport(4*time.Minute),
		lastReply(4*time.Minute+5*time.Second, "The nightly build finished.\n\n! npm run publish-docs"))
	s := viewAt(t, r, "idle", 6*time.Minute)
	if s.State != "MERGE +1" || len(s.Gates) != 2 {
		t.Fatalf("after a task report: %s %s, %d gates; want MERGE +1 (both commands wait)", s.Lane, s.State, len(s.Gates))
	}
}

// Running one of three offered approvals leaves the other two waiting (3 of 9 such bangs lost commands).
func TestABangDropsOnlyTheCommandItRan(t *testing.T) {
	r := NewReplay(20 * time.Second)
	feedRecords(t, r, hisPrompt(0),
		lastReply(time.Minute, "Run these:\n\n! gh pr review 14 -R acme/sdk-ts --approve\n! gh pr review 15 -R acme/sdk-py --approve\n! gh pr review 16 -R acme/sdk-go --approve"),
		bangIn(2*time.Minute, "gh pr review 14 -R acme/sdk-ts --approve"),
		bangOut(2*time.Minute+2*time.Second, "Approved"),
		lastReply(2*time.Minute+6*time.Second, "Approved #14."))
	s := viewAt(t, r, "idle", 3*time.Minute)
	if len(s.Gates) != 2 || s.State != "APPROVE +1" {
		t.Fatalf("after running one of three: %s %s, %d gates; want the other two", s.Lane, s.State, len(s.Gates))
	}
}

// Your own prompt moves the chat on: what it offered before is done with.
func TestYourPromptClearsTheCommands(t *testing.T) {
	r := NewReplay(20 * time.Second)
	feedRecords(t, r, hisPrompt(0),
		lastReply(time.Minute, "Ready to merge:\n\n! gh pr merge 12 --repo acme/app --squash"),
		hisPrompt(2*time.Minute),
		lastReply(3*time.Minute, "Done: the README now says so."))
	if s := viewAt(t, r, "idle", 4*time.Minute); len(s.Gates) != 0 || s.State == "MERGE" {
		t.Fatalf("after your next prompt: %s %s, %d gates; want none", s.Lane, s.State, len(s.Gates))
	}
}
