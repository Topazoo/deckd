// Package unread is a whole deckd extension, built only on the public package deck: an UNREAD key for your GitHub
// notifications. A source asks gh how many are unread, a home key shows the count, a tap opens a page, and the page's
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

// gh is the GitHub CLI by its full path, which deck.Program finds: the Stream Deck app starts deckd with a short
// PATH.
var gh = deck.Program("gh")

// Unread is what the source publishes: keep it a plain value, since keys read it from other goroutines.
type Unread struct {
	Count int
}

func init() {
	deck.RegisterSource("unread", Source(deck.RunProgram, 2*time.Minute))
	deck.RegisterTile("unread", Tile)
	deck.RegisterPage("unread", Page)
	deck.RegisterAction("unread:clear", deck.Do, Clear)
}

// Source asks gh how many notifications are unread, every so often, until the deck stops. run is deck.RunProgram;
// a test hands in a stand-in for gh.
func Source(run func(ctx context.Context, name string, args ...string) ([]byte, error), every time.Duration) func(ctx context.Context, publish func(any)) {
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

// Tile is the home key: the count, in amber while something is unread. A tap opens the page; a tap may only open,
// copy or go somewhere.
func Tile(s deck.State, n int) []deck.Key {
	k := deck.Key{Face: deck.Face{Icon: "github-logo", Words: "GITHUB", State: "NOT READ YET", Mark: deck.MarkPage},
		Tap: deck.GoTo("unread", ""), ID: "unread"}
	if u, ok := s.Data["unread"].(Unread); ok {
		k.Face.State = "ALL READ"
		if u.Count > 0 {
			k.Face.State, k.Face.Lane = strconv.Itoa(u.Count)+" UNREAD", deck.Turn
		}
	}
	return []deck.Key{k}
}

// Page is what the key opens: BACK and the title come first on their own, then these keys.
func Page(s deck.State) (title, state string, keys []deck.Key) {
	open := deck.Key{Face: deck.Face{Icon: "github-logo", Words: "OPEN ON GITHUB", Mark: deck.MarkOut},
		Tap: deck.Open("https://github.com/notifications", "github notifications"), ID: "unread:open"}
	clear := deck.Key{Face: deck.Face{Icon: "check-circle", Words: "MARK ALL READ", State: "HOLD 1 SECOND"},
		Hold: deck.Run("unread:clear", "", "", "mark GitHub notifications read"), ID: "unread:clear"}
	return "GITHUB", "NOTIFICATIONS", []deck.Key{open, clear}
}

// Clear marks every notification read. Its effect is Do: the deck runs it only from a completed hold, writes a
// receipt first, and in a dry run (deckd preview) it only says what it would do.
func Clear(ctx context.Context, env deck.Env, a deck.Action) deck.Outcome {
	if env.DryRun {
		return deck.Outcome{OK: true, Word: "DRY RUN"}
	}
	if _, err := env.Run(ctx, gh, "api", "-X", "PUT", "notifications"); err != nil {
		return deck.Outcome{Word: "FAILED"}
	}
	return deck.Outcome{OK: true, Word: "ALL READ"}
}
