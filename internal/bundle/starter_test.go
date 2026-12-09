package bundle

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The starter stops with deckd's own status, and with 1 when deckd was killed: the Stream Deck app starts a plugin
// again after it stops with a failure (seen 2026-12-09 with status 2), so a killed deckd must not look like a clean stop.
func TestTheStarterStopsWithDeckdsStatus(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node on PATH")
	}
	for _, c := range []struct {
		name, script string
		want         int
	}{
		{"stops cleanly", "exit 0", 0},
		{"stops to be started again", "exit 2", 2},
		{"is killed", "kill -9 $$", 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			os.MkdirAll(filepath.Join(dir, "bin"), 0o700)
			os.WriteFile(filepath.Join(dir, "plugin.js"), []byte(starter), 0o600)
			os.WriteFile(filepath.Join(dir, "bin", "deckd"), []byte("#!/bin/sh\n"+c.script+"\n"), 0o700) // #nosec G306 -- a test script
			err := exec.Command(node, filepath.Join(dir, "plugin.js")).Run()                             // #nosec G204 -- node from PATH, a test file
			got := 0
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				got = ee.ExitCode()
			} else if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Fatalf("starter stopped with %d, want %d", got, c.want)
			}
		})
	}
}
