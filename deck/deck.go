// Package deck is how a Go package adds to deckd: keys on the home screen (tiles), pages, sources of data, actions and
// browsers.
// Register them from your package's init function, then build a deckd with your package in it: a main of your own
// that imports your package and calls app.Main. EXTENDING.md walks through one.
//
// It is a small vocabulary on purpose: what a key shows, what a tap and a hold do, and the state a key may read.
// deckd maps it onto its own types, so the way it draws and runs keys can change without breaking an extension. The
// deck's rules hold for every extension, whatever it asks: a tap never changes anything, a change happens only after a
// completed hold, and a receipt is written before it runs.
//
// The same types, as JSON, are what an extension in another language sends and receives (docs/protocol.md), so
// their field names are the protocol's.
//
// This package is at v0: names may still change while deckd's own keys move onto it.
package deck

import (
	"context"
	"time"
)

// Lane is what a key's colour says.
type Lane string

// The lanes, as the README's table shows them.
const (
	Quiet  Lane = "quiet"  // grey: nothing for you now
	Turn   Lane = "turn"   // amber fill: your move
	Decide Lane = "decide" // amber fill: a decision waits on you
	Work   Lane = "work"   // blue words: busy
	Stall  Lane = "stall"  // red fill: stopped, and a press fixes it
	OK     Lane = "ok"     // green words: done, or passing
	Notice Lane = "notice" // red words, no fill: worth knowing, nothing to press
	Warn   Lane = "warn"   // amber words, no fill: close to a limit
)

// Kind is a key's layout.
type Kind int

// The kinds of key.
const (
	Tile    Kind = iota // an icon or a picture, words and a bottom line: a button
	Count               // a number set large (Words), with what it counts as the bottom line (State)
	Label               // words on black with no box: information, not a button
	Picture             // a picture across the whole key (Image or Frames), and nothing else
)

// Mark is what a key's corner says a tap opens.
type Mark string

// The corner marks.
const (
	NoMark   Mark = ""
	MarkPage Mark = "page" // a chevron: a page of keys on the deck
	MarkOut  Mark = "out"  // an arrow: something on the Mac, such as a web page or an app
)

// Face is what a key shows.
type Face struct {
	Kind Kind   `json:"kind,omitempty"`
	Icon string `json:"icon,omitempty"` // an icon's name (Icons lists them); "" for none
	// Image is a picture: a file (~ is your home), an https address (fetched once with curl, and kept), or a data:
	// address with the picture in it (data:image/png;base64,...), best kept small. PNG, JPEG or GIF: an animated GIF
	// plays at its own speed. A Tile shows it where its icon would go, a Picture key across the whole key.
	Image string `json:"image,omitempty"`
	// Frames are pictures shown in turn, Fps a second (1 to 60; 10 when 0), looping: an animation made in code. Each
	// is an address as Image takes; files suit more than a few. They take Image's place.
	Frames []string `json:"frames,omitempty"`
	Fps    int      `json:"fps,omitempty"`
	Words  string   `json:"words,omitempty"` // the key's words: two lines at most; the deck picks the size and never cuts a word
	State  string   `json:"state,omitempty"` // the bottom line
	Lane   Lane     `json:"lane,omitempty"`  // the key's colour, which always means a state; "" is Quiet
	Mark   Mark     `json:"mark,omitempty"`
	Dim    bool     `json:"dim,omitempty"`  // seen, or not for now: drawn at about half brightness
	Spin   bool     `json:"spin,omitempty"` // the icon turns once a second: something is running
}

// Key is one key: what it shows, what a tap and a hold do, and what it is.
type Key struct {
	Face Face `json:"face"`
	// Tap is what a short press does: Open, Copy or GoTo. A tap never changes anything outside the deck; an action of
	// effect Do on a tap is refused.
	Tap *Action `json:"tap,omitempty"`
	// Hold is what a press held for HoldFor does: it may change something (an action of effect Do).
	Hold *Action `json:"hold,omitempty"`
	// HoldFor is how long a hold takes: 0 is one second, and 5 seconds is the most. In JSON it is holdMs, in
	// milliseconds.
	HoldFor time.Duration `json:"-"`
	// NoHold, on a key with no Hold where a hold is what you would try, is why a hold does nothing now: a press held
	// past a tap shows it and does nothing, where it would otherwise fire the tap. A short tap still fires.
	NoHold *Refusal `json:"noHold,omitempty"`
	// ID names what the key is about, unique on its page. When the key in a place gets another ID, the deck counts it as
	// new, and it ignores presses for a moment, so a press meant for the old key never acts on the new one.
	ID string `json:"id,omitempty"`
}

