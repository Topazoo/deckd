// Package wire is a key as the extension protocol carries it (docs/protocol.md): its face, what a tap and a hold do,
// and the state a key may read, as JSON, with the registries that put such keys on the deck. The host decodes an
// extension's keys into these types, and package deck builds its own keys on them; neither a Go extension nor one in
// another language uses it directly.
//
// It is a small vocabulary on purpose, mapped onto deckd's own types (face, layout, actions), so the way deckd draws
// and runs keys can change without changing the protocol. The deck's rules hold for every key whatever it asks: a
// tap never changes anything, a change happens only after a completed hold, and a receipt is written first.
package wire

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
	// Meter is a gauge: its title (Words) top left, the reading set large (Reading, else Progress as a percent), a bar
	// under it, and the bottom line (State); or Bars, in up to two rows.
	Meter
	Dial   // a gauge on an arc of three quarters of a circle: the reading in its middle, the title (Words) under it
	Levels // vertical bars on black (Levels), in one key or across the block of keys its id fills in a layout
	Logo   // a picture (Image) or an icon set large, about 96 px, with the words (Words) as one line under it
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
	// Frames are pictures shown in turn, Fps a second (1 to 120; 10 when 0), looping: an animation made in code. Each
	// is an address as Image takes; files suit more than a few. They take Image's place.
	Frames []string `json:"frames,omitempty"`
	Fps    int      `json:"fps,omitempty"`
	Words  string   `json:"words,omitempty"` // the key's words: two lines at most; the deck picks the size and never cuts a word
	State  string   `json:"state,omitempty"` // the bottom line
	Lane   Lane     `json:"lane,omitempty"`  // the key's colour, which always means a state; "" is Quiet
	Mark   Mark     `json:"mark,omitempty"`
	Dim    bool     `json:"dim,omitempty"`  // seen, or not for now: drawn at about half brightness
	Spin   bool     `json:"spin,omitempty"` // the icon turns once a second: something is running

	// Progress is how far along a Meter, a Dial or a Tile is, from 0 to 1 (a Tile draws it round its edge), or
	// Loading while it cannot tell: a stretch slides along the bar or arc, or travels round the edge. deckd eases a
	// gauge from one value to the next, so one that changes in steps still moves smoothly.
	Progress *Progress `json:"progress,omitempty"`
	Reading  string    `json:"reading,omitempty"` // a Meter's or a Dial's words set large in place of the percent ("1.2 GB")
	Bars     []Bar     `json:"bars,omitempty"`    // a Meter's rows, in place of its reading and bar: at most 2
	// WarnAt and AlertAt are levels from 0 to 1 a gauge turns amber, then red, at or above; 0 is none. A Levels bar
	// turns only above them, as a VU meter's does.
	WarnAt  float64 `json:"warnAt,omitempty"`
	AlertAt float64 `json:"alertAt,omitempty"`
	// Colors are a gauge's own colours, "#rrggbb", from empty (or the bottom) to full (or the top), in place of its
	// lane's: one is its colour; more are blended, by value on a Meter, a Dial or a ring, and by height on Levels
	// (green to red, as an equalizer's). WarnAt and AlertAt win over them. At most 8.
	Colors []string `json:"colors,omitempty"`
	// Levels are the Levels bars' heights from 0 to 1, left to right across the key or its block: at most 64.
	Levels   []float64 `json:"levels,omitempty"`
	Segments bool      `json:"segments,omitempty"` // Levels: each bar stacked of blocks, lit to its height, as an LED meter's
	Peaks    bool      `json:"peaks,omitempty"`    // Levels: a cap at each bar's recent highest, which deckd holds and lets fall
}

// Progress is a gauge's share done, from 0 to 1, or Loading. In JSON it is a number, or "loading"; a number outside 0
// to 1 is taken as the nearer end.
type Progress struct {
	Share   float64
	Loading bool
}

// Bar is one row of a Meter: what it measures, how full it is from 0 to 1, the words in place of its percent, and the
// row's own colour, which a lane names (ok green, warn amber, notice red).
type Bar struct {
	Label    string  `json:"label"`
	Progress float64 `json:"progress"`
	Reading  string  `json:"reading,omitempty"`
	Lane     Lane    `json:"lane,omitempty"`
}

