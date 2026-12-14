package layout

import (
	"strings"

	"github.com/topazoo/deckd/internal/face"
)

// Granola, the meeting notes app (package apps reads it): one key, on the call's page, on MORE, and in the grid as
// "granola", for a recording at any time. While Granola records, the key says so and a tap brings Granola forward;
// otherwise a hold starts a recording. Without Granola on the Mac there is no key, and the grid's place says so.

func init() {
	RegisterTile("granola", one(granolaTile))
}

// granolaKey is the Granola key; ok is false when Granola is not on this Mac.
func granolaKey(in Input) (Key, bool) {
	g := in.Apps.Granola
	if !g.Installed {
		return Key{}, false
	}
	if in.Cfg != nil && in.Cfg.Console {
		open, _ := meetingNotes(in)
		if granolaAudio(in) {
			open.Face.State = "Audio active"
			open.Face.Rec = true
		}
		return open, true
	}
	if g.Recording {
		state := "RECORDING"
		if !g.Since.IsZero() {
			state += " " + strings.ToUpper(Age(in.Now.Sub(g.Since)))
		}
		return Key{Face: face.Key{Kind: face.Tile, Icon: "notebook", Name: "GRANOLA", State: state, Lane: face.Work, Mark: face.MarkOut},
			Tap: &Action{Kind: "granolaFront", Label: "go to Granola"}, Ident: "granola:recording"}, true
	}
	return Key{Face: face.Key{Kind: face.Tile, Icon: "notebook", Name: "RECORD IN GRANOLA", State: "HOLD 1 SECOND", Lane: face.Quiet},
		Tap:    &Action{Kind: "say", Lines: []string{"HOLD TO START", "A GRANOLA NOTE", "AND RECORD"}},
		Hold:   &Action{Kind: "granola", Label: "record in Granola"},
		HoldMs: int(DoHold.Milliseconds()), Ident: "granola:record"}, true
}

// granolaTile is the grid's "granola": the key, or a note that Granola is not on this Mac.
func granolaTile(in Input) Key {
	if k, ok := granolaKey(in); ok {
		return k
	}
	return Key{Face: face.Key{Kind: face.Flat, Icon: "notebook", Name: "GRANOLA", State: "NOT INSTALLED", Lane: face.Quiet}}
}

// granolaWord is what the call's key says of Granola: RECORDING or NOT RECORDING, or "" when Granola is not on this
// Mac or the Mac cannot say who records.
func granolaWord(in Input) string {
	g := in.Apps.Granola
	switch {
	case !g.Installed || !g.Known:
		return ""
	case g.Recording:
		return "RECORDING"
	}
	return "NOT RECORDING"
}
