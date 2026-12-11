package deck

import (
	"errors"
	"fmt"
	"strings"

	"github.com/topazoo/deckd/internal/wire"
)

// Layout is a screen as the deck shows it, three rows of five, for NewPage and Home. On a page: the page's own keys
// (the Key values its draw returns, named by their ID or title), Back, Title, Blank for a key left empty, and nil for
// a spot its other keys fill in order. On home: deckd's own keys (Chats, Mic, More...), the tiles Tile returns,
// Named("focus:timer") for any other key, and nil or Blank for a key left empty. deckd's settings win when they lay
// the same screen out.
type Layout [3][5]Spot

// Spot is what a place in a Layout holds: a Place, or a page's own Key.
type Spot interface{ spot() }

// Place is one of deckd's own keys in a Layout, or a tile Tile returned.
type Place struct{ name, on string } // on: "page", "home" or "both"

func (Place) spot() {}
func (Key) spot()   {}

// deckd's own keys, for a Layout.
var (
	Back      = Place{"back", "page"}
	Title     = Place{"title", "page"}
	Blank     = Place{"blank", "both"}
	Chats     = Place{"chats", "home"}
	AllChats  = Place{"allchats", "home"}
	NewChat   = Place{"newchat", "home"}
	AWS       = Place{"aws", "home"}
	Commands  = Place{"commands", "home"}
	Plans     = Place{"plans", "home"}
	PRs       = Place{"prs", "home"}
	Usage     = Place{"usage", "home"}
	Slack     = Place{"slack", "home"}
	Browsers  = Place{"browser", "home"}
	Mic       = Place{"mic", "home"}
	Camera    = Place{"camera", "home"}
	More      = Place{"more", "home"}
	Docs      = Place{"docs", "home"}
	Sites     = Place{"sites", "home"}
	Artifacts = Place{"artifacts", "home"}
	Granola   = Place{"granola", "home"}
)

// Named is a home key by the name deckd's settings grid gives it: an extension's tile ("focus:timer"), a link
// ("link:docs") or a script ("script:deploy").
func Named(name string) Place { return Place{name: name, on: "home"} }

// Home lays home out in code. A layout that cannot be stops deckd as it starts, naming it.
func Home(l Layout) {
	rows, err := homeNames(l)
	if err != nil {
		panic("deck.Home: " + err.Error())
	}
	wire.RegisterLayout("home", rows)
}

// homeNames is home's layout as deckd's names.
func homeNames(l Layout) ([][]string, error) {
	out := make([][]string, len(l))
	for r, row := range l {
		out[r] = make([]string, len(row))
		for c, s := range row {
			switch v := s.(type) {
			case nil:
				out[r][c] = "blank"
			case Place:
				if v.on == "page" || strings.TrimSpace(v.name) == "" {
					return nil, fmt.Errorf("row %d, key %d: %s is not a home key", r+1, c+1, describe(v))
				}
				out[r][c] = v.name
			default:
				return nil, fmt.Errorf("row %d, key %d: a page's key; home holds deckd's keys, tiles and Named(...)", r+1, c+1)
			}
		}
	}
	return out, nil
}

// pageNames is a page's layout as deckd's names: its keys by the name in their IDs (their ID's last part, or their
// title in lower case with dashes, as keyIDs gives it).
func pageNames(page string, l Layout) ([][]string, error) {
	out := make([][]string, len(l))
	for r, row := range l {
		out[r] = make([]string, len(row))
		for c, s := range row {
			switch v := s.(type) {
			case nil:
				out[r][c] = ""
			case Place:
				if v.on == "home" || v.name == "" {
					return nil, fmt.Errorf("row %d, key %d: %s is a home key; a page has Back, Title, Blank and its own keys", r+1, c+1, describe(v))
				}
				out[r][c] = v.name
			case Key:
				id := v.ID
				if id == "" {
					if strings.TrimSpace(v.Title) == "" {
						return nil, errors.New("a key in a layout needs a Title or an ID")
					}
					id = keyIDs(page, []Key{v})[0]
				}
				out[r][c] = id[strings.LastIndex(id, "/")+1:]
			}
		}
	}
	return out, nil
}

func describe(p Place) string {
	if p.name == "" {
		return "an empty Place"
	}
	return p.name
}
