// Package face is the contract between layout and render: what one key shows, as data. Layout decides what goes on
// each of the 15 keys; render draws a Key to a 144x144 PNG and reports anything that would not fit. Nothing here
// knows about sessions, GitHub or the Stream Deck.
package face

import (
	"github.com/topazoo/deckd/internal/easel"
	"time"
)

// Lane is the state colour of a key. Colour is used only for state:
// amber your turn, orange a decision (with a frame), blue working, red stalled, green done, grey quiet.
type Lane string

const (
	None   Lane = ""
	Turn   Lane = "turn"
	Decide Lane = "decide"
	Work   Lane = "work"
	Stall  Lane = "stall"
	OK     Lane = "ok"
	Quiet  Lane = "quiet"
	Notice Lane = "notice" // nothing to press, worth knowing (the Claude limit): red words, no fill
	Warn   Lane = "warn"   // nothing to press, close to a limit: amber words and bar, no fill (amber fill means your move)
)

// Kind picks the key's layout.
type Kind int

const (
	Blank   Kind = iota
	Session      // a Claude session: header (repo), name (1-2 lines), state word, wait edge
	Gate         // a command only you run: verb, PR ref, repo, check pips or a refusal word
	Usage        // weekly percent with its reset, or the countdown while sessions are parked by a limit
	Object       // anything in a session's world (PR, link, file, thread, ticket) or a verb
	Option       // one option of a question: number, label, recommended ring, chosen fill
	Text         // up to 4 lines of running text (a recap spread over several keys)
	Big          // a number or short word set large (GATES 3, NEXT), header and state word

	// The pages-and-menus design of 2026-12-08. Each is drawn full-bleed: amber fill needs you (Turn, Decide), red
	// fill is broken and a press fixes it (Stall), red words without a fill are a notice (Notice), amber words without a fill a
	// warning (Warn), blue is working, green is done or passed.
	Tile  // a button: Icon, Name (or Lines), State, Mark; Quote sets Name as a quoted title of up to 3 lines
	Chat  // a Claude Code chat: Name large, Age at the top, State; the bubble follows Lane; Badge replaces the spark
	Count // Name is the number, Lines (or State) what it counts; Dim when it is zero
	Meter // a gauge: Name its title, Reading (or Pct's percent) set large over a bar, or Bars in rows; State the bottom line
	Flat  // information, not a button: Name or Lines on black, State small, Icon optional
	// Picture is one key's part of an image: Image is its address, Span the side of the square of keys it fills (a
	// gallery's), or Wide and Tall the block it stands across (a picture key named over a rectangle), Col and Row this
	// key's place in it. The image is drawn across the gaps between keys, which hide what falls under them, as on the
	// device.
	Picture
	// Dial is a gauge drawn as an arc round three quarters of a circle: Pct (or Loading) along it, Reading (or Pct's
	// percent) in its middle, Name in the gap under it.
	Dial
	// Levels is vertical bars on black, one per value of Levels, standing across a block of keys Wide by Tall (an
	// equalizer, a tall volume bar): Col and Row are this key's place in the block, and the bars are drawn across the
	// gaps between keys, which hide what falls under them, as on the device. Name is a title on the block's top left
	// key, State a line under the bars on its bottom row.
	Levels
)

// AnimSpin turns a key's icon once a second: the circle of a running action. AnimPlay plays a Picture's animation at
// its own pace, as an animated GIF does. AnimSlide moves a Loading gauge's stretch along its bar, arc or frame, one
// pass a turn of Phase.
const (
	AnimSpin  = "spin"
	AnimPlay  = "play"
	AnimSlide = "slide"
	// AnimGlide marks a gauge still easing to its value (the deck sets its values each frame): it moves, with no Phase.
	AnimGlide = "glide"
	// AnimAnswer draws a success's check in its key, where the icon was, over AnswerDraw: Phase is the seconds since
	// the answer began. Once drawn, the key shows the whole check without motion.
	AnimAnswer = "answer"
)

