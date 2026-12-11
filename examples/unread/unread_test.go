package unread

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/deck"
)

// The whole extension, tested through the public package only: the source with gh answered by a stand-in, the key
// for each reading, the page, every key whole, and MARK ALL READ pressed as deckd presses it.
func TestTheUnreadExtension(t *testing.T) {
	ran := ""
	run = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		ran = strings.Join(args, " ")
		return []byte("3\n"), nil
	}
	t.Cleanup(func() { run = deck.RunProgram })

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got := make(chan any, 1)
	go Source(time.Hour)(ctx, func(v any) { got <- v })
	if v := <-got; v != (Unread{Count: 3}) {
		t.Fatalf("published %v", v)
	}

	k := Tile(deck.Deck{Data: map[string]any{"unread": Unread{Count: 3}}})
	if k.Subtitle != "3 UNREAD" || k.Status != deck.YourTurn || k.Opens.Page() != "unread" {
		t.Fatalf("with three unread: %+v", k)
	}
	if s := Tile(deck.Deck{Data: map[string]any{"unread": Unread{}}}).Subtitle; s != "ALL READ" {
		t.Fatalf("with none unread: %q", s)
	}
	if s := Tile(deck.Deck{}).Subtitle; s != "NOT READ YET" {
		t.Fatalf("before the first reading: %q", s)
	}

	for _, key := range []deck.Key{k, {Title: "OPEN ON GITHUB", Icon: "github-logo", Link: "https://github.com/notifications"},
		{Title: "MARK ALL READ", Icon: "check-circle", OnHold: MarkAllRead}, {Title: "ALL READ", Icon: "check-circle"}} {
		if p := deck.Problems(key); len(p) > 0 {
			t.Errorf("%s does not draw whole: %q", key.Title, p)
		}
	}

	receipts := filepath.Join(t.TempDir(), "receipts.jsonl")
	mark := deck.Key{Title: "MARK ALL READ", OnHold: MarkAllRead}
	before := ran
	if o := deck.Press(mark, false, receipts); o.OK || ran != before {
		t.Fatalf("a tap on a key that only holds: %+v, ran %q", o, ran)
	}
	if o := deck.Press(mark, true, receipts); !o.OK || o.Word != "ALL READ" || ran != "api -X PUT notifications" {
		t.Fatalf("a hold: %+v, ran %q", o, ran)
	}
}
