// Adapted from the author's earlier event-driven daemon; the deck keeps its own copy.
//
// Package safe runs one unit of work so that a panic in it costs that unit
// and not the daemon. Intake reads text anyone could have written, and at
// start it reads again the tail of every active transcript: one line that
// made a parser panic would otherwise end the daemon, and the service would
// start it again into the same line, every few seconds.
//
// A panic is counted by stage and its stack written to the log, but never
// its value: that may quote the text being read. Under go test a panic goes
// on, so a bug still fails the test that hit it.
package safe

import (
	"fmt"
	"io"
	"maps"
	"os"
	"runtime"
	"runtime/debug"
	"sync"
	"testing"
)

var (
	mu     sync.Mutex
	counts           = map[string]int64{}
	out    io.Writer = os.Stderr
	// rethrow lets a panic go on: under go test a panic is a bug to fix,
	// not a unit to skip.
	rethrow = testing.Testing()
)

// SetLog sets where the stacks of panics are written; nil means stderr.
func SetLog(w io.Writer) {
	if w == nil {
		w = os.Stderr
	}
	mu.Lock()
	defer mu.Unlock()
	out = w
}

// Do runs f as one unit of work for stage. If f panics, the panic is counted
// for stage, its stack logged, and Do reports false.
func Do(stage string, f func()) (ok bool) {
	defer func() {
		r := recover()
		if r == nil {
			return
		}
		if note(stage, r) {
			panic(r)
		}
		ok = false
	}()
	f()
	return true
}

// note counts a panic and logs what can be said of it without its value: a
// runtime error's own message, which the runtime writes, or else its type.
// It reports whether the panic should go on.
func note(stage string, r any) (goOn bool) {
	what := fmt.Sprintf("a %T", r)
	if e, ok := r.(runtime.Error); ok {
		what = e.Error()
	}
	mu.Lock()
	defer mu.Unlock()
	counts[stage]++
	fmt.Fprintf(out, "safe: %s panicked (%s); it was skipped and the deck carries on\n%s", stage, what, debug.Stack())
	return rethrow
}

// Counts returns the panics counted since the start, by stage.
func Counts() map[string]int64 {
	mu.Lock()
	defer mu.Unlock()
	return maps.Clone(counts)
}

// Lenient makes a panic in Do stop at Do for the rest of t, so a test can
// check what happens after one; under go test it otherwise goes on.
func Lenient(t testing.TB) {
	mu.Lock()
	old := rethrow
	rethrow = false
	mu.Unlock()
	t.Cleanup(func() {
		mu.Lock()
		defer mu.Unlock()
		rethrow = old
	})
}
