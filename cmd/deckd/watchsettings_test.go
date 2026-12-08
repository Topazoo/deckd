package main

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/config"
)

// While the deck runs, an edit to the settings that does not read is shown on the deck and changes nothing, an edit
// back to the settings in use clears it, and an edit that reads asks the Stream Deck app to restart deckd, once.
func TestSettingsEditsWhileTheDeckRuns(t *testing.T) {
	dir := t.TempDir()
	_ = os.Chmod(dir, 0o700)
	p := filepath.Join(dir, "config.json")
	t.Setenv("DECKD_CONFIG", p)
	write := func(s string) {
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"gates":["merge"]}`)
	running, err := config.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	var restarts, redraws atomic.Int32
	var problem atomic.Value
	problem.Store("")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ready := make(chan struct{})
	go watchSettings(ctx, running, ready, func(string, ...any) {}, func() { redraws.Add(1) },
		func(s string) { problem.Store(s) }, func() error { restarts.Add(1); return nil })
	<-ready
	until := func(what string, ok func() bool) {
		t.Helper()
		for i := 0; i < 500 && !ok(); i++ {
			time.Sleep(10 * time.Millisecond)
		}
		if !ok() {
			t.Fatalf("%s: problem %q, restarts %d", what, problem.Load(), restarts.Load())
		}
	}
	write(`{"gates":["merge"],}`)
	until("a bad edit shows", func() bool { return problem.Load() != "" })
	if restarts.Load() != 0 {
		t.Fatal("a bad edit restarted the deck")
	}
	write(`{"gates": ["merge"]}`) // the settings in use, spaced differently
	until("the fix clears it", func() bool { return problem.Load() == "" })
	write(`{"gates":["merge","apply"]}`)
	until("a good change restarts", func() bool { return restarts.Load() == 1 })
	write(`{"gates":["apply"]}`)
	time.Sleep(1500 * time.Millisecond)
	if restarts.Load() != 1 || redraws.Load() == 0 {
		t.Fatalf("restarts %d (one is asked, and the app takes the deck down), redraws %d", restarts.Load(), redraws.Load())
	}
}