// Key is one key: what it shows, what a tap and a hold do, and what it is.
type Key struct {
	Face Face `json:"face"`
	// Tap is what a short press does: Open, Copy or GoTo. A tap never changes anything outside the deck; an action of
	// effect Do on a tap is refused.
	Tap *Action `json:"tap,omitempty"`
	// Hold is what a press held for HoldFor does: it may change something (an action of effect Do).
	Hold *Action `json:"hold,omitempty"`
	// DoubleTap is what two taps in a row do, in place of Tap twice: a tap, so it never changes anything outside the
	// deck. A key with one waits DoubleWait after a tap to see whether a second comes; others fire at once.
	DoubleTap *Action `json:"doubleTap,omitempty"`
	// HoldFor is how long a hold takes: 0 is one second, and 5 seconds is the most. In JSON it is holdMs, in
	// milliseconds.
	HoldFor time.Duration `json:"-"`
	// NoHold, on a key with no Hold where a hold is what you would try, is why a hold does nothing now: a press held
	// past a tap shows it and does nothing, where it would otherwise fire the tap. A short tap still fires.
	NoHold *Refusal `json:"noHold,omitempty"`
	// ID names what the key is about, unique on its page. When the key in a place gets another ID, the deck counts it as
	// new, and it ignores presses for a moment, so a press meant for the old key never acts on the new one.
	ID string `json:"id,omitempty"`
	// Answer is what a press that worked shows where the key's icon was, in place of deckd's check, with the press's
	// word, if any, on its bottom line: a picture, or frames deckd plays from the first, for AnswerFor.
	Answer *Answer `json:"answer,omitempty"`
}

// Answer is a key's own answer to a press that worked: a picture (Image) or an animation (Frames at Fps, 1 to 120, 10
// when 0), each an address as Face.Image takes.
type Answer struct {
	Image  string   `json:"image,omitempty"`
	Frames []string `json:"frames,omitempty"`
	Fps    int      `json:"fps,omitempty"`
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
	kindChat = "chat"
)

// Open opens an https address in the browser your settings name.
func Open(link, label string) *Action { return &Action{Kind: kindOpen, Link: link, Label: label} }

// Copy puts text on the clipboard.
func Copy(text, label string) *Action { return &Action{Kind: kindCopy, Text: text, Label: label} }

// RaiseChat brings a chat's tab forward, by the chat's ID: deckd finds the tab itself (customization review, S9).
func RaiseChat(id, label string) *Action { return &Action{Kind: kindChat, ID: id, Label: label} }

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

// State is what a key may read: the time, the page on show, what the deck reads (the same values its own keys are
// drawn from) and what sources published. Its lists and map are new for each call. The values in Data are what the
// sources published, shared with every key: read them, and leave them as they are. An extension in another language
// gets it without Now and Data, and with only what it subscribed to (Subscriptions).
type State struct {
	Now          time.Time        `json:"-"`
	Page         string           `json:"page"`                   // the page on show: "home", or a page's name
	ID           string           `json:"id,omitempty"`           // which one, for a page that shows one of many things
	Chats        []Chat           `json:"chats,omitempty"`        // in JSON, left out when empty or not subscribed to
	PullRequests []PullRequest    `json:"pullRequests,omitempty"` // likewise, and every list below
	Commands     []Command        `json:"commands,omitempty"`
	Usage        *Usage           `json:"usage,omitempty"` // in JSON, there when subscribed to, as is each below
	AWS          *AWS             `json:"aws,omitempty"`
	Call         *Call            `json:"call,omitempty"`
	Granola      *Granola         `json:"granola,omitempty"`
	Slack        *Slack           `json:"slack,omitempty"`
	Badges       map[string]Badge `json:"badges,omitempty"` // the Dock badges of the apps the deck has keys for
	Tabs         []Tab            `json:"tabs,omitempty"`
	Meetings     []Meeting        `json:"meetings,omitempty"`
	Mac          *Mac             `json:"mac,omitempty"`
	Data         map[string]any   `json:"-"` // what each source published last, by the source's name
}

// Subscriptions are the parts of State an extension in another language may subscribe to, by their JSON names.
var Subscriptions = []string{"chats", "pullRequests", "commands", "usage", "aws", "call", "granola", "slack", "badges",
	"tabs", "meetings", "mac"}

