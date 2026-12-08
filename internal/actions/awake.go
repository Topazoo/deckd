package actions

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/topazoo/deckd/internal/layout"
)

const caffeinate = "/usr/bin/caffeinate"

// awake is the one caffeinate the deck keeps running. It is written to a file so a deck that restarts still knows
// it is there, can show it and can stop it.
type awake struct {
	mu     sync.Mutex
	loaded bool
	mod    time.Time // the file's time when it was last read or written
	Pid    int       `json:"pid"`
	Until  time.Time `json:"until"`
}

func init() {
	Register("awakeStop", Handler{Effect: Do, Run: stopAwake})
}

// AwakeUntil is when the Mac may sleep again: the end of the caffeinate the deck started, or zero when none runs.
// Called for every frame, so it costs one signal-0 check of the process.
func (e *Env) AwakeUntil(now time.Time) time.Time {
	a := &e.awake
	a.mu.Lock()
	defer a.mu.Unlock()
	e.loadAwake(context.Background())
	if a.Pid <= 0 || !now.Before(a.Until) || !e.alive(a.Pid) {
		return time.Time{}
	}
	return a.Until
}

func (e *Env) alive(pid int) bool {
	return e.Run.Signal != nil && e.Run.Signal(pid, 0) == nil
}

// isCaffeinate checks that pid is still a caffeinate before the deck adopts or stops it: a process id is reused once
// its process ends.
func (e *Env) isCaffeinate(ctx context.Context, pid int) bool {
	if e.Run.Output == nil || !e.alive(pid) {
		return false
	}
	out, err := e.Run.Output(ctx, "/bin/ps", "-p", strconv.Itoa(pid), "-o", "comm=")
	return err == nil && strings.TrimSpace(string(out)) == caffeinate
}

// loadAwake reads the file when it changed since the last read (another deck process may have started or stopped
// the timer); a caffeinate that ended, or a process id now used by something else, is forgotten.
func (e *Env) loadAwake(ctx context.Context) {
	a := &e.awake
	if e.AwakePath == "" {
		a.loaded = true
		return
	}
	var mod time.Time
	st, statErr := os.Stat(e.AwakePath)
	if statErr == nil {
		mod = st.ModTime()
	}
	if a.loaded && mod.Equal(a.mod) {
		return
	}
	a.loaded, a.mod = true, mod
	a.Pid, a.Until = 0, time.Time{}
	if statErr != nil {
		return
	}
	b, err := os.ReadFile(e.AwakePath)
	if err != nil {
		return
	}
	var rec struct {
		Pid   int       `json:"pid"`
		Until time.Time `json:"until"`
	}
	if json.Unmarshal(b, &rec) != nil || rec.Pid <= 0 || !e.now().Before(rec.Until) || !e.isCaffeinate(ctx, rec.Pid) {
		return
	}
	a.Pid, a.Until = rec.Pid, rec.Until
}

func (e *Env) saveAwake() {
	if e.AwakePath == "" {
		return
	}
	a := &e.awake
	b, _ := json.Marshal(struct {
		Pid   int       `json:"pid"`
		Until time.Time `json:"until"`
	}{a.Pid, a.Until})
	tmp := e.AwakePath + ".tmp"
	if os.MkdirAll(filepath.Dir(e.AwakePath), 0o700) != nil || os.WriteFile(tmp, b, 0o600) != nil {
		return
	}
	if os.Rename(tmp, e.AwakePath) == nil {
		if st, err := os.Stat(e.AwakePath); err == nil {
			a.mod = st.ModTime() // its own write is not news
		}
	}
}

// stopLocked ends the deck's caffeinate, if one runs. It reports whether one did.
func (e *Env) stopLocked(ctx context.Context) (bool, error) {
	a := &e.awake
	if a.Pid <= 0 {
		return false, nil
	}
	pid := a.Pid
	a.Pid, a.Until = 0, time.Time{}
	defer e.saveAwake()
	if !e.isCaffeinate(ctx, pid) {
		return false, nil
	}
	if err := e.Run.Signal(pid, syscall.SIGTERM); err != nil {
		return false, err
	}
	return true, nil
}

// keepAwake keeps the Mac from sleeping for the chosen hours. One at a time: a new hold replaces the timer that runs.
func keepAwake(ctx context.Context, e *Env, a layout.Action) Result {
	if a.Hours < 1 || a.Hours > 24 {
		return Result{Word: "BAD HOURS"}
	}
	cmd := []string{caffeinate, "-i", "-t", strconv.Itoa(a.Hours * 3600)}
	if e.DryRun {
		return Result{OK: true, Word: "DRY RUN", Cmd: cmd}
	}
	w := &e.awake
	w.mu.Lock()
	defer w.mu.Unlock()
	e.loadAwake(ctx)
	if _, err := e.stopLocked(ctx); err != nil {
		return Result{Word: "FAILED", Cmd: cmd, Out: "stopping the last one: " + err.Error()}
	}
	pid, err := e.Run.Start(cmd[0], cmd[1:]...)
	if err != nil {
		return Result{Word: "FAILED", Cmd: cmd, Out: err.Error()}
	}
	w.Pid, w.Until = pid, e.now().Add(time.Duration(a.Hours)*time.Hour)
	e.saveAwake()
	return Result{OK: true, Word: fmt.Sprintf("AWAKE %dH", a.Hours), Cmd: cmd}
}

// stopAwake lets the Mac sleep again: it ends the caffeinate the deck started, and only that one.
func stopAwake(ctx context.Context, e *Env, a layout.Action) Result {
	if e.DryRun {
		return Result{OK: true, Word: "DRY RUN"}
	}
	w := &e.awake
	w.mu.Lock()
	defer w.mu.Unlock()
	e.loadAwake(ctx)
	stopped, err := e.stopLocked(ctx)
	switch {
	case err != nil:
		return Result{Word: "FAILED", Out: err.Error()}
	case !stopped:
		return Result{OK: true, Word: "ALREADY OFF"}
	}
	return Result{OK: true, Word: "AWAKE OFF"}
}
