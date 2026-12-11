package deck

import (
	"slices"
	"strings"
	"testing"

	"github.com/topazoo/deckd/internal/layout"
)

// A page and home laid out in Go: deckd's own keys as names, the page's keys as the Key values it draws, the tiles Tile
// returns on home. deckd lays them out by their names; its source is the code.
func TestLayoutsInGo(t *testing.T) {
	addOne := Key{Title: "ADD ONE", OnPress: func() string { return "ADDED" }}
	reset := Key{Title: "RESET", OnHold: func() string { return "RESET" }, ID: "zero"}
	NewPage("lay-counter", func(Deck, Args) Page { return Page{Title: "COUNTER", Keys: []Key{addOne, reset}} }, Layout{
		{Back, Title, addOne, nil, nil},
		{nil, nil, nil, nil, nil},
		{nil, nil, nil, Blank, reset},
	})
	t.Cleanup(func() { layout.SetCodeLayout("lay-counter", nil) })
	if got := layout.LayoutOf(nil, "lay-counter"); !slices.Equal(got[0], []string{"back", "title", "add-one", "", ""}) ||
		!slices.Equal(got[2], []string{"", "", "", "blank", "zero"}) || layout.LayoutSource(nil, "lay-counter") != "code" {
		t.Fatalf("the page's layout: %q from %q", got, layout.LayoutSource(nil, "lay-counter"))
	}

	count := Tile("lay-count", func(Deck) Key { return Key{Title: "5"} })
	Home(Layout{
		{Chats, Chats, Chats, AllChats, NewChat},
		{AWS, Commands, count, PRs, Usage},
		{Slack, Browsers, Mic, Named("focus:timer"), nil},
	})
	t.Cleanup(func() { layout.SetCodeLayout("home", nil) })
	if got := layout.LayoutOf(nil, "home"); !slices.Equal(got[1], []string{"aws", "commands", "lay-count", "prs", "usage"}) ||
		!slices.Equal(got[2], []string{"slack", "browser", "mic", "focus:timer", "blank"}) || layout.LayoutSource(nil, "home") != "code" {
		t.Fatalf("home: %q from %q", got, layout.LayoutSource(nil, "home"))
	}
}

// A layout that cannot be stops deckd as it starts, naming what is wrong: a page's key on home, a home key or an empty
// Place on a page, a key with neither title nor ID, two layouts for one page.
func TestALayoutThatCannotBe(t *testing.T) {
	panics := func(what, want string, f func()) {
		t.Helper()
		defer func() {
			r := recover()
			if s, _ := r.(string); !strings.Contains(s, want) {
				t.Errorf("%s: panicked with %v, want %q", what, r, want)
			}
		}()
		f()
	}
	draw := func(Deck, Args) Page { return Page{} }
	panics("a page's key on home", "a page's key", func() { Home(Layout{{Key{Title: "X"}}}) })
	panics("a page key on home", "not a home key", func() { Home(Layout{{Back}}) })
	panics("a home key on a page", "a home key", func() { NewPage("lay-bad1", draw, Layout{{Chats}}) })
	panics("an empty Place", "empty Place", func() { NewPage("lay-bad2", draw, Layout{{Place{}}}) })
	panics("a key with no name", "needs a Title or an ID", func() { NewPage("lay-bad3", draw, Layout{{Key{}}}) })
	panics("two layouts", "one layout at most", func() { NewPage("lay-bad4", draw, Layout{}, Layout{}) })
}
