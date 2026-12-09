package main

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/engine/gates"
	"github.com/topazoo/deckd/internal/engine/github"
)

// While gh has not said who you are, the deck asks again every minute, keeps the first answer, and redraws: read only
// at the start, a start before the network was up left every PR not yours until a restart (audit 2026-12-08).
func TestTheLoginIsAskedAgainUntilGhAnswers(t *testing.T) {
	dir := t.TempDir()
	stub, mark := filepath.Join(dir, "gh"), filepath.Join(dir, "asked")
	script := "#!/bin/sh\nif [ ! -e " + mark + " ]; then : > " + mark + "; echo 'error connecting to api.github.com' >&2; exit 1; fi\necho tester\n"
	if err := os.WriteFile(stub, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	oldGH, oldEvery := github.GH, loginEvery
	github.GH, loginEvery = stub, 20*time.Millisecond
	t.Cleanup(func() { github.GH, loginEvery = oldGH, oldEvery; gates.SetMe("") })
	cfg := &config.Config{}
	gates.SetMe(cfg.Login(github.GH)) // the start: gh cannot answer yet
	if gates.Login() != "" {
		t.Fatalf("the first answer failed, yet the login is %q", gates.Login())
	}
	var kicks atomic.Int32
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() { loginLater(ctx, cfg, func(string, ...any) {}, func() { kicks.Add(1) }); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("still asking after gh answered")
	}
	if gates.Login() != "tester" || kicks.Load() != 1 {
		t.Fatalf("login %q, %d redraws", gates.Login(), kicks.Load())
	}
}
