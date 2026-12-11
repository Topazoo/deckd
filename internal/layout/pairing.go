package layout

import (
	"strings"

	"github.com/topazoo/deckd/internal/face"
)

// pairKey is a browser waiting to pair with the deck (package bridge): the six digits it shows, in amber, as a
// decision waits on you. Held, it pairs that browser; it names the code it showed, so a hold that lands after another
// browser began to pair pairs nothing. ok is false while no browser waits.
func pairKey(in Input) (Key, bool) {
	p := in.Apps.Pairing
	if p.Code == "" {
		return Key{}, false
	}
	name := strings.ToUpper(p.Browser)
	if r := []rune(name); len(r) > 16 {
		name = string(r[:16])
	}
	return Key{Face: face.Key{Kind: face.Tile, Icon: "lock-key", Name: p.Code, State: "HOLD TO PAIR", Lane: face.Decide},
		Tap:    &Action{Kind: "say", Lines: []string{"HOLD TO PAIR", name, "IF CODES MATCH"}},
		Hold:   &Action{Kind: "pairBrowser", Text: p.Code, Label: "pair " + p.Browser},
		HoldMs: int(DoHold.Milliseconds()), Ident: "pair:" + p.Code}, true
}
