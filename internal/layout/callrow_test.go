package layout

import (
	"testing"

	"github.com/topazoo/deckd/internal/apps"
)

// A call control the deck cannot read must not claim a state. The mic key said MIC ON / TAP TO MUTE when Meet's page
// gave no mic state, so a tap over a muted mic unmuted it; the camera key said CAMERA ON, so a tap over a camera that
// was off turned it on. Now such a key says it cannot tell, and a tap brings the call forward, where its own button
// shows the state; it never flips what it cannot read.
func TestACallControlTheDeckCannotReadSaysSo(t *testing.T) {
	for _, c := range []struct {
		call               apps.Call
		ident, name, state string
	}{
		{apps.Call{App: "meet", Joined: true, Leave: true, Cam: "off"}, "call:mic:unknown", "MIC: CAN'T TELL", "TAP TO SEE MEET"},
		{apps.Call{App: "teams", Joined: true, Leave: true, Mic: "off"}, "call:cam:unknown", "CAMERA: CAN'T TELL", "TAP TO SEE TEAMS"},
	} {
		var in Input
		in.Apps.Call = c.call
		found := false
		for _, k := range callKeys(in) {
			if k.Tap != nil && k.Tap.Kind == "call" && (k.Ident == "call:mic:on" || k.Ident == "call:cam:on") {
				t.Fatalf("%s: a key claims ON over a state the deck could not read: %+v", c.call.App, k.Face)
			}
			if k.Ident == c.ident {
				found = true
				if k.Face.Name != c.name || k.Face.State != c.state || k.Face.Icon != "question" || k.Tap == nil || k.Tap.Kind != "callfront" {
					t.Fatalf("%s: %+v %+v", c.ident, k.Face, k.Tap)
				}
			}
		}
		if !found {
			t.Fatalf("%s: no %s key", c.call.App, c.ident)
		}
	}
	// What the deck can read is unchanged.
	var in Input
	in.Apps.Call = apps.Call{App: "meet", Joined: true, Leave: true, Mic: "on", Cam: "off"}
	keys := callKeys(in)
	if keys[0].Ident != "call:mic:on" || keys[1].Ident != "call:cam:off" {
		t.Fatalf("readable controls: %s %s", keys[0].Ident, keys[1].Ident)
	}
}
