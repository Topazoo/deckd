package host

import (
	"testing"

	"github.com/topazoo/deckd/internal/wire"
)

// An extension may name a chat for a tap to bring forward: deckd keeps the chat action as it is, and finds the tab
// itself when it draws the key (customization review, S9).
func TestAnExtensionMayNameAChat(t *testing.T) {
	x := &ext{name: "fake-chat", log: func(string, ...any) {}, kick: func() {}, warned: map[string]bool{}}
	if a := x.vetAction(&wire.Action{Kind: "chat", ID: "a"}, "tap", "k"); a == nil || a.Kind != "chat" || a.ID != "a" {
		t.Fatalf("vetted %+v", a)
	}
}
