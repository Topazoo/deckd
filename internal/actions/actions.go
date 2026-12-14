// Package actions holds everything a key press can do outside the deck, one handler per kind, each with the effect
// it has. The whole outward surface is the registry in this package, so it can be read in one place.
//
// Effects, and where the deck lets each fire (critic 3.6, safety rules 1 to 3):
//
//	Look  changes nothing outside the deck (re-read a source)          tap or hold
//	Go    brings a window or page forward, or sets the clipboard        tap or hold
//	Do    changes something (merge, apply, sign-in, keep awake, start)   only a completed hold on the key that names it
//
// Every Go and Do action is written to the receipts log before it runs, and its result after.
package actions

import (
	"context"
	"errors"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/auto"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/engine/gates"
	"github.com/topazoo/deckd/internal/engine/github"
	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/intake/safe"
	"github.com/topazoo/deckd/internal/layout"
)

// Effect is how far an action reaches outside the deck.
type Effect int

const (
	Look Effect = iota
	Go
	Do
)

func (e Effect) String() string { return [...]string{"look", "go", "do"}[e] }

// Handler runs one kind of action.
type Handler struct {
	Effect Effect
	Run    func(ctx context.Context, env *Env, a layout.Action) Result
	// Yours marks an action your own code registered (an extension's, or a Go key's): deckd preview
	// -live-extensions runs it for real while deckd's own stay dry runs.
	Yours bool
}

// Result is what a handler did: the word for the key and the details for the receipt.
type Result struct {
	OK      bool
	Word    string   // shown on the key; empty: the deck says IN FRONT, OPENED or DONE for a second
	Pending bool     // the outcome is read back later (an Atlantis apply)
	Lines   []string // words shown on the key for a moment
	Cmd     []string // the command as run, for the receipt
	Checks  any      // what was checked before running, for the receipt
	Out     string   // the first line of output, for the receipt
}

var (
	mu       sync.RWMutex
	registry = map[string]Handler{}
)

// Register adds a kind of action. Call it from an init function in the handler's own file.
func Register(kind string, h Handler) {
	mu.Lock()
	defer mu.Unlock()
	if _, dup := registry[kind]; dup {
		panic("actions: " + kind + " registered twice")
	}
	registry[kind] = h
}

// Kinds lists the registered kinds with their effects, for docs and `deckd doctor`.
func Kinds() []string {
	mu.RLock()
	defer mu.RUnlock()
	var out []string
	for k, h := range registry {
		out = append(out, k+" ("+h.Effect.String()+")")
	}
	sort.Strings(out)
	return out
}

// EffectOf reports a kind's effect; unknown kinds count as Do, the strictest.
func EffectOf(kind string) Effect {
	mu.RLock()
	defer mu.RUnlock()
	if h, ok := registry[kind]; ok {
		return h.Effect
	}
	return Do
}

// Refresher re-reads named sources (the live hub).
type Refresher interface{ Refresh(names ...string) }

// Env is what handlers may use.
type Env struct {
	Cfg      *config.Config
	Receipts *Receipts
	Hub      Refresher
	Snap     func() live.Snapshot
	Fetch    gates.Fetcher
	Exec     gates.Exec
	// FetchRun and Reviews read a GitHub Actions run, and its review history, for an approval's hold.
	FetchRun gates.RunFetcher
	Reviews  func(ctx context.Context, repo string, id int64) ([]github.Review, error)
	Run      Runner // starts outside programs; replaced in tests
	DryRun   bool   // write receipts and say what would run, run nothing
	// LiveExtensions runs the actions your own code registered (Handler.Yours) for real in a dry run: deckd preview
	// -live-extensions, for working on an extension while deckd's own actions stay dry.
	LiveExtensions bool
	Now            func() time.Time
	// AwakePath is where the deck writes down the caffeinate KEEP AWAKE started, so a restart can still stop it.
	AwakePath string
	// ClaudeDir is Claude Code's settings folder, read for keybindings.json before a hold types into a chat; "" is
	// ~/.claude.
	ClaudeDir string
	// Apps reads and works the desktop apps (Dia tabs, call controls); nil: those keys do nothing.
	Apps *apps.Poller
	// DockerRefresh asks the local Docker Desktop reader for another listing.
	DockerRefresh func()
	// MacroInputs reads the same local snapshots as the deck, immediately before dispatch.
	MacroInputs func() map[string]any
	macros      macroRuntime
	// Auto approves a colleague's pull requests while on (package auto); nil: its keys do nothing.
	Auto  *auto.Watcher
	awake awake
	sso   signIn
}

// Perform runs one action from a press. hold says whether it came from a completed hold.
func (e *Env) Perform(ctx context.Context, a layout.Action, hold bool) layout.Outcome {
	mu.RLock()
	h, ok := registry[a.Kind]
	mu.RUnlock()
	if !ok {
		return layout.Outcome{Word: "UNKNOWN"}
	}
	if h.Effect == Do && !hold {
		return layout.Outcome{Word: "HOLD IT"} // a tap never changes anything (safety rule 1)
	}
	now := e.now()
	dry := e.DryRunFor(h)
	if h.Effect != Look {
		// The receipt comes first. A Do whose receipt cannot be written does not run (SECURITY.md, check 4). A Go
		// (bring forward, open, mute) runs anyway: on a full disk every chat, tab and mute key said NO RECEIPT and
		// did nothing (audit 2026-12-08, lifecycle 7).
		err := errNoReceipts
		if e.Receipts != nil {
			err = e.Receipts.Write(Receipt{At: now, Phase: "start", Kind: a.Kind, Effect: h.Effect.String(), Label: a.Label, Session: a.Session, Hold: hold, Target: target(a), DryRun: dry})
		}
		if err != nil && h.Effect == Do {
			return layout.Outcome{Word: "NO RECEIPT"}
		}
	}
	r := Result{Word: "FAILED"} // what a handler that panics reports; its value is never logged or kept
	safe.Do("action "+a.Kind, func() { r = h.Run(ctx, e, a) })
	if h.Effect != Look && e.Receipts != nil {
		ok := r.OK
		// The start receipt already says what ran; an end receipt that cannot be written cannot undo it.
		_ = e.Receipts.Write(Receipt{At: e.now(), Phase: "end", Kind: a.Kind, Label: a.Label, Session: a.Session, Cmd: r.Cmd, Checks: r.Checks, OK: &ok, Word: r.Word, Out: firstLine(r.Out), DryRun: dry})
	}
	return layout.Outcome{OK: r.OK, Word: r.Word, Pending: r.Pending, Lines: r.Lines}
}

// DryRunFor says whether the handler's action is a dry run here: every action in a dry run, except your own code's
// with LiveExtensions.
func (e *Env) DryRunFor(h Handler) bool { return e.DryRun && !(h.Yours && e.LiveExtensions) }

// errNoReceipts is an Env with no receipts log.
var errNoReceipts = errors.New("no receipts log")

func (e *Env) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

func target(a layout.Action) string {
	switch {
	case a.Gate != nil:
		return a.Gate.Cmd
	case a.URL != "":
		return a.URL
	case a.Path != "":
		return a.Path
	case a.Tty != "":
		return a.Tty
	case a.Text != "" && a.Kind != "copy":
		return a.Text
	}
	return ""
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}
