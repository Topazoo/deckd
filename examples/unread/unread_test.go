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
// for each reading, the page, every key drawing whole, and the action pressed as deckd presses it.
func TestTheUnreadExtension(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got := make(chan any, 1)
	standIn := func(context.Context, string, ...string) ([]byte, error) { return []byte("3\n"), nil }
	go Source(standIn, time.Hour)(ctx, func(v any) { got <- v })
	if v := <-got; v != (Unread{Count: 3}) {
		t.Fatalf("published %v", v)
	}

	k := Tile(deck.State{Data: map[string]any{"unread": Unread{Count: 3}}}, 1)
	if len(k) != 1 || k[0].Face.State != "3 UNREAD" || k[0].Face.Lane != deck.Turn || k[0].Tap == nil || k[0].Tap.Page != "unread" {
		t.Fatalf("key with three unread: %+v", k)
	}
	if s := Tile(deck.State{Data: map[string]any{"unread": Unread{}}}, 1)[0].Face.State; s != "ALL READ" {
		t.Fatalf("key with none unread: %q", s)
	}
	if s := Tile(deck.State{}, 1)[0].Face.State; s != "NOT READ YET" {
		t.Fatalf("key before the first reading: %q", s)
	}

	title, _, page := Page(deck.State{Page: "unread"})
	if title != "GITHUB" || len(page) != 2 || page[0].Tap == nil || page[1].Hold == nil || page[1].Hold.Kind != "unread:clear" {
		t.Fatalf("page %q: %+v", title, page)
	}

	done := page[1]
	done.Face.Words = "ALL READ" // the word the action leaves on its key
	for _, key := range append(append(k, page...), done) {
		if p := deck.Problems(key); len(p) > 0 {
			t.Errorf("%s does not draw: %q", key.Face.Words, p)
		}
	}

	// The action, pressed the way deckd presses it: only a hold runs it, a dry run runs nothing, and a real hold runs gh.
	receipts := filepath.Join(t.TempDir(), "receipts.jsonl")
	ran := ""
	env := deck.Env{DryRun: true, Run: func(_ context.Context, _ string, args ...string) ([]byte, error) {
		ran = strings.Join(args, " ")
		return nil, nil
	}}
	clear := page[1]
	if o := deck.Press(ctx, deck.Key{Tap: clear.Hold}, false, env, receipts); o.Word != "HOLD IT" || ran != "" {
		t.Fatalf("a tap ran it: %+v, ran %q", o, ran)
	}
	if o := deck.Press(ctx, clear, true, env, receipts); o.Word != "DRY RUN" || ran != "" {
		t.Fatalf("a dry run: %+v, ran %q", o, ran)
	}
	env.DryRun = false
	if o := deck.Press(ctx, clear, true, env, receipts); o.Word != "ALL READ" || ran != "api -X PUT notifications" {
		t.Fatalf("a real run: %+v, ran %q", o, ran)
	}
}
