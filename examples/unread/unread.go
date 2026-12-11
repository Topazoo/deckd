// Package unread is a whole deckd extension, built only on the public package deck: an UNREAD key for your GitHub
// notifications. A source asks gh how many are unread, a home key shows the count and opens a page, and the page's
// MARK ALL READ marks them read, only from a hold. EXTENDING.md walks through it.
//
// A deckd with it in is cmd/mydeck: a main that imports this package and calls app.Main. Put "unread" in the
// settings' grid to place the key.
package unread

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/topazoo/deckd/deck"
)

// gh is the GitHub CLI by its full path, which deck.Program finds: the Stream Deck app starts deckd with a short PATH.
var gh = deck.Program("gh")

// run runs a program: deck.RunProgram, and a test's stand-in for gh.
var run = deck.RunProgram

// Unread is what the source publishes: keep it a plain value, since keys read it from other goroutines.
type Unread struct {
	Count int
}

func init() {
	deck.Source("unread", Source(2*time.Minute))
	deck.Tile("unread", Tile)
}

// Notifications is the page the key opens: OPEN ON GITHUB, and MARK ALL READ, which only a hold runs.
var Notifications = deck.NewPage("unread", func(d deck.Deck, _ deck.Args) deck.Page {
	return deck.Page{Title: "GITHUB", Subtitle: "NOTIFICATIONS", Keys: []deck.Key{
		{Title: "OPEN ON GITHUB", Icon: "github-logo", Link: "https://github.com/notifications"},
		{Title: "MARK ALL READ", Icon: "check-circle", OnHold: MarkAllRead},
	}}
})

// Tile is the home key: the count, in amber while something is unread; a tap opens the page.
func Tile(d deck.Deck) deck.Key {
	k := deck.Key{Title: "GITHUB", Subtitle: "NOT READ YET", Icon: "github-logo", Opens: Notifications}
	if u, ok := d.Data["unread"].(Unread); ok {
		k.Subtitle = "ALL READ"
		if u.Count > 0 {
			k.Subtitle, k.Status = strconv.Itoa(u.Count)+" UNREAD", deck.YourTurn
		}
	}
	return k
}

// Source asks gh how many notifications are unread, every so often, until deckd stops.
func Source(every time.Duration) func(ctx context.Context, publish func(any)) {
	return func(ctx context.Context, publish func(any)) {
		for {
			out, err := run(ctx, gh, "api", "notifications", "--jq", "length")
			if n, perr := strconv.Atoi(strings.TrimSpace(string(out))); err == nil && perr == nil {
				publish(Unread{Count: n})
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(every):
			}
		}
	}
}

// MarkAllRead marks every notification read. deckd runs it only from a completed hold, after writing a receipt, and
// never in deckd preview.
func MarkAllRead() string {
	if _, err := run(context.Background(), gh, "api", "-X", "PUT", "notifications"); err != nil {
		return "FAILED"
	}
	return "ALL READ"
}
