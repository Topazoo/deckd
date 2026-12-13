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
	"strconv"
	"time"
)

// Key is one key: what it shows, and what a press does.
type Key struct {
	Title     string     // its words: two lines at most; deckd picks the size and never cuts a word
	Subtitle  string     // the bottom line
	Icon      string     // one of deckd's icons by name (Icons lists them)
	Image     string     // a picture where the icon goes: a file (~/ is your home), an https address or ImageOf's address
	Animation *Animation // pictures shown in turn where the icon goes, played by deckd; it takes Image's place
	Style     Style      // Button (the default), Number, Note, Picture, Meter, Dial or Levels
	Status    Status     // the key's colour, which always means a state: Idle (the default), YourTurn, Busy...
	Dim       bool       // drawn at about half brightness: seen, or not for now
	Spin      bool       // its icon turns: something is running

	// A gauge: a Meter's or a Dial's, or a Button's ring round its edge. deckd eases it from one value to the next,
	// so one that changes in steps still moves smoothly.
	Progress *float64 // how far along, from 0 to 1 (Share makes one); nil for none
	Loading  bool     // how far is not known: a stretch slides along the bar or arc, or travels round a button's edge
	Reading  string   // a Meter's or a Dial's words set large in place of the percent ("1.2 GB")
	Bars     []Bar    // a Meter's rows, in place of its reading and bar: two at most
	WarnAt   float64  // the gauge turns amber at or above this, from 0 to 1; 0 for never
	AlertAt  float64  // and red at or above this
	// Colors are the gauge's own colours, "#rrggbb", from empty to full (bottom to top on Levels), blended, in place of
	// its Status's colour: one is its colour; Spectrum runs green to red, as an equalizer's. WarnAt and AlertAt win.
	Colors   []string
	Levels   []float64 // a Levels key's bars, each from 0 to 1, left to right across the key or the block it fills
	Segments bool      // Levels: each bar stacked of blocks, lit to its height, as an LED meter's
	Peaks    bool      // Levels: a cap at each bar's recent highest, which deckd holds and lets fall

	Opens   Opening       // a tap opens this page (with its chevron in the corner)
	Link    string        // a tap opens this https address (with an arrow in the corner)
	Copy    string        // a tap puts this text on the clipboard
	Chat    string        // a tap brings this chat's tab forward: the chat's ID, as Deck.Chats gives it
	OnPress func() string // a tap runs this; it may return a word the key shows for a moment, such as "ADDED"
	OnHold  func() string // a completed hold runs this: for anything that changes something. The key says HOLD 1 SECOND when Subtitle is empty
	// OnDoubleTap runs on two taps in a row, in place of OnPress twice; it may return a word, as OnPress does. A key
	// with one waits a moment after a tap to see whether a second comes, so its OnPress runs that much later.
	OnDoubleTap func() string
	HoldFor     time.Duration // how long the hold takes: one second when 0, five at most
	Answer      *Animation    // what a press that worked shows where the icon was, in place of deckd's check, with OnPress's word under it: one frame is a picture

	// ID names what the key is about, unique on its page; when empty deckd makes one from the title. When the key in a
	// place gets another ID, deckd ignores presses on it for a moment, so a press meant for the old key never acts on
	// the new one.
	ID string
}

// Animation is pictures shown in turn, Fps a second (1 to 120; 10 when 0), looping. deckd plays it, so it moves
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
	Meter   Style = "meter"   // a gauge: the title, the reading set large, a bar and the bottom line; or Bars in rows
	Dial    Style = "dial"    // a gauge on an arc: the reading in its middle, the title under it
	// Levels is vertical bars on black (Levels): in one key, or across a block of keys when a layout names the key
	// over a rectangle of places (an equalizer, a tall volume bar).
	Levels Style = "levels"
	// Logo is a button whose picture (Image) or Icon is the point: drawn large, about 96 px, with the title as one
	// line under it, on the key's own background, so its colour still means its state.
	Logo Style = "logo"
)

// Bar is one row of a Meter: what it measures, how full it is from 0 to 1, the words in place of its percent, and its
// own colour, which a Status names (Done green, Warning amber, Alert red; Idle the key's).
type Bar struct {
	Label    string
	Progress float64
	Reading  string
	Status   Status
}

// Share is a Key's Progress: how far along, from 0 to 1.
func Share(v float64) *float64 { return &v }

// Spectrum is an equalizer's colours from the bottom up, green to red, for a gauge's Colors.
var Spectrum = []string{"#22b83a", "#9ccc1e", "#f2c21c", "#f07a1a", "#e8321e"}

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
	Stay     bool // stays on show until a press leaves it (a dashboard, a timer), where a page goes home a minute after the last press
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