// Chat is a Claude Code chat the deck sees.
type Chat struct {
	ID     string    `json:"id"`             // the chat's own id, which stays as long as the chat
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

// Command is a command a chat offered you (a line of its reply starting with "! "), as COMMANDS lists it.
type Command struct {
	ID    string `json:"id"`            // stays the same while the chat offers it
	Chat  string `json:"chat"`          // the chat's id
	Kind  string `json:"kind"`          // merge, apply, approve, deploy, release, sso, script, command, deployment or batch (docs/protocol.md)
	Verb  string `json:"verb"`          // what the deck's key says it does: MERGE, APPLY, RUN...
	Text  string `json:"text"`          // the command, without the "! "
	Ready bool   `json:"ready"`         // the deck's checks pass: a hold on its key would run it now
	Why   string `json:"why,omitempty"` // when not ready, what stops it, as the key says: NEEDS A REVIEW...
}

// Usage is how much of Claude's limits is used, in percent. A limit whose reset time has passed is left out (null)
// until new figures come, as on the deck's own key.
type Usage struct {
	FiveHour       *int      `json:"fiveHour"`
	FiveHourResets time.Time `json:"fiveHourResets,omitzero"`
	Week           *int      `json:"week"`
	WeekResets     time.Time `json:"weekResets,omitzero"`
}

// AWS is the AWS sign-in.
type AWS struct {
	SignedIn bool      `json:"signedIn"`
	Until    time.Time `json:"until,omitzero"`   // when the sign-in ends
	Unsure   bool      `json:"unsure,omitempty"` // it ended, and AWS could not be asked whether it still works (offline, say)
}

// Call is the Zoom, Meet or Teams call you are in, as the deck reads it.
type Call struct {
	App      string    `json:"app"`               // zoom, meet or teams; "" when there is no call
	InCall   bool      `json:"inCall"`            // in the call itself, not a waiting room: the deck shows its keys
	Link     string    `json:"link,omitempty"`    // meet and teams: the call page's address
	Mic      string    `json:"mic"`               // on or off; "" when the deck cannot tell
	Camera   string    `json:"camera"`            // likewise
	Hand     string    `json:"hand"`              // up or down; "" when the call shows no hand
	Sharing  string    `json:"sharing"`           // zoom: on or off; "" when the deck cannot tell
	CanLeave bool      `json:"canLeave"`          // the call shows a way to leave
	Since    time.Time `json:"since,omitzero"`    // when the deck first saw it
	Problem  string    `json:"problem,omitempty"` // what keeps the deck from reading it: ASKING, ACCESSIBILITY, ALLOW, NO MENU or FAILED
}

// Granola is the Granola meeting notes app.
type Granola struct {
	Installed bool      `json:"installed"`
	CanTell   bool      `json:"canTell"`   // this Mac can say whether it records (macOS 14.2 and later)
	Recording bool      `json:"recording"` // one of its processes takes audio input
	Since     time.Time `json:"since,omitzero"`
}

// Badge is what an app shows on its Dock icon. deckd reads it for the apps it has keys for: the settings' apps and
// app:<name> keys.
type Badge struct {
	Running bool   `json:"running"`
	Label   string `json:"label"` // a count, "•", or "" for none
}

// Slack is the Slack app.
type Slack struct {
	Running bool   `json:"running"`
	Badge   string `json:"badge"` // its Dock badge: a count, "•", or "" for none
}

// Tab is a browser tab the deck sees.
type Tab struct {
	Browser string `json:"browser"` // as the settings name it: Dia, Google Chrome...
	ID      string `json:"id"`      // stays the same while the tab is open
	Title   string `json:"title"`
	Link    string `json:"link"`
	Front   bool   `json:"front"` // the tab you are looking at
	Pinned  bool   `json:"pinned,omitempty"`
}

// Meeting is one of the next day's meetings from the calendar feed, declined ones left out.
type Meeting struct {
	Title string    `json:"title"`
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
	Link  string    `json:"link,omitempty"` // its Meet, Zoom or Teams link
}

// Mac is the Mac's own microphone and sleep.
type Mac struct {
	MicKnown   bool      `json:"micKnown"`            // the microphone's level has been read
	MicMuted   bool      `json:"micMuted"`            // its level is zero: no app hears you
	AwakeUntil time.Time `json:"awakeUntil,omitzero"` // kept awake (KEEP AWAKE) until then
}
