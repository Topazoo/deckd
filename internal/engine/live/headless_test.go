package live

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

// A `claude -p` run or an Agent SDK run (entrypoint sdk-*) is not a chat: no one is at its prompt, and a tool that
// runs them all day made the deck count one more open chat about half the time, each for a minute or two (audit
// 2026-12-08).
func TestAHeadlessRunIsNotAChat(t *testing.T) {
	f := newFixture(t)
	b, _ := json.Marshal(map[string]any{"pid": f.pid, "sessionId": f.sid, "cwd": "/Users/someone/.voicetool/voice", "kind": "interactive",
		"entrypoint": "sdk-cli", "name": "voice-81", "nameSource": "derived", "status": "busy"})
	if err := os.WriteFile(f.regPath, b, 0o600); err != nil {
		t.Fatal(err)
	}
	f.start()
	time.Sleep(1500 * time.Millisecond)
	if n := len(f.hub.Snapshot().Sessions); n != 0 {
		t.Fatalf("a headless run: %d chats, want 0", n)
	}
}
