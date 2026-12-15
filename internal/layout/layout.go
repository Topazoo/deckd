// Package layout decides what each of the 15 keys shows and what a press on it does, from the engine's snapshot.
//
// The deck is a home page and pages under it (the pages-and-menus design of 2026-12-08, checked with first-time readers):
//
//	home   chat  chat  chat  ALL CHATS  NEW CHAT      chats waiting on you, newest first; the rest one press away
//	       AWS   COMMANDS  PLANS  PRS  CLAUDE USE     in the order they have to happen: sign in, run, apply, merge
//	       DOCS  SITES  ARTIFACTS  (a link)  MORE     places
//
// Every page has BACK top left and its title beside it. A chevron in a key's corner opens a page of keys; an arrow
// opens something on the Mac. One press grammar: a tap goes, opens or copies; only a one-second hold changes
// something (a merge or an apply only on the PR's own page). Layout is pure apart from Memory: the same input gives the same keys, so
// it can be tested and replayed.
package layout

import (
	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/auto"
	"github.com/topazoo/deckd/internal/calendar"
	"strings"
	"sync"
	"time"

	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/engine/gates"
	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/face"
)

// Grid.
const (
	Cols = 5
	Rows = 3
	N    = Cols * Rows
)

// Press timings.
const (
	GateHold    = 1000 * time.Millisecond // a merge or an apply: one second too, as its key says
	DoHold      = 1000 * time.Millisecond // anything else that acts: one second, as its key says
	ViewTimeout = 60 * time.Second        // a page returns home after this without a press, unless it Stays
	HoldGuard   = 1500 * time.Millisecond // a key whose content changed this recently ignores holds
	TapGuard    = 400 * time.Millisecond  // ...and taps: a quick extra press after BACK lands on home's top chat
	HomeGuard   = 2 * time.Second         // after a page went home on its own, a press meant for the page lands on home
	SpotGuard   = 10 * time.Second        // a chat key never changes chat this soon after a press on it
	SeenFront   = 2 * time.Second         // a chat whose tab is in front this long counts as seen
	SeenIdle    = 30 * time.Second        // ...but only while there was input this recently (and nobody is away)
)

// Action is what a press does.
//
// Inside the deck (package device): view (open a page), back (the page before), home, page (another part of a long
// list), flash, say (words on the key for a moment), clipstart (read the clipboard and start the launcher that takes
// the link).
// Outside, by package actions, each written to the receipts log first: raise (a Terminal tab by tty), app, url,
// file, copy, handoff (copy a command and raise its chat), newchat (a new Terminal window running claude in a
// folder), resume (claude --resume in a new window), sso (the AWS sign-in), refresh; and only on a hold: gate (merge
// or apply), awake, run (a script tile's hold).
type Action struct {
	InputTarget string            `json:"-"`
	TabURL      string            `json:"-"`
	Kind        string            `json:"kind"`
	Session     string            `json:"session,omitempty"`
	Tty         string            `json:"tty,omitempty"`
	URL         string            `json:"url,omitempty"`
	Path        string            `json:"path,omitempty"`
	View        string            `json:"view,omitempty"`
	Page        int               `json:"page,omitempty"`
	ID          string            `json:"id,omitempty"`
	Gate        *gates.Gate       `json:"gate,omitempty"`
	Heads       map[string]string `json:"heads,omitempty"`
	Hours       int               `json:"hours,omitempty"`
	Text        string            `json:"text,omitempty"`
	Want        string            `json:"want,omitempty"`  // for call: the state the press is for (mic off, hand up...)
	Lines       []string          `json:"lines,omitempty"` // for say: words shown on the key for a moment
	Label       string            `json:"label,omitempty"` // for the receipt
}

// Outcome is what an action reports back to its key.
type Outcome struct {
	OK      bool
	Word    string // DONE, NO TAB, COPIED...; empty: the deck says IN FRONT, OPENED or DONE for a second
	Pending bool   // SENT: the result is read back later (gates)
	Lines   []string
}

