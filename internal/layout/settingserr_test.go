package layout

import (
	"os"
	"path/filepath"
	"testing"
)

// A settings file that does not read is shown: MORE on home says SETTINGS ERROR, and the SETTINGS key on MORE says the
// file has an error and still opens it. It used to become the defaults with no sign on the deck (audit 2026-12-08).
func TestASettingsErrorShows(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(`{"gates":}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DECKD_CONFIG", p)
	t.Cleanup(func() { SetSettingsProblem("") })
	x := inp(t, snapOf(), NewMemory())
	settings := func() Key {
		x.View = View{Name: "more"}
		for _, k := range Layout(x) {
			if k.Ident == "more:settings" {
				return k
			}
		}
		t.Fatal("no SETTINGS key on MORE")
		return Key{}
	}
	if k := settings(); k.Face.State != "OPENS THE FILE" {
		t.Fatalf("with good settings: %+v", k.Face)
	}
	SetSettingsProblem(p + ": invalid character '}' looking for beginning of value")
	if k := settings(); k.Face.State != "FILE HAS AN ERROR" || k.Tap == nil || k.Tap.Path != p {
		t.Fatalf("with an error: %+v %+v", k.Face, k.Tap)
	}
	x.View = View{Name: "home"}
	if k := moreKey(x); k.Face.State != "SETTINGS ERROR" {
		t.Fatalf("MORE on home: %+v", k.Face)
	}
	SetSettingsProblem("")
	if k := moreKey(x); k.Face.State == "SETTINGS ERROR" {
		t.Fatalf("MORE once fixed: %+v", k.Face)
	}
}
