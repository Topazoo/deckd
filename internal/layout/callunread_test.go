package layout

import (
	"testing"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/render"
)

// When neither mic nor camera can be read, the hand and leave keys that were read stay (audit 2026-12-08), and a
// read waiting on macOS's question says to answer it.
func TestUnreadMicAndCameraKeepWhatWasRead(t *testing.T) {
	var in Input
	in.Apps.Call = apps.Call{App: "zoom", Joined: true, Leave: true, Hand: "down"}
	ids := []string{}
	for _, k := range callKeys(in) {
		ids = append(ids, k.Ident)
	}
	want := []string{"call:unknown", "", "call:hand", "call:leave", "call:front"}
	for i := range want {
		if i >= len(ids) || ids[i] != want[i] {
			t.Fatalf("row %q, want %q", ids, want)
		}
	}
	in.Apps.Call.Err = "ASKING"
	row := callKeys(in)
	if k := row[0]; k.Face.Name != "ANSWER THE MAC" || k.Face.State != "TO READ ZOOM" || k.Tap != nil {
		t.Fatalf("a read waiting on the Mac's question: %+v %+v", k.Face, k.Tap)
	}
	for _, k := range row { // every word drawn: the first try dropped QUESTION unseen
		if _, over := render.Draw(k.Face); len(over) > 0 {
			t.Errorf("%s: %+v", k.Ident, over)
		}
	}
}
