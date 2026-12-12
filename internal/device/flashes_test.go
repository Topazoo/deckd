package device

import (
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/layout"
)

// A press's word is let go once its time is over even when its key left the deck first, as when a merge goes back to
// a list without the PR: before, only a key with the same ident drawing it ended let it go.
func TestAWordWhoseKeyLeftIsLetGo(t *testing.T) {
	g := newRig(t)
	g.set(0, layout.Key{Face: face.Key{Kind: face.Tile, Name: "COPY"}, Tap: &layout.Action{Kind: "copy"}, Ident: "copy:a"})
	g.wait(2 * time.Second)
	g.down(0)
	g.wait(50 * time.Millisecond)
	g.up(0)
	g.expect("copy hold=false")
	g.wait(Frame)
	g.r.mu.Lock()
	_, had := g.r.flashes["copy:a"]
	g.r.mu.Unlock()
	if !had {
		t.Fatal("no word for the press")
	}
	g.set(0, layout.Key{Face: face.Key{Kind: face.Blank}}) // the key leaves the deck before its word ends
	g.wait(FlashFor + WordWait + time.Second)
	g.r.mu.Lock()
	_, kept := g.r.flashes["copy:a"]
	g.r.mu.Unlock()
	if kept {
		t.Fatal("the word of a key that left the deck was kept")
	}
}
