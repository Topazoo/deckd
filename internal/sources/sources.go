// Package sources lets a data source live in one file. A source registers by name from its file's init function,
// runs on its own goroutine while the deck runs, and publishes values; a tile reads the latest one from Input.Ext
// under the source's name. See EXTENDING.md.
//
// A source only reads. Anything that changes something is an action (package actions), which the deck runs only
// from a completed hold and records in the receipts.
package sources

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"sync"

	"github.com/topazoo/deckd/internal/intake/safe"
)

// Runner runs a program and returns what it printed. A source that runs a program takes one, so its test can answer
// for the program.
type Runner func(ctx context.Context, name string, args ...string) ([]byte, error)

// Run is the Runner for real use. The program runs without a shell; its standard output comes back, and what it
// printed on standard error goes into the error. Name the program by its full path (/usr/bin/pmset): the Stream
// Deck app starts the deck with a short PATH, not your shell's.
func Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...) // #nosec G204 -- an extension's own program and arguments, run without a shell
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return out, fmt.Errorf("%s: %w: %s", name, err, msg)
	}
	return out, nil
}

// Source runs until ctx ends, calling publish with each new value. A value should be a plain struct or a copy: tiles
// read it from other goroutines.
type Source func(ctx context.Context, publish func(v any))

var (
	mu       sync.Mutex
	registry = map[string]Source{}
)

// Register adds a source. Names are unique, and may not contain ":" (script keys use "script:<name>").
func Register(name string, s Source) {
	mu.Lock()
	defer mu.Unlock()
	if name == "" || strings.Contains(name, ":") {
		panic("sources: bad name " + name)
	}
	if _, dup := registry[name]; dup {
		panic("sources: " + name + " registered twice")
	}
	registry[name] = s
}

// Set is the running sources' latest values.
type Set struct {
	mu   sync.Mutex
	vals map[string]any
	kick func()
}

// Start runs every registered source until ctx ends. kick, which may be nil, is called after each value, so the
// deck redraws. A source that panics stops alone; the deck and the other sources go on.
func Start(ctx context.Context, kick func()) *Set {
	s := &Set{vals: map[string]any{}, kick: kick}
	mu.Lock()
	defer mu.Unlock()
	for name, src := range registry {
		go func(name string, src Source) {
			safe.Do("source "+name, func() {
				src(ctx, func(v any) {
					if ctx.Err() != nil {
						return
					}
					s.mu.Lock()
					s.vals[name] = v
					s.mu.Unlock()
					if s.kick != nil {
						s.kick()
					}
				})
			})
		}(name, src)
	}
	return s
}

// Values is a copy of the latest values, by source name.
func (s *Set) Values() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]any, len(s.vals))
	for k, v := range s.vals {
		out[k] = v
	}
	return out
}
