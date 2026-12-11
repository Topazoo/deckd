package layout

import (
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/render"
)

// keyWith is the key whose ident is ident, or nil.
func keyWith(keys [N]Key, ident string) *Key {
	for i := range keys {
		if keys[i].Ident == ident {
			return &keys[i]
		}
	}
	return nil
}

// Granola on the call's key, the call's page, MORE and the grid. Without Granola nothing changes and the grid's
// place says so. With it, the call's key says whether the call is recorded, and the key starts a recording only on a
// hold; while Granola records it says so, and a tap brings Granola forward.
func TestGranolaKeys(t *testing.T) {
	x := inp(t, snapOf(), NewMemory())
	x.Apps.MacMic = apps.MacMic{Known: true, Volume: 70}
	x.Apps.Call = apps.Call{App: "meet", Joined: true, Mic: "on", Cam: "on", Hand: "down", Leave: true, Since: x.Now.Add(-12 * time.Minute)}
	views := map[string]View{"home": {}, "call": {Name: "call"}, "more": {Name: "more"}}
	draw := func(view string) [N]Key {
		x.View = views[view]
		return Layout(x)
	}

	if k := draw("home")[14]; k.Ident != "call:page" || k.Face.State != "IN CALL 12M" {
		t.Fatalf("without Granola the call's key is as it was: %+v", k.Face)
	}
	for view := range views {
		for _, k := range draw(view) {
			if strings.HasPrefix(k.Ident, "granola") {
				t.Fatalf("%s has a Granola key without Granola: %+v", view, k.Face)
			}
		}
	}
	if k := granolaTile(x); k.Face.Name != "GRANOLA" || k.Face.State != "NOT INSTALLED" || k.Tap != nil || k.Hold != nil {
		t.Fatalf("the grid's granola without Granola: %+v", k)
	}

	x.Apps.Granola = apps.Granola{Installed: true, Known: true}
	if k := draw("home")[14]; k.Face.State != "NOT RECORDING 12M" || k.Face.Lane != face.Work {
		t.Fatalf("the call's key says it is not recorded: %+v", k.Face)
	}
	rec := keyWith(draw("call"), "granola:record")
	if rec == nil || rec.Face.Name != "RECORD IN GRANOLA" || rec.Face.State != "HOLD 1 SECOND" || rec.Hold == nil ||
		rec.Hold.Kind != "granola" || rec.HoldMs != int(DoHold.Milliseconds()) || rec.Tap == nil || rec.Tap.Kind != "say" {
		t.Fatalf("the call's page starts a recording on a hold only: %+v", rec)
	}
	if keyWith(draw("more"), "granola:record") == nil {
		t.Fatal("MORE has the key, for a recording outside a call")
	}
	if k := granolaTile(x); k.Ident != "granola:record" {
		t.Fatalf("the grid's granola: %+v", k.Face)
	}

	x.Apps.Granola = apps.Granola{Installed: true, Known: true, Recording: true, Since: x.Now.Add(-5 * time.Minute)}
	if k := draw("home")[14]; k.Face.State != "RECORDING 12M" {
		t.Fatalf("the call's key says it is recorded: %+v", k.Face)
	}
	on := keyWith(draw("call"), "granola:recording")
	if on == nil || on.Face.Name != "GRANOLA" || on.Face.State != "RECORDING 5M" || on.Face.Lane != face.Work ||
		on.Face.Mark != face.MarkOut || on.Tap == nil || on.Tap.Kind != "granolaFront" || on.Hold != nil {
		t.Fatalf("while Granola records: %+v", on)
	}

	x.Apps.Call.Share = "on"
	if k := draw("home")[14]; k.Face.State != "SHARING · 12M" {
		t.Fatalf("sharing the screen says so first: %+v", k.Face)
	}
	x.Apps.Call.Share = ""
	x.Apps.Granola = apps.Granola{Installed: true} // a Mac that cannot say who records (before macOS 14.2)
	if k := draw("home")[14]; k.Face.State != "IN CALL 12M" {
		t.Fatalf("not knowing, the call's key says nothing of recording: %+v", k.Face)
	}
	if keyWith(draw("call"), "granola:record") == nil {
		t.Fatal("not knowing, a hold can still start a recording")
	}

	x.Apps.Call.Since = x.Now.Add(-59 * time.Minute)
	x.Apps.Granola = apps.Granola{Installed: true, Known: true}
	faces := []face.Key{draw("home")[14].Face, granolaTile(x).Face}
	x.Apps.Granola = apps.Granola{Installed: true, Known: true, Recording: true, Since: x.Now.Add(-59 * time.Minute)}
	faces = append(faces, draw("home")[14].Face, granolaTile(x).Face)
	x.Apps.Granola = apps.Granola{}
	faces = append(faces, granolaTile(x).Face)
	for _, f := range faces {
		if _, over := render.Draw(f); len(over) > 0 {
			t.Errorf("%q / %q draws with words left out: %v", f.Name, f.State, over)
		}
	}
}
