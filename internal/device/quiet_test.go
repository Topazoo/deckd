package device

import (
	"context"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/layout"
)

// A tap whose action succeeds with no word of its own says what happened for a second: a tap that brought a window
// forward left the key as it was, 33 of 40 actions in a day, and a press that seemed to do nothing was pressed
// again (audit 2026-12-08).
func TestATapThatWorksSaysSo(t *testing.T) {
	g := newRig(t)
	g.r.mu.Lock()
	g.r.cfg.Perform = func(ctx context.Context, a layout.Action, hold bool) Outcome {
		g.done <- a.Kind
		return Outcome{OK: true}
	}
	g.r.mu.Unlock()
	keys := []struct {
		kind, want string
	}{{"raise", "IN FRONT"}, {"tab", "IN FRONT"}, {"url", "OPENED"}, {"file", "OPENED"}, {"frob", "DONE"}}
	for i, k := range keys {
		g.set(i, layout.Key{Face: face.Key{Kind: face.Tile, Name: k.kind}, Tap: &layout.Action{Kind: k.kind}, Ident: "k:" + k.kind})
	}
	g.wait(2 * time.Second)
	for i, k := range keys {
		g.down(i)
		g.wait(100 * time.Millisecond)
		g.up(i)
		g.expect(k.kind)
		g.wait(WordWait + 100*time.Millisecond)
		if f := g.face(i); f.Flash != k.want || !f.FlashOK {
			t.Errorf("%s: the key shows %q (ok %v), want %s", k.kind, f.Flash, f.FlashOK, k.want)
		}
	}
	g.wait(time.Second)
	for i, k := range keys {
		if f := g.face(i); f.Flash != "" {
			t.Errorf("%s: %q still shows after a second", k.kind, f.Flash)
		}
	}
}

// A press that changes its own key (a count, a game's cell) has that change for its answer: the word a success would
// show (DONE, or the extension's own) waits a moment and goes once the key says something new, so it never covers the
// answer. A key that stays as it was still says what happened; an age that ticks on its own is not a change; a failure
// shows at once, changed or not.
func TestAPressThatChangesItsKeyShowsNoWord(t *testing.T) {
	g := newRig(t)
	count := func(n string) layout.Key {
		return layout.Key{Face: face.Key{Kind: face.Count, Name: n, State: "COUNTED"}, Tap: &layout.Action{Kind: "press"}, Ident: "count"}
	}
	for _, c := range []struct {
		name    string
		out     Outcome
		changed layout.Key
		want    string
	}{
		{"a count that went up, no word", Outcome{OK: true}, count("5"), ""},
		{"a count that went up, its own word", Outcome{OK: true, Word: "ADDED"}, count("5"), ""},
		{"a key that stayed as it was", Outcome{OK: true}, count("4"), "DONE"},
		{"its own word on a key that stayed", Outcome{OK: true, Word: "SENT"}, count("4"), "SENT"},
		{"an age that ticked", Outcome{OK: true}, layout.Key{Face: face.Key{Kind: face.Count, Name: "4", State: "COUNTED", Age: "2M"},
			Tap: &layout.Action{Kind: "press"}, Ident: "count"}, "DONE"},
		{"a failure", Outcome{OK: false, Word: "FAILED"}, count("5"), "FAILED"},
	} {
		g.set(0, count("4"))
		g.wait(2 * time.Second)
		g.r.mu.Lock()
		g.r.cfg.Perform = func(ctx context.Context, a layout.Action, hold bool) Outcome {
			g.set(0, c.changed) // as an extension draws its key again after a press
			g.done <- a.Kind
			return c.out
		}
		g.r.mu.Unlock()
		g.down(0)
		g.wait(100 * time.Millisecond)
		g.up(0)
		g.expect("press")
		g.wait(WordWait + 100*time.Millisecond)
		if f := g.face(0); f.Flash != c.want {
			t.Errorf("%s: the key shows %q, want %q", c.name, f.Flash, c.want)
		}
		g.wait(4 * time.Second) // every word gone before the next case
	}
}

// An extension answers a press first and draws its key again a moment later: the word waits for that moment, so the
// frames in between show the key, not DONE over it.
func TestAWordWaitsForTheKeyToChange(t *testing.T) {
	g := newRig(t)
	k := layout.Key{Face: face.Key{Kind: face.Count, Name: "4", State: "COUNTED"}, Tap: &layout.Action{Kind: "press"}, Ident: "count"}
	g.set(0, k)
	g.wait(2 * time.Second)
	g.r.mu.Lock()
	g.r.cfg.Perform = func(ctx context.Context, a layout.Action, hold bool) Outcome {
		g.done <- a.Kind
		return Outcome{OK: true}
	}
	g.r.mu.Unlock()
	g.down(0)
	g.wait(100 * time.Millisecond)
	g.up(0)
	g.expect("press")
	time.Sleep(5 * time.Millisecond)
	g.r.Drain()
	g.wait(Frame)
	if f := g.face(0); f.Flash != "" {
		t.Fatalf("before the key was drawn again: %q over it", f.Flash)
	}
	k.Face.Name = "5"
	g.set(0, k)
	g.wait(WordWait + 100*time.Millisecond)
	if f := g.face(0); f.Name != "5" || f.Flash != "" {
		t.Fatalf("after: %q with %q", f.Name, f.Flash)
	}
}

