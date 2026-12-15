package host

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"

	"github.com/topazoo/deckd/internal/layout"
	"github.com/topazoo/deckd/internal/wire"
)

// Protocol is the version of the extension protocol this deckd speaks. An extension answers initialize with the
// version it speaks, and deckd stops one that speaks another.
const Protocol = 1

const SDKVersion = "0.3.0"

type PagePolicy struct {
	OnCall string `json:"onCall,omitempty"`
}

// The methods, by who sends them.
const (
	// deckd to the extension
	mInitialize  = "initialize"  // a request: InitializeParams, answered with a Manifest
	mInitialized = "initialized" // a notification: deckd has the manifest; the extension's keys show from now
	mState       = "state"       // a notification: wire.State, when what it subscribed to changes
	mPageOpen    = "page/open"   // a notification: PageRef, one of its pages is on show
	mPageSuspend = "page/suspend"
	mPageResume  = "page/resume"
	mPageClose   = "page/close" // a notification: PageRef, that page is no longer on show
	mActionRun   = "action/run" // a request: ActionRun, answered with a wire.Outcome
	mShutdown    = "shutdown"   // a request with no params: deckd stops; answer, then exit when standard input closes
	// the extension to deckd
	mTilesSet = "tiles/set" // a notification: TilesSet, a tile's keys from now on
	mPageSet  = "page/set"  // a notification: PageSet, a page's keys from now on
)

// InitializeParams is what deckd sends first.
type InitializeParams struct {
	Capabilities []string        `json:"capabilities,omitempty"`
	Protocol     int             `json:"protocol"`           // the version deckd speaks
	Deckd        string          `json:"deckd"`              // deckd's version
	Name         string          `json:"name"`               // the extension's name in the settings: the prefix of its tiles
	Settings     json.RawMessage `json:"settings,omitempty"` // its settings object, as the settings file has it
	Tiles        []Places        `json:"tiles"`              // its tiles in the grid, with how many places each has
}

// Places is a tile of the extension in the grid and how many places the grid gives it.
type Places struct {
	Tile   string `json:"tile"`
	Places int    `json:"places"`
}

// Manifest is an extension's answer to initialize: what it adds.
type Manifest struct {
	SDKVersion    string                `json:"sdkVersion,omitempty"`
	PagePolicies  map[string]PagePolicy `json:"pagePolicies,omitempty"`
	PageLifecycle bool                  `json:"pageLifecycle,omitempty"`
	Protocol      int                   `json:"protocol"`            // the version it speaks
	Version       string                `json:"version,omitempty"`   // its own version, for deckd doctor
	Tiles         []string              `json:"tiles,omitempty"`     // its tiles: "now" is "<name>:now" in the grid
	More          []string              `json:"more,omitempty"`      // those of its tiles MORE lists, after MORE's own keys
	Pages         []string              `json:"pages,omitempty"`     // its pages, which its keys open with a page action
	Actions       []ActionSpec          `json:"actions,omitempty"`   // its kinds of action, each with its effect
	Subscribe     []string              `json:"subscribe,omitempty"` // what of the state it wants (wire.Subscriptions)
	// Layouts lay screens out in its code, as the settings' layouts do: "home", and its pages by their own names. The
	// settings' layout for a screen wins.
	Layouts map[string][][]string `json:"layouts,omitempty"`
	// Replaces puts its tiles in the spot of deckd's keys on the home deckd lays out: {"radar": "plans"}; "blank" is
	// the first empty spot. The settings' place, grid and layouts win.
	Replaces map[string]string `json:"replaces,omitempty"`
}

// ActionSpec is a kind of action and how far it reaches.
type ActionSpec struct {
	Kind   string      `json:"kind"`
	Effect wire.Effect `json:"effect"`
}

// TilesSet is a tile's keys, from now until the next.
type TilesSet struct {
	Tile string     `json:"tile"`
	Keys []wire.Key `json:"keys"`
}

