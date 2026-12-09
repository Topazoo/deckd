package live

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

type fixture struct {
	t       *testing.T
	home    string
	sid     string
	cwd     string
	pid     int
	cmd     *exec.Cmd
	hub     *Hub
	changes chan struct{}
	cancel  context.CancelFunc
	stop    func() // cancel, then wait for the hub to stop
	tpath   string
	regPath string
}

func newFixture(t *testing.T) *fixture {
	f := &fixture{t: t, home: t.TempDir(), sid: "11111111-2222-3333-4444-555555555555", cwd: "/Users/someone/repos/ledgerly-api"}
	f.cmd = exec.Command("/bin/sh", "-c", "read x")
	stdin, _ := f.cmd.StdinPipe()
	if err := f.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stdin.Close(); f.cmd.Process.Kill(); f.cmd.Wait() })
	f.pid = f.cmd.Process.Pid
	must(t, os.MkdirAll(filepath.Join(f.home, ".claude", "sessions"), 0o700))
	pdir := filepath.Join(f.home, ".claude", "projects", ProjectSlug(f.cwd))
	must(t, os.MkdirAll(pdir, 0o700))
	f.tpath = filepath.Join(pdir, f.sid+".jsonl")
	f.regPath = filepath.Join(f.home, ".claude", "sessions", fmt.Sprintf("%d.json", f.pid))
	return f
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) append(lines ...any) {
	fh, err := os.OpenFile(f.tpath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	must(f.t, err)
	defer fh.Close()
	for _, l := range lines {
		b, _ := json.Marshal(l)
		fh.Write(append(b, '\n'))
	}
}

func (f *fixture) registry(status string) {
	b, _ := json.Marshal(map[string]any{"pid": f.pid, "sessionId": f.sid, "cwd": f.cwd, "kind": "interactive", "name": "ledgerly-api", "status": status})
	tmp := f.regPath + ".tmp"
	must(f.t, os.WriteFile(tmp, b, 0o600))
	must(f.t, os.Rename(tmp, f.regPath)) // Claude Code writes the registry whole; a rename is the closest stand-in
}

func (f *fixture) start() {
	changes := make(chan struct{}, 1) // this hub's own: a hub being stopped still calls OnChange
	f.changes = changes
	h, err := New(Config{Home: f.home, NoPoll: true, OnChange: func() {
		select {
		case changes <- struct{}{}:
		default:
		}
	}})
	must(f.t, err)
	f.hub = h
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	f.cancel = cancel
	f.stop = func() { cancel(); <-done } // as a plugin restart is: the old hub is gone before the new one starts
	f.t.Cleanup(cancel)
	go func() { h.Run(ctx); close(done) }()
}

// waitFor waits for the snapshot to satisfy ok and returns how long it took.
func (f *fixture) waitFor(what string, ok func(Snapshot) bool) time.Duration {
	f.t.Helper()
	start := time.Now()
	deadline := time.After(5 * time.Second)
	for {
		if ok(f.hub.Snapshot()) {
			return time.Since(start)
		}
		select {
		case <-f.changes:
		case <-time.After(50 * time.Millisecond):
		case <-deadline:
			b, _ := json.MarshalIndent(f.hub.Snapshot().Sessions, "", " ")
			f.t.Fatalf("timed out waiting for %s; sessions: %s", what, b)
		}
	}
}

func ts(d time.Duration) string { return time.Now().Add(d).UTC().Format(time.RFC3339Nano) }

func prompt(text string, at time.Duration) map[string]any {
	return map[string]any{"type": "user", "timestamp": ts(at), "turnOrigin": "human", "message": map[string]any{"role": "user", "content": text}}
}

func reply(text string, at time.Duration) map[string]any {
	return map[string]any{"type": "assistant", "timestamp": ts(at), "message": map[string]any{"role": "assistant", "stop_reason": "end_turn",
		"content": []any{map[string]any{"type": "text", "text": text}}}}
}

func one(s Snapshot) *SessionSnap {
	if len(s.Sessions) != 1 {
		return nil
	}
	return &s.Sessions[0]
}

func TestHubFollowsASessionByEvents(t *testing.T) {
	f := newFixture(t)
	f.append(prompt("ship the fix", -3*time.Minute),
		reply("Done. Merge when ready:\n\n! gh pr merge 42 --repo Ledgerly/api --squash --delete-branch", -2*time.Minute))
	f.registry("idle")
	f.start()

	f.waitFor("the session with its merge offer", func(s Snapshot) bool {
		x := one(s)
		return x != nil && x.Lane == "decide" && x.State == "MERGE" && len(x.Gates) == 1 && x.Gates[0].Gate.Kind == "merge"
	})

	// You prompt; Claude Code marks the session busy.
	f.append(prompt("also bump the version", 0))
	f.registry("busy")
	d := f.waitFor("working", func(s Snapshot) bool { x := one(s); return x != nil && x.Lane == "work" })
	t.Logf("prompt and busy status reached the picture in %v", d)

	// The turn ends with a question.
	f.append(map[string]any{"type": "assistant", "timestamp": ts(time.Second), "message": map[string]any{"role": "assistant",
		"content": []any{map[string]any{"type": "tool_use", "id": "q1", "name": "AskUserQuestion", "input": map[string]any{
			"questions": []any{map[string]any{"question": "Which version?", "header": "Version", "options": []any{map[string]any{"label": "1.2.0"}, map[string]any{"label": "2.0.0"}}}}}}}}})
	d = f.waitFor("the question", func(s Snapshot) bool { x := one(s); return x != nil && x.State == "ANSWER?" })
	t.Logf("a question reached the picture in %v", d)

	// The process dies without removing its registry entry: kqueue reports the exit.
	f.cmd.Process.Kill()
	d = f.waitFor("the session gone", func(s Snapshot) bool { return len(s.Sessions) == 0 })
	t.Logf("a killed session left the picture in %v", d)
}

func TestHubDropsASessionWhenItsEntryGoes(t *testing.T) {
	f := newFixture(t)
	f.append(prompt("hello", -time.Minute), reply("hi", -50*time.Second))
	f.registry("idle")
	f.start()
	f.waitFor("the session", func(s Snapshot) bool { return one(s) != nil })
	must(t, os.Remove(f.regPath))
	f.waitFor("no session", func(s Snapshot) bool { return len(s.Sessions) == 0 })
}

func TestHubWaitsForATranscriptThatDoesNotExistYet(t *testing.T) {
	f := newFixture(t)
	f.registry("idle") // a new session: no transcript until the first prompt
	f.start()
	f.waitFor("the session without a transcript", func(s Snapshot) bool { x := one(s); return x != nil && !x.Transcript })
	f.append(prompt("first prompt", 0))
	f.registry("busy") // the first prompt marks it busy, which is what tells the hub to look again
	f.waitFor("the transcript attached", func(s Snapshot) bool { x := one(s); return x != nil && x.Transcript && x.Lane == "work" })
}

func TestHubFollowsAClearToANewSession(t *testing.T) {
	f := newFixture(t)
	f.append(prompt("hello", -time.Minute), reply("hi", -50*time.Second))
	f.registry("idle")
	f.start()
	f.waitFor("the first session", func(s Snapshot) bool { x := one(s); return x != nil && x.ID == f.sid })
	// /clear: the same process moves to a new session id with a new transcript.
	f.sid = "99999999-2222-3333-4444-555555555555"
	f.tpath = filepath.Join(filepath.Dir(f.tpath), f.sid+".jsonl")
	f.append(prompt("fresh start", 0))
	f.registry("busy")
	f.waitFor("only the new session", func(s Snapshot) bool { x := one(s); return x != nil && x.ID == f.sid && x.Lane == "work" })
}

func TestLineStartSkipsAHalfWrittenLine(t *testing.T) {
	p := filepath.Join(t.TempDir(), "t.jsonl")
	must(t, os.WriteFile(p, []byte("{\"a\":1}\n{\"b\":"), 0o600))
	fi, _ := os.Stat(p)
	if got := lineStart(p, fi.Size()); got != 8 {
		t.Fatalf("got %d", got)
	}
	must(t, os.WriteFile(p, []byte("{\"a\":1}\n"), 0o600))
	fi, _ = os.Stat(p)
	if got := lineStart(p, fi.Size()); got != 8 {
		t.Fatalf("got %d", got)
	}
}