// Action is what a press does. Make one with Open, Copy, GoTo or Run.
type Action struct {
	Kind  string `json:"kind"`            // what it does: the deck's own (open, copy, page) or a kind you registered
	Link  string `json:"link,omitempty"`  // open: an https address
	Text  string `json:"text,omitempty"`  // copy: the text. Your own kinds may use it.
	Page  string `json:"page,omitempty"`  // page: the page's name
	ID    string `json:"id,omitempty"`    // page: which one, for a page that shows one of many things. Your own kinds may use it.
	Label string `json:"label,omitempty"` // a few words for the deck's log of what it did
}

// The deck's own kinds of action, which RegisterAction refuses.
const (
	kindOpen = "open"
	kindCopy = "copy"
	kindPage = "page"
)

// Open opens an https address in the browser your settings name.
func Open(link, label string) *Action { return &Action{Kind: kindOpen, Link: link, Label: label} }

// Copy puts text on the clipboard.
func Copy(text, label string) *Action { return &Action{Kind: kindCopy, Text: text, Label: label} }

// GoTo opens a page on the deck: one your package registered, or one of the deck's own (home, more).
func GoTo(page, id string) *Action { return &Action{Kind: kindPage, Page: page, ID: id, Label: page} }

// Run runs an action of a kind your package registered (RegisterAction), with id and text for it to read.
func Run(kind, id, text, label string) *Action {
	return &Action{Kind: kind, ID: id, Text: text, Label: label}
}

// Refusal is why a hold cannot go now: a word in red, and why under it.
type Refusal struct {
	Word string `json:"word"`          // CAN'T MERGE
	Why  string `json:"why,omitempty"` // NEEDS A REVIEW
}

// Outcome is what an action did: whether it worked, a word for the key (DONE, SENT, FAILED: empty is fine when it
// worked), and lines to show on the key for a moment.
type Outcome struct {
	OK    bool     `json:"ok"`
	Word  string   `json:"word,omitempty"`
	Lines []string `json:"lines,omitempty"`
}

// Effect is how far an action reaches. In JSON it is "go" or "do".
type Effect int

// The effects.
const (
	// Go brings something forward or puts something on the clipboard: a tap may do it.
	Go Effect = iota + 1
	// Do changes something outside the Mac or in another program: only a completed hold does it, with a receipt
	// written first, and a dry run (deckd preview) only says what it would do.
	Do
)

// Env is what an action may use.
type Env struct {
	// DryRun is true in deckd preview, unless it was started with -live: say what you would do, and do nothing.
	DryRun bool
	// Run runs a program without a shell and returns what it printed. Name it by its full path: the Stream Deck app
	// starts deckd with a short PATH.
	Run func(ctx context.Context, name string, args ...string) ([]byte, error)
}

// State is what a key may read: the time, the page on show, the chats, the pull requests and what sources published.
// Its lists and map are new for each call. The values in Data are what the sources published, shared with every key:
// read them, and leave them as they are. An extension in another language gets it without Now and Data.
type State struct {
	Now          time.Time      `json:"-"`
	Page         string         `json:"page"`                   // the page on show: "home", or a page's name
	ID           string         `json:"id,omitempty"`           // which one, for a page that shows one of many things
	Chats        []Chat         `json:"chats,omitempty"`        // in JSON, left out when empty or not subscribed to
	PullRequests []PullRequest  `json:"pullRequests,omitempty"` // likewise
	Data         map[string]any `json:"-"`                      // what each source published last, by the source's name
}

// Chat is a Claude Code chat the deck sees.
type Chat struct {
	Name   string    `json:"name"`           // as the deck names it on its key
	State  string    `json:"state"`          // what it waits for or does: ANSWER?, YOUR TURN, WORKING...
	Lane   Lane      `json:"lane"`           // what its key's colour says
	Since  time.Time `json:"since"`          // since when
	Folder string    `json:"folder"`         // where it runs
	Repo   string    `json:"repo,omitempty"` // its repository's name, when it runs in one
}

// PullRequest is one of the pull requests the deck reads.
type PullRequest struct {
	Repo   string `json:"repo"` // owner/name
	Number int    `json:"number"`
	Title  string `json:"title"`
	Link   string `json:"link"`
	Open   bool   `json:"open"`             // not merged or closed
	Checks string `json:"checks"`           // pass, fail, pending or none
	Review string `json:"review,omitempty"` // APPROVED, CHANGES_REQUESTED, REVIEW_REQUIRED or ""
	Ready  bool   `json:"ready"`            // nothing stands in the way of merging it
}
