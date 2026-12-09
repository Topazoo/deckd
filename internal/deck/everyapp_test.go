package deck

import (
	"os"
	"path/filepath"
	"testing"
)

// A profile linked to every app ("*", seen 2026-12-08 on "Switchboard", from another plugin) can take the device from
// deckd's profile when apps change, so doctor names it. Only a profile's own manifest is read, inside the folder.
func TestProfilesLinkedToEveryAppAreNamed(t *testing.T) {
	dir := t.TempDir()
	for id, m := range map[string]string{
		"AAAA": `{"Name":"Switchboard","AppIdentifier":"*"}`,
		"BBBB": `{"Name":"deckd"}`,
		"CCCC": `{"Name":"Photos","AppIdentifier":"com.apple.Photos"}`,
		"DDDD": `not json`,
	} {
		d := filepath.Join(dir, id+".sdProfile")
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "manifest.json"), []byte(m), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "EEEE.sdProfile"), []byte("a file"), 0o600); err != nil {
		t.Fatal(err)
	}
	names, err := EveryAppProfiles(dir)
	if err != nil || len(names) != 1 || names[0] != "Switchboard" {
		t.Fatalf("%q %v", names, err)
	}
	if _, err := EveryAppProfiles(filepath.Join(dir, "none")); err == nil {
		t.Error("a missing folder read as none")
	}
}