// Key is one key: its face, what a tap and a hold do, and what it is about.
type Key struct {
	Face   face.Key `json:"face"`
	Tap    *Action  `json:"tap,omitempty"`
	Hold   *Action  `json:"hold,omitempty"`
	HoldMs int      `json:"holdMs,omitempty"`
	// NoHold, on a key with no hold where a hold is what you would try (a command, a chat stalled on one), says why a
	// hold does nothing now. Held past a tap, the key shows it and does nothing, where a key with no hold would fire
	// its tap: six holds on a merge that needed an approval each copied the command and went to its chat.
	NoHold *Refusal `json:"noHold,omitempty"`
	// DoubleTap is what two taps in a row do, in place of Tap twice (a tap's reach: never a Do). The deck waits a moment
	// after a tap on a key with one, to see whether a second comes (device.DoubleWait).
	DoubleTap *Action `json:"doubleTap,omitempty"`
	// Answer is the name of a picture (package pictures) a press that worked shows where the key's icon was, in place
	// of the deck's check: an extension's own answer (wire.Key.Answer).
	Answer string `json:"answer,omitempty"`
	Ident  string `json:"ident,omitempty"` // what the key is about; a change of ident inside HoldGuard disarms its hold
}

// Refusal is a word and why, drawn over its key as a passing word: CAN'T MERGE, then NOT YOUR PR.
type Refusal struct {
	Word string `json:"word"`
	Why  string `json:"why"`
}

// View is the page the deck is on.
type View struct {
	Name    string    `json:"name"` // home, chats, closed, prs, pr, plans, plan, commands, newchat, docs, sites, artifacts, more
	ID      string    `json:"id,omitempty"`
	Entered time.Time `json:"entered"`
	Page    int       `json:"page,omitempty"` // which part of a long list
}

// Input is everything layout reads.
type Input struct {
	Snap live.Snapshot
	Now  time.Time
	View View
	Mem  *Memory
	Cfg  *config.Config // the person's settings; nil means the defaults
	Away bool           // the away face: nobody at the desk
	// IdleFor is how long since the last keyboard, mouse or deck input; zero when not known. A tab in front counts as
	// seen only while someone is there (see SeenIdle).
	IdleFor time.Duration
	// AwakeUntil is when the caffeinate KEEP AWAKE started ends; zero when the Mac may sleep.
	AwakeUntil time.Time
	Ext        map[string]any // data from extension sources, by source name
	Apps       apps.State     // the desktop apps: browser tabs, a call, Slack's badge, AWS roles
	Auto       auto.State     // auto-approve: on or off, and their pull requests
	Calendar   calendar.State // the next day's meetings, from the calendar feed
}

// Layout returns the 15 keys for the input. It updates Mem (chat keys, seen marks) as a side effect, which is its
// only state.
func Layout(in Input) [N]Key {
	if in.Mem == nil {
		in.Mem = NewMemory()
	}
	if in.Cfg == nil {
		in.Cfg, _ = config.Load("")
	}
	in.Mem.observe(in)
	keys := page(in)
	if in.Cfg.Console || Policy(in.View.Name).Easel {
		consoleFinish(in, &keys)
	}
	if in.Away {
		for i := range keys {
			keys[i].Face.Away = true
			keys[i].Hold, keys[i].HoldMs = nil, 0 // no hold can fire blind
		}
	}
	return keys
}

func blank() Key { return Key{Face: face.Key{Kind: face.Blank}} }

// staying are the extensions' pages that stay on show (SetStays), by view name.
var staying sync.Map

// SetStays says whether an extension's page ("<extension>:<page>") stays on show until a press leaves it.
func SetStays(view string, stay bool) {
	if stay {
		staying.Store(view, true)
	} else {
		staying.Delete(view)
	}
}

// Stays says whether the page a view shows stays on show until a press leaves it, where any other goes home
// ViewTimeout after the last press: the gallery, a page of the settings that says stay, an extension's page that does
// (customization review, S4).
func Stays(view View, cfg *config.Config) bool {
	switch {
	case view.Name == "consoleeasel" || view.Name == "consoleeaseldetail":
		return true
	case view.Name == "gallery" || view.Name == "consolefun" || view.Name == "consolecity" || view.Name == "consolegame" || view.Name == "consolespectrum" || view.Name == "landscape":
		return true
	case strings.HasPrefix(view.Name, "page:"):
		return cfg != nil && cfg.Pages[strings.TrimPrefix(view.Name, "page:")].Stay
	}
	_, ok := staying.Load(view.Name)
	return ok
}