// PageSet is a page's title, the line under it and its keys, for one id, from now until the next.
type PageSet struct {
	Page  string     `json:"page"`
	ID    string     `json:"id,omitempty"`
	Title string     `json:"title"`
	State string     `json:"state,omitempty"`
	Keys  []wire.Key `json:"keys"`
	// Stay keeps the page on show until a press leaves it, where a page goes home a minute after the last press: a
	// dashboard, a timer, a slideshow.
	Stay bool `json:"stay,omitempty"`
}

// PageRef names one of an extension's pages, for one id.
type PageRef struct {
	Page string `json:"page"`
	ID   string `json:"id,omitempty"`
}

// ActionRun is an action deckd asks the extension to run, after its own checks.
type ActionRun struct {
	Kind   string `json:"kind"`
	ID     string `json:"id,omitempty"`
	Text   string `json:"text,omitempty"`
	Label  string `json:"label,omitempty"`
	DryRun bool   `json:"dryRun"` // say what you would do, and do nothing
}

// partName is what a tile, page or kind of action may be called: it follows the extension's name and a colon.
var partName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// check says what is wrong with a manifest, or nil.
// ownKinds are deckd's own kinds of action, which an extension's keys use by these names and its own actions may not
// take.
var ownKinds = map[string]bool{"open": true, "copy": true, "page": true, "chat": true}

// unknownSubscriptions are the parts of the state the manifest asks for that this deckd does not have: a newer
// library asks for parts an older deckd lacks, and gets the rest, where the whole extension was refused.
func (m Manifest) unknownSubscriptions() []string {
	var out []string
	for _, s := range m.Subscribe {
		if !slices.Contains(wire.Subscriptions, s) {
			out = append(out, s)
		}
	}
	return out
}

func (m Manifest) check() error {
	if m.Protocol != Protocol {
		return fmt.Errorf("it speaks protocol %d, deckd speaks %d", m.Protocol, Protocol)
	}
	for _, list := range []struct {
		what  string
		names []string
	}{{"tile", m.Tiles}, {"page", m.Pages}, {"action", kindsOf(m.Actions)}} {
		seen := map[string]bool{}
		for _, n := range list.names {
			if !partName.MatchString(n) {
				return fmt.Errorf("%s %q: a name is lower-case letters, digits and dashes", list.what, n)
			}
			if seen[n] {
				return fmt.Errorf("%s %q: named twice", list.what, n)
			}
			if list.what == "action" && ownKinds[n] { // its keys' "open" would be deckd's, and never reach it
				return fmt.Errorf("action %q: the name is one of deckd's own (open, copy, page, chat)", n)
			}
			seen[n] = true
		}
	}
	for page, policy := range m.PagePolicies {
		if !slices.Contains(m.Pages, page) {
			return fmt.Errorf("pagePolicies %q: not one of its pages", page)
		}
		if policy.OnCall != "yield" {
			return fmt.Errorf("pagePolicies %q: onCall must be yield", page)
		}
	}
	for screen, rows := range m.Layouts {
		if screen != "home" && !slices.Contains(m.Pages, screen) {
			return fmt.Errorf("layouts %q: not home or one of its pages", screen)
		}
		if len(rows) != layout.Rows {
			return fmt.Errorf("layouts %q: %d rows; the MK.2 has %d rows of %d", screen, len(rows), layout.Rows, layout.Cols)
		}
		for _, row := range rows {
			if len(row) != layout.Cols {
				return fmt.Errorf("layouts %q: a row of %d; the MK.2 has %d rows of %d", screen, len(row), layout.Rows, layout.Cols)
			}
		}
	}
	return nil
}

func kindsOf(specs []ActionSpec) []string {
	out := make([]string, 0, len(specs))
	for _, s := range specs {
		out = append(out, s.Kind)
	}
	return out
}

// message is one JSON-RPC 2.0 message: a request, a notification or a response.
type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// rpcError is a JSON-RPC error.
type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *rpcError) Error() string { return fmt.Sprintf("%s (%d)", e.Message, e.Code) }
