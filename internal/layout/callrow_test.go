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
			if k.Tap != nil && k.Tap.Kind == "call" && (k.Face.Name == "MIC ON" || k.Face.Name == "CAMERA ON") {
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
	if keys[0].Face.Name != "MIC ON" || keys[1].Face.Name != "CAMERA OFF" {
		t.Fatalf("readable controls: %s %s", keys[0].Face.Name, keys[1].Face.Name)
	}
}

func meetIn(mic, cam, hand string) apps.Call {
	return apps.Call{App: "meet", Joined: true, Leave: true, Mic: mic, Cam: cam, Hand: hand}
}

// A call key keeps its ident when its state turns over, so the word its press ends with shows on the new face and a
// second tap waits for the first (note 58). Each tap names the way it goes, so a tap that lands after the state
// changed under it (the host muted him) does nothing instead of flipping it back.
func TestACallKeyKeepsItsIdentWhenItsStateTurnsOver(t *testing.T) {
	for _, c := range []struct {
		call        apps.Call
		at          int
		ident, want string
	}{
		{meetIn("on", "on", "down"), 0, "call:mic", "off"},
		{meetIn("off", "on", "down"), 0, "call:mic", "on"},
		{meetIn("on", "on", "down"), 1, "call:cam", "off"},
		{meetIn("on", "off", "down"), 1, "call:cam", "on"},
		{meetIn("on", "on", "down"), 2, "call:hand", "up"},
		{meetIn("on", "on", "up"), 2, "call:hand", "down"},
	} {
		var in Input
		in.Apps.Call = c.call
		k := callKeys(in)[c.at]
		if k.Ident != c.ident || k.Tap == nil || k.Tap.Kind != "call" || k.Tap.Want != c.want {
			t.Errorf("mic %s cam %s hand %s: %s %+v, want %s going %s", c.call.Mic, c.call.Cam, c.call.Hand, k.Ident, k.Tap, c.ident, c.want)
		}
	}
}
