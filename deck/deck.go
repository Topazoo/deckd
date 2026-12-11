// Package deck is how Go code adds keys and pages to deckd, declared the way the deck shows them. A Key is what one
// key shows and what a press does; a Page is a page's title and its keys; Tile puts a key on home and NewPage makes
// a page a key can open.
//
//	var counter = deck.NewPage("counter", func(d deck.Deck, _ deck.Args) deck.Page {
//		return deck.Page{Title: "COUNTER", Keys: []deck.Key{ // after BACK and the title, in order
//			{Title: "ADD ONE", Icon: "plus-circle", OnPress: add},
//			{Title: "RESET", Icon: "clock-counter-clockwise", OnHold: reset},
//		}}
//	})
//
//	func init() {
//		deck.Tile("count", func(d deck.Deck) deck.Key {
//			return deck.Key{Title: strconv.Itoa(count), Subtitle: "COUNTED", Style: deck.Number, Opens: counter}
//		})
//	}
//
// Build a deckd with your package in it: a main of your own that imports it and calls app.Main (EXTENDING.md).
// deckd's rules hold for every key: a tap never runs OnHold, OnHold runs only from a completed hold with a receipt
// written first, and in deckd preview no press runs your code. The libraries for other languages (sdk/) use the same
// names. This package is at v0: names may still change while deckd's own keys move onto it.
package deck

import (
	"time"
)

// Key is one key: what it shows, and what a press does.
type Key struct {
	Title     string     // its words: two lines at most; deckd picks the size and never cuts a word
	Subtitle  string     // the bottom line
	Icon      string     // one of deckd's icons by name (Icons lists them)
	Image     string     // a picture where the icon goes: a file (~/ is your home), an https address or ImageOf's address
	Animation *Animation // pictures shown in turn where the icon goes, played by deckd; it takes Image's place
	Style     Style      // Button (the default), Number, Note or Picture
	Status    Status     // the key's colour, which always means a state: Idle (the default), YourTurn, Busy...
	Dim       bool       // drawn at about half brightness: seen, or not for now
	Spin      bool       // its icon turns: something is running

	Opens   Opening       // a tap opens this page (with its chevron in the corner)
	Link    string        // a tap opens this https address (with an arrow in the corner)
	Copy    string        // a tap puts this text on the clipboard
	OnPress func() string // a tap runs this; it may return a word the key shows for a moment, such as "ADDED"
	OnHold  func() string // a completed hold runs this: for anything that changes something. The key says HOLD 1 SECOND when Subtitle is empty
	HoldFor time.Duration // how long the hold takes: one second when 0, five at most

	// ID names what the key is about, unique on its page; when empty deckd makes one from the title. When the key in a
	// place gets another ID, deckd ignores presses on it for a moment, so a press meant for the old key never acts on
	// the new one.
	ID string
}

// Animation is pictures shown in turn, Fps a second (1 to 60; 10 when 0), looping. deckd plays it, so it moves
// smoothly however slowly the code that made it runs. Each frame is an address as Key.Image takes.
type Animation struct {
	Frames []string
	Fps    int
}

// Style is how a key is laid out.
type Style string

// The styles.
const (
	Button  Style = ""        // an icon or a picture, the title and the bottom line, in a box: a button
	Number  Style = "number"  // the title set large, with what it counts as the bottom line
	Note    Style = "note"    // words on black with no box: information, not a button
	Picture Style = "picture" // a picture or an animation across the whole key, and nothing else
)

// Status is a key's colour, which always means a state.
type Status string

// The statuses, as the README's table shows them.
const (
	Idle     Status = ""          // grey: nothing for you now
	YourTurn Status = "your-turn" // amber: your move
	Decide   Status = "decide"    // amber: a decision waits on you
	Busy     Status = "busy"      // blue words: working
	Stuck    Status = "stuck"     // red: stopped, and a press fixes it
	Done     Status = "done"      // green words: done, or passing
	Alert    Status = "alert"     // red words: worth knowing, nothing to press
	Warning  Status = "warning"   // amber words: close to a limit
)

// Page is what a page shows: its title (on the key after BACK), the line under it, and its keys after those two, in
// order. deckd adds NEXT when they do not fit.
type Page struct {
	Title    string
	Subtitle string
	Keys     []Key
}

// Args are what a page is opened for: week.With(deck.Args{"city": "north"}) opens the week page for one city, and
// its draw function gets them.
type Args map[string]string

// Opening is a page a key opens: what NewPage returns, or that With arguments. The zero Opening opens nothing.
type Opening struct {
	page string
	args Args
}

// With is the page opened for args.
func (o Opening) With(args Args) Opening { return Opening{page: o.page, args: args} }

// Page is the name of the page it opens: "" for none.
func (o Opening) Page() string { return o.page }

// Deck is what a key may read of what deckd sees, as it draws.
type Deck struct {
	Now          time.Time
	Page         string // the page on show: "home", or a page's name
	Chats        []Chat
	WaitingChats []Chat // the chats that wait on you
	PullRequests []PullRequest
	Data         map[string]any // what each Source published last, by its name
}

// Chat is a Claude Code chat deckd sees.
type Chat struct {
	Name    string    // as deckd names it on its key
	State   string    // what it waits for or does: ANSWER?, YOUR TURN, WORKING...
	Status  Status    // what its key's colour says
	Waiting bool      // it waits on you
	Since   time.Time // since when
	Folder  string    // where it runs
	Repo    string    // its repository's name, when it runs in one
}

// PullRequest is one of the pull requests deckd reads.
type PullRequest struct {
	Repo   string // owner/name
	Number int
	Title  string
	Link   string
	Open   bool   // not merged or closed
	Checks string // pass, fail, pending or none
	Review string // APPROVED, CHANGES_REQUESTED, REVIEW_REQUIRED or ""
	Ready  bool   // nothing stands in the way of merging it
}

// Outcome is what a press did, as Press reports it: whether it worked, and the word the key showed.
type Outcome struct {
	OK   bool
	Word string
}
