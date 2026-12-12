package live

import (
	"testing"
	"time"
)

// A chat whose turn has ended but whose background shells still run is at its prompt in the picture, so a key can type
// into it; while a bang typed into it runs, it is not, and the picture says a bang runs.
func TestHubAChatWithBackgroundShellsIsAtItsPrompt(t *testing.T) {
	f := newFixture(t)
	f.append(prompt("start the dev server in the background", -3*time.Minute),
		reply("Started it in the background. Run the migration when ready:\n\n! npm run migrate", -2*time.Minute))
	f.registry("shell") // Claude Code's word while background shells run after the turn
	f.start()
	f.waitFor("at its prompt with background shells", func(s Snapshot) bool {
		x := one(s)
		return x != nil && x.Status == "shell" && x.AtPrompt && !x.BangRun
	})

	f.append(map[string]any{"type": "user", "timestamp": ts(0), "message": map[string]any{"role": "user", "content": "<bash-input>npm test</bash-input>"}})
	f.waitFor("a bang running", func(s Snapshot) bool {
		x := one(s)
		return x != nil && !x.AtPrompt && x.BangRun
	})

	f.registry("busy")
	f.waitFor("working", func(s Snapshot) bool { x := one(s); return x != nil && x.Status == "busy" && !x.AtPrompt })
}
