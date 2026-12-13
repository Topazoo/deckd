package device

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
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

// Smart Profiles are the profiles that belong to one app: only their names and apps are read.
func TestSmartProfilesNameTheirApps(t *testing.T) {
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
	write("AAAA.sdProfile/manifest.json", `{"Name":"Default","AppIdentifier":"*"}`)
	write("BBBB.sdProfile/manifest.json", `{"Name":"Meetings","AppIdentifier":"us.zoom.xos","Pages":{"Current":"p1"}}`)
	write("CCCC.sdProfile/manifest.json", `{"Name":"Plain"}`)
	write("DDDD.sdProfile/manifest.json", `{"AppIdentifier":"com.apple.Photos"}`)
	got, err := SmartProfiles(dir)
	want := []SmartProfile{{Name: "DDDD", App: "com.apple.Photos"}, {Name: "Meetings", App: "us.zoom.xos"}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %+v, %v; want %+v", got, err, want)
	}
}

// A device's profile that holds some of deckd's keys names the places that hold none, by "column,row".
func TestADeviceProfileNamesThePlacesWithoutDeckdKeys(t *testing.T) {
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
	actions := []string{}
	for row := 0; row < 3; row++ {
		for col := 0; col < 5; col++ {
			uuid := "com.topazoo.deckd.tile"
			if (col == 0 && row == 0) || (col == 4 && row == 2) {
				uuid = "com.example.other.action"
			}
			actions = append(actions, fmt.Sprintf(`"%d,%d":{"UUID":%q}`, col, row, uuid))
		}
	}
	write("ABCD.sdProfile/manifest.json", `{"Name":"deckd","Pages":{"Current":"p1"}}`)
	write("ABCD.sdProfile/Profiles/P1/manifest.json", `{"Controllers":[{"Actions":{`+strings.Join(actions, ",")+`}}]}`)
	got, err := DeviceProfiles([]byte(`{"DECK1":{"DeviceName":"Stream Deck","ESDProfilesInfo":{"ESDProfilesPreferred":"ABCD"}}}`), dir, "com.topazoo.deckd")
	if err != nil || len(got) != 1 || got[0].Keys != 13 || !slices.Equal(got[0].Missing, []int{1, 15}) {
		t.Fatalf("got %+v, %v", got, err)
	}
}
