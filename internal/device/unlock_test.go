package device

import (
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/layout"
)

func (g *rig) awayNow() bool { g.r.mu.Lock(); defer g.r.mu.Unlock(); return g.r.away }

func chatKey() layout.Key {
	return layout.Key{Face: face.Key{Kind: face.Chat, Name: "billing-fix"}, Tap: &layout.Action{Kind: "raise"}, Ident: "chat:1"}
}

// lockedRig is a deck whose screen was locked and has just been unlocked; the deck has not read the lock since.
func lockedRig(t *testing.T) *rig {
	g := newRig(t)
	g.set(0, chatKey())
	g.wait(2 * time.Second)
	g.lock = true
	g.r.checkIdle()
	g.wait(time.Second)
	if !g.awayNow() {
		t.Fatal("locked: want away")
	}
	g.lock = false
	g.wait(time.Second)
	return g
}

// Once the deck reads that the lock lifted, its faces come back without a press, and the first press acts. Away used
// to stay set after the read until a press woke it (audit 2026-12-08).
func TestTheDeckComesBackWhenTheLockLifts(t *testing.T) {
	g := lockedRig(t)
	g.r.checkIdle() // the 5-second idle read
	g.wait(time.Second)
	if g.awayNow() {
		t.Fatal("the read saw the unlock and the deck is still away")
	}
	g.down(0)
	g.up(0)
	g.expect("raise hold=false")
}

// A press before that read wakes the deck (its keys showed dots, so the press does nothing else) and reads the lock
// at once, so the next press acts. A stale lock used to swallow every press for up to 5 s after unlocking and send the
// deck away again after each: raising a chat took 4 presses (audit 2026-12-08).
func TestAPressAfterUnlockingReadsTheLock(t *testing.T) {
	g := lockedRig(t)
	g.down(0)
	g.up(0)
	g.expect("") // it woke the deck
	g.wait(300 * time.Millisecond)
	if g.awayNow() {
		t.Fatal("after the waking press the deck is away again")
	}
	g.down(0)
	g.up(0)
	g.expect("raise hold=false")
}