// Deck is what a key may read of what deckd sees, as it draws: the same values deckd's own keys are drawn from.
type Deck struct {
	Now          time.Time
	Page         string // the page on show: "home", or a page's name
	Chats        []Chat
	WaitingChats []Chat // the chats that wait on you
	PullRequests []PullRequest
	Commands     []Command            // the commands chats offered you, newest chat first
	Usage        Limits               // how much of Claude's limits is used
	AWS          AWSSignIn            // the AWS sign-in
	Call         Call                 // the Zoom, Meet or Teams call you are in
	Granola      GranolaApp           // the Granola meeting notes app
	Slack        SlackApp             // the Slack app
	Badges       map[string]DockBadge // the Dock badges of the apps the deck has keys for, by the app's name
	Tabs         []Tab                // the browser tabs deckd sees
	Meetings     []Meeting            // the next day's meetings from the calendar feed, declined ones left out
	Mac          Mac                  // the Mac's own microphone and sleep
	Data         map[string]any       // what each Source published last, by its name
}

// Chat is a Claude Code chat deckd sees.
type Chat struct {
	ID      string    // the chat's own id, which stays as long as the chat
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

// Command is a command a chat offered you (a line of its reply starting with "! "), as COMMANDS lists it.
type Command struct {
	ID    string // the same while the chat offers it
	Chat  string // the chat's ID
	Kind  string // merge, apply, approve, deploy, release, sso, script, command, deployment or batch (docs/protocol.md)
	Verb  string // what deckd's key says it does: MERGE, APPLY, RUN...
	Text  string // the command, without the "! "
	Ready bool   // deckd's checks pass: a hold on its key would run it now
	Why   string // when not ready, what stops it: NEEDS A REVIEW...
}

// Limits is how much of Claude's limits is used, in percent. A limit not read yet, or whose reset time has passed
// (until new figures come, as on deckd's own key), is nil.
type Limits struct {
	FiveHour       *int
	FiveHourResets time.Time
	Week           *int
	WeekResets     time.Time
}

// AWSSignIn is the AWS sign-in.
type AWSSignIn struct {
	SignedIn bool
	Until    time.Time // when the sign-in ends
	Unsure   bool      // it ended, and AWS could not be asked whether it still works (offline, say)
}

// Call is the Zoom, Meet or Teams call you are in, as deckd reads it.
type Call struct {
	App      string    // zoom, meet or teams; "" when there is no call
	InCall   bool      // in the call itself, not a waiting room: deckd shows its keys
	Link     string    // meet and teams: the call page's address
	Mic      string    // on or off; "" when deckd cannot tell
	Camera   string    // likewise
	Hand     string    // up or down; "" when the call shows no hand
	Sharing  string    // zoom: on or off; "" when deckd cannot tell
	CanLeave bool      // the call shows a way to leave
	Since    time.Time // when deckd first saw it
	Problem  string    // what keeps deckd from reading it: ASKING, ACCESSIBILITY, ALLOW, NO MENU or FAILED
}

// GranolaApp is the Granola meeting notes app.
type GranolaApp struct {
	Installed bool
	CanTell   bool // this Mac can say whether it records (macOS 14.2 and later)
	Recording bool // one of its processes takes audio input
	Since     time.Time
}

// DockBadge is what an app shows on its Dock icon. deckd reads it for the apps it has keys for: the settings' apps and
// app:<name> keys.
type DockBadge struct {
	Running bool
	Label   string // a count, "•", or "" for none
}

// Count is the badge's number: 0 for none or a dot.
func (b DockBadge) Count() int {
	n, err := strconv.Atoi(b.Label)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// SlackApp is the Slack app.
type SlackApp struct {
	Running bool
	Badge   string // its Dock badge: a count, "•", or "" for none
}

// Tab is a browser tab deckd sees.
type Tab struct {
	Browser string // as deckd's settings name it: Dia, Google Chrome...
	ID      string
	Title   string
	Link    string
	Front   bool // the tab you are looking at
	Pinned  bool
}

// Meeting is one of the next day's meetings from deckd's calendar feed.
type Meeting struct {
	Title      string
	Start, End time.Time
	Link       string // its Meet, Zoom or Teams link
}

// Mac is the Mac's own microphone and sleep.
type Mac struct {
	MicKnown   bool      // the microphone's level has been read
	MicMuted   bool      // its level is zero: no app hears you
	AwakeUntil time.Time // kept awake (KEEP AWAKE) until then; zero when it may sleep
}

// Outcome is what a press did, as Press reports it: whether it worked, and the word the key showed.
type Outcome struct {
	OK   bool
	Word string
}