// A success's check draws itself: from when its word shows, its key moves (face.AnimAnswer) with a phase that grows
// in whole frames for face.AnswerDraw, then stands still with the word still on it.
func TestASuccessDrawsItsCheck(t *testing.T) {
	g := newRig(t)
	k := layout.Key{Face: face.Key{Kind: face.Tile, Icon: "copy", Name: "COPY LINK"}, Tap: &layout.Action{Kind: "copy"}, Ident: "copy"}
	g.set(0, k)
	g.wait(2 * time.Second)
	g.r.mu.Lock()
	g.r.cfg.Perform = func(ctx context.Context, a layout.Action, hold bool) Outcome {
		g.done <- a.Kind
		return Outcome{OK: true}
	}
	g.r.mu.Unlock()
	g.down(0)
	g.wait(100 * time.Millisecond)
	g.up(0)
	g.expect("copy")
	time.Sleep(5 * time.Millisecond)
	g.r.Drain()
	g.wait(WordWait)
	first := g.face(0)
	if first.Flash != "DONE" || first.Anim != face.AnimAnswer || first.Phase > 0.1 {
		t.Fatalf("as its word shows: %q, motion %q at %.3f s (the check starts from nothing)", first.Flash, first.Anim, first.Phase)
	}
	g.wait(100 * time.Millisecond)
	if f := g.face(0); f.Anim != face.AnimAnswer || f.Phase <= first.Phase {
		t.Fatalf("a frame later: motion %q at %.3f, was %.3f", f.Anim, f.Phase, first.Phase)
	}
	g.wait(face.AnswerDraw)
	if f := g.face(0); f.Anim != "" || f.Flash != "DONE" {
		t.Fatalf("once drawn: motion %q, word %q", f.Anim, f.Flash)
	}
}

// A key with its own answer (an extension's picture or animation) shows it where its icon was when a press works, at
// once, from its first frame and whatever the press did to the key, with the press's word under it; it goes after
// AnswerFor. A failure still says FAILED over the key.
func TestAKeysOwnAnswerShowsInPlaceOfTheCheck(t *testing.T) {
	g := newRig(t)
	var asked []float64 // where the answer's animation is asked to be: it starts from its first frame
	g.r.mu.Lock()
	g.r.cfg.PictureClock = func(f face.Key, at float64) (float64, bool) {
		if f.AnswerPicture {
			asked = append(asked, at)
		}
		return at, true
	}
	g.r.mu.Unlock()
	k := layout.Key{Face: face.Key{Kind: face.Tile, Icon: "plus-circle", Name: "ADD ONE"}, Tap: &layout.Action{Kind: "press"},
		Ident: "add", Answer: "frames:sparkle"}
	for _, c := range []struct {
		name string
		out  Outcome
		word string
	}{{"with a word", Outcome{OK: true, Word: "ADDED"}, "ADDED"}, {"without", Outcome{OK: true}, ""}} {
		g.set(0, k)
		g.wait(3 * time.Second)
		g.r.mu.Lock()
		g.r.cfg.Perform = func(ctx context.Context, a layout.Action, hold bool) Outcome {
			changed := k
			changed.Face.State = "4 ADDED" // the press changed the key too
			g.set(0, changed)
			g.done <- a.Kind
			return c.out
		}
		g.r.mu.Unlock()
		g.down(0)
		g.wait(100 * time.Millisecond)
		g.up(0)
		g.expect("press")
		time.Sleep(5 * time.Millisecond)
		g.r.Drain()
		g.wait(Frame)
		f := g.face(0)
		if f.Image != "frames:sparkle" || !f.AnswerPicture || f.Icon != "" || f.Flash != c.word || f.Phase > 0.2 {
			t.Errorf("%s: image %q answer %v icon %q word %q at %.2f s", c.name, f.Image, f.AnswerPicture, f.Icon, f.Flash, f.Phase)
		}
		g.r.mu.Lock()
		first := append([]float64(nil), asked...)
		asked = nil
		g.r.mu.Unlock()
		if len(first) == 0 || first[0] > 0.2 {
			t.Errorf("%s: the answer's animation was asked for at %v s, want its start", c.name, first)
		}
		g.wait(AnswerFor)
		if f := g.face(0); f.AnswerPicture || f.Image != "" || f.Flash != "" {
			t.Errorf("%s: after AnswerFor: image %q answer %v word %q", c.name, f.Image, f.AnswerPicture, f.Flash)
		}
	}
	g.set(0, k)
	g.wait(3 * time.Second)
	g.r.mu.Lock()
	g.r.cfg.Perform = func(ctx context.Context, a layout.Action, hold bool) Outcome {
		g.done <- a.Kind
		return Outcome{OK: false, Word: "FAILED"}
	}
	g.r.mu.Unlock()
	g.down(0)
	g.wait(100 * time.Millisecond)
	g.up(0)
	g.expect("press")
	time.Sleep(5 * time.Millisecond)
	g.r.Drain()
	g.wait(Frame)
	if f := g.face(0); f.Flash != "FAILED" || f.FlashOK || f.AnswerPicture {
		t.Errorf("a failure: word %q ok %v answer %v", f.Flash, f.FlashOK, f.AnswerPicture)
	}
}