// AnswerDraw is how long a success's check takes to draw itself in its key (AnimAnswer).
const AnswerDraw = 250 * time.Millisecond

// Corner marks: what a press on a key opens.
const (
	MarkPage = "page" // a chevron: a page of keys on the deck
	MarkOut  = "out"  // an arrow: something on the Mac (a chat's tab, a web page)
)

// Pip is one check on a gate key: CI, approval, Review Bot. OK nil means not known yet (hollow).
type Pip struct {
	Name string
	OK   *bool
}

// Diagram describes only the part of the graph inside one physical key.
// A wire runs from the node or one edge of the key to another edge or node.
type Diagram struct {
	Kind  string
	Trace TraceStyle
	Value string
	Child bool
	Wires []Wire
}

type Port uint8

const (
	NodePort Port = iota
	EastPort
	WestPort
	NorthPort
	SouthPort
)

// TraceStyle distinguishes an unfiltered graph from the selected path
// and from the quieter branches outside it. A node's state stays independent.
type TraceStyle uint8

const (
	TraceNone TraceStyle = iota
	TracePath
	TraceOther
)

type Wire struct {
	Trace    TraceStyle
	From, To Port
	Lane     Lane
}

// Key is everything one key shows. Fields a Kind does not use are ignored.
type Key struct {
	Ink []easel.Mark `json:",omitempty"`
	// Console selects the compact hardware typography and instrument artwork.
	Console  bool     `json:",omitempty"`
	Diagram  *Diagram `json:",omitempty"`
	Overview bool     `json:",omitempty"` // home uses one large readout per console tile
	Pressed  bool     `json:",omitempty"`
	HoldHint bool     `json:",omitempty"`
	Stack    []string `json:",omitempty"`
	Dock     bool     `json:",omitempty"`
	Kind     Kind

	Head          string // small top-left header (repo, kind word); dropped if it does not fit beside HeadRight
	HeadRight     string // small top-right text (age, "bot ✓")
	HeadRightLane Lane

	Name  string   // main text; render packs it into at most 2 lines at 31, 28 or 25 px, never cutting a word
	Lines []string // Text kind: lines already broken by the caller; Name is ignored when Lines is set
	State string   // bottom state word, at most about 10 capitals at 21 px
	Lane  Lane

	Framed   bool     // a decision: frame in the lane colour
	WaitMin  *float64 // minutes waited for you; drawn as the bottom edge on the author's measured curve (2.1, 6.4, 27 min)
	StaleMin *int     // minutes since the key's data was read, when overdue: hatched, grey, "UNSURE"
	Busy     bool     // a small dot: the session is working right now

	// Gate
	Verb    string
	Ref     string
	Pips    []Pip
	Refusal string

	// Usage
	Bars    []Bar // Meter: one labelled row and bar per limit, each always in its own place; replaces the big number
	Pct     *int
	Resets  string
	Limited int
	BackIn  string

	// Gauges: Meter, Dial, Levels, and a Tile's Progress. Pct (above) is how full a Meter or a Dial is.
	Reading string // Meter, Dial: the words set large in place of Pct's percent ("1.2 GB", "3/8")
	Loading bool   // Meter, Dial, Tile: how far is not known: a stretch of the bar, arc or frame moves (AnimSlide)
	// SlidePhase is where a Loading gauge's stretch is, 0 to 1 a turn, which the deck sets as it draws each frame: a phase
	// of its own, so a picture on the same key keeps its Phase.
	SlidePhase float64
	Progress   *float64 // Tile: how far along, 0 to 1, drawn round the key's frame from the top centre, clockwise
	// WarnAt and AlertAt are levels from 0 to 1 a gauge turns amber, then red, at or above; 0 is none. A Meter's,
	// Dial's or ring's whole gauge turns; a Levels bar turns only above them, as a VU meter's does.
	WarnAt, AlertAt float64
	// Colors are a gauge's own colours, "#rrggbb", from empty (or the bottom) to full (or the top), in place of the
	// key's: one is the gauge's colour; more are blended, so a Meter, a Dial or a ring takes the colour at its value
	// and a Levels bar the colour at each height (green to red, as an equalizer's). WarnAt and AlertAt win over them,
	// since they say a limit is near.
	Colors []string
	// Levels: the bars' heights from 0 to 1, left to right across the block; Peaks, when given, a short cap at each
	// bar's recent highest; Segments draws each bar as stacked blocks, lit up to its height and dim above it, as an LED
	// meter does. Wide and Tall are the block's size in keys, 1 when left out. HoldPeaks asks the deck to keep Peaks
	// itself: each bar's highest, held a moment, then falling.
	Levels, Peaks []float64
	Segments      bool
	HoldPeaks     bool
	Wide, Tall    int

	// Option
	N      int
	Rec    bool
	Chosen bool

	// Tile, Chat, Count, Meter, Flat
	Icon  string // an icon of package render (render.Icons lists them)
	Mark  string // MarkPage or MarkOut; empty for a key a press does nothing on, or does on the key itself (a hold)
	Age   string // Chat: how long it has been in its state ("1H", "9M"), drawn at the top
	Badge string // Chat: a small icon in place of the spark (a plus for a new chat)
	Quote bool   // Tile: Name is a title, drawn in quotes on up to 3 lines
	Logo  bool   // a Tile's picture (or icon) large, about 96 px, with Name as one line under it; no State
	Title bool   // Flat: the page's title, drawn as a heading: large words with a rule under them, no icon
	// Subject is what the key acts on, shown under a passing word (MERGED, API SPEC #640); empty: the key's Name.
	Subject string

	// StateLane is the colour of the small line under the label on a Count ("1 FAILING" in red) and on a quiet Tile
	// (MORE's HOLD TO UNMUTE MIC in amber). None keeps the key's own colour.
	StateLane Lane

	// States any kind can be in.
	Dim    bool     // seen, or its tab is in front: everything drawn at about half brightness
	Away   bool     // the away face: only the lane colour as a plain glyph at low brightness, no text
	Ring   *float64 // a countdown ring around the key, 1 full to 0 empty (the 60 s signing window)
	Bright bool     // Big keys: the word in full ink without a frame (SYSTEM's minute, NEXT's need)
	Tick   int      // a small square in the top-right corner that steps between two places (1, 2) while the deck reads well; 0 for none

	// Motion. Anim names a motion the deck draws on the key frame by frame: AnimSpin turns its icon (an action
	// running), AnimPlay plays a Picture's own animation. Phase is where the motion is, which the deck sets as it draws
	// each frame: from 0 up to 1 of a turn for AnimSpin, seconds since it began for AnimPlay. Fps is how many frames a
	// second the key moves at; 0 is the settings' frameRate.
	Anim  string
	Phase float64
	Fps   int

	// AnswerPicture says Image is a press's own answer (an extension's), standing where the icon was in place of the
	// deck's check; Phase is then the seconds since the answer began, so it plays from its first frame.
	AnswerPicture bool

	// Image, Span, Col and Row place a Picture key's part of its image.
	Image          string
	Span, Col, Row int

	// Overlays drawn on top of any kind.
	HoldFill  float64 // 0..1 while the key is held: fills from the bottom with "HOLD"
	HoldWord  string  // what the hold does, drawn under KEEP HOLDING as TO SET ASIDE, on a key whose words do not say it
	Flash     string  // a word shown briefly after a press (SENT, MERGED, FAILED)
	FlashOK   bool
	FlashBusy bool // the action is under way (MERGING): drawn with a turning ring, neither done nor failed
}

// Bar is one row on a Meter key: its name, the share used, and whether it is near the limit (amber). Reading is
// drawn in place of the percent; Lane colours the row's figure and bar (Warn amber, Notice red) as Warn does.
type Bar struct {
	Label   string
	Pct     int
	Warn    bool
	Reading string
	Lane    Lane
}

// Overflow records text that did not fit where it was meant to go. A render with any overflow is a failed render
// in tests; on the device the key still draws, with the text left out rather than cut.
type Overflow struct {
	Where string
	Text  string
	Size  float64
	Over  float64
}
