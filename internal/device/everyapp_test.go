package device

import (
	"os"
	"path/filepath"
	"testing"
)

// The app writes AppIdentifier "*" for the profile you make the default, and switches the device to it whenever the
// app in front has no profile of its own. Doctor names each such profile with deckd's keys on it: deckd's own is
// right, and another ("Switchboard", from another plugin, seen 2026-12-08 and 12-09) takes the device from deckd's keys
// at each change of app. Only files inside the profiles folder are read.
func TestDefaultProfilesAreNamedWithDeckdsKeys(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("AAAA.sdProfile/manifest.json", `{"Name":"Switchboard","AppIdentifier":"*","Pages":{"Current":"p1"}}`)
	write("AAAA.sdProfile/Profiles/P1/manifest.json", `{"Controllers":[{"Actions":{"0,0":{"UUID":"com.elgato.streamdeck.system.open"}}}]}`)
	write("BBBB.sdProfile/manifest.json", `{"Name":"deckd","AppIdentifier":"*","Pages":{"Current":"p2"}}`)
	write("BBBB.sdProfile/Profiles/P2/manifest.json", `{"Controllers":[{"Actions":{"0,0":{"UUID":"com.topazoo.deckd.tile"},`+
		`"1,0":{"UUID":"com.topazoo.deckd.tile"},"2,0":{"UUID":"com.topazoo.deckdx.other"}}}]}`)
	write("CCCC.sdProfile/manifest.json", `{"Name":"Photos","AppIdentifier":"com.apple.Photos"}`)
	write("DDDD.sdProfile/manifest.json", `not json`)
	write("EEEE.sdProfile/manifest.json", `{"Name":"Broken","AppIdentifier":"*"}`)
	write("FFFF.sdProfile", "a file")
	got, err := DefaultProfiles(dir, "com.topazoo.deckd")
	want := []DefaultProfile{{Name: "Broken"}, {Name: "Switchboard"}, {Name: "deckd", Keys: 2}}
	if err != nil || len(got) != len(want) || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Fatalf("got %+v, %v; want %+v", got, err, want)
	}
	if _, err := DefaultProfiles(filepath.Join(dir, "none"), "com.topazoo.deckd"); err == nil {
		t.Error("a missing folder read as none")
	}
}
