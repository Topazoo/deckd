package device

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// profiles writes a ProfilesV3 folder the way the Stream Deck app lays it out (seen in app 7.6): a profile is
// <ID>.sdProfile with a manifest naming its current page; a page is Profiles/<ID> with its keys under Controllers.
func profiles(t *testing.T, each map[string]profileFixture) string {
	t.Helper()
	root := t.TempDir()
	for id, p := range each {
		dir := filepath.Join(root, strings.ToUpper(id)+".sdProfile")
		page := filepath.Join(dir, "Profiles", strings.ToUpper(p.page))
		if err := os.MkdirAll(page, 0o700); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(dir, "manifest.json"), map[string]any{"Name": p.name, "Pages": map[string]any{"Current": p.page}, "Version": "3.0"})
		actions := map[string]any{}
		for i, uuid := range p.keys {
			actions[fmt.Sprintf("%d,%d", i%5, i/5)] = map[string]any{"UUID": uuid, "Plugin": map[string]any{"UUID": strings.Join(strings.Split(uuid, ".")[:3], ".")}}
		}
		write(t, filepath.Join(page, "manifest.json"), map[string]any{"Controllers": []any{map[string]any{"Actions": actions, "Type": "Keypad"}}})
	}
	return root
}

type profileFixture struct {
	name, page string
	keys       []string
}

func write(t *testing.T, path string, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func devicesJSON(profile string) []byte {
	return []byte(`{"PreferredDevice":"@@(1)[4057/128/TESTSERIAL]",
		"@(1)[4057/128/TESTSERIAL]":{"map_dev_brightness":80,"DeviceName":"Stream Deck","ESDProfilesInfo":{"ESDProfilesPreferred":"` + profile + `"}},
		"@(0)[]":{"DeviceName":"Stream Deck","ESDProfilesInfo":{"ESDProfilesPreferred":"c6cb8f71-0000-0000-0000-000000000000"}}}`)
}

func TestWhichProfileTheDeviceShows(t *testing.T) {
	const plugin = "com.topazoo.deckd"
	ours := make([]string, 15)
	for i := range ours {
		ours[i] = plugin + ".tile"
	}
	root := profiles(t, map[string]profileFixture{
		"11111111-aaaa-4bbb-8ccc-000000000001": {name: "deckd", page: "22222222-aaaa-4bbb-8ccc-000000000002", keys: ours},
		"33333333-aaaa-4bbb-8ccc-000000000003": {name: "Other", page: "44444444-aaaa-4bbb-8ccc-000000000004", keys: []string{"com.example.other.queue", "com.topazoo.deckdx.tile"}},
	})

	got, err := DeviceProfiles(devicesJSON("33333333-aaaa-4bbb-8ccc-000000000003"), root, plugin)
	if err != nil || len(got) != 1 {
		t.Fatalf("another profile: %+v, %v", got, err)
	}
	if g := got[0]; g.Device != "Stream Deck" || g.Profile != "Other" || !g.Found || g.Keys != 0 {
		t.Fatalf("another profile: %+v (a plugin whose id only starts the same, deckdx, is not ours)", g)
	}

	got, err = DeviceProfiles(devicesJSON("11111111-aaaa-4bbb-8ccc-000000000001"), root, plugin)
	if err != nil || len(got) != 1 || got[0].Profile != "deckd" || got[0].Keys != 15 {
		t.Fatalf("our profile: %+v, %v", got, err)
	}

	got, err = DeviceProfiles(devicesJSON("dead0000-0000-0000-0000-000000000000"), root, plugin)
	if err != nil || len(got) != 1 || got[0].Found || got[0].Profile != "dead0000-0000-0000-0000-000000000000" {
		t.Fatalf("a profile with no folder: %+v, %v", got, err)
	}

	for name, in := range map[string][]byte{
		"not JSON":  []byte("<plist>"),
		"no device": []byte(`{"PreferredDevice":"@@(1)[x]"}`),
	} {
		if got, err := DeviceProfiles(in, root, plugin); err == nil {
			t.Errorf("%s: no error, got %+v", name, got)
		}
	}

	// A profile folder that is a link to somewhere else is never followed: it reads as no folder at all.
	outside := profiles(t, map[string]profileFixture{
		"e0e0e0e0-0000-0000-0000-000000000000": {name: "Elsewhere", page: "e1e1e1e1-0000-0000-0000-000000000000", keys: ours},
	})
	if err := os.Symlink(filepath.Join(outside, "E0E0E0E0-0000-0000-0000-000000000000.sdProfile"), filepath.Join(root, "E0E0E0E0-0000-0000-0000-000000000000.sdProfile")); err != nil {
		t.Fatal(err)
	}
	got, err = DeviceProfiles(devicesJSON("e0e0e0e0-0000-0000-0000-000000000000"), root, plugin)
	if err != nil || len(got) != 1 || got[0].Found || got[0].Keys != 0 {
		t.Fatalf("a linked profile folder: %+v, %v", got, err)
	}

	// A profile whose manifest names no current page, or a page with no folder: an error, not a guess.
	bad := filepath.Join(root, "BAD00000-0000-0000-0000-000000000000.sdProfile")
	if err := os.MkdirAll(filepath.Join(bad, "Profiles"), 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(bad, "manifest.json"), map[string]any{"Name": "Half", "Pages": map[string]any{}})
	if got, err := DeviceProfiles(devicesJSON("bad00000-0000-0000-0000-000000000000"), root, plugin); err != nil || len(got) != 1 || !strings.Contains(got[0].Err, "no current page") || got[0].Keys != 0 {
		t.Errorf("no current page: %+v, %v", got, err)
	}
	write(t, filepath.Join(bad, "manifest.json"), map[string]any{"Name": "Half", "Pages": map[string]any{"Current": "ffff0000-0000-0000-0000-000000000000"}})
	if got, err := DeviceProfiles(devicesJSON("bad00000-0000-0000-0000-000000000000"), root, plugin); err != nil || len(got) != 1 || !strings.Contains(got[0].Err, "has no folder") || got[0].Profile != "Half" {
		t.Errorf("a current page with no folder: %+v, %v", got, err)
	}

	// Two devices, one on deckd and one whose profile cannot be read: both are reported, each with its own answer.
	two := []byte(`{"@(1)[4057/128/TESTSERIAL]":{"DeviceName":"Stream Deck","ESDProfilesInfo":{"ESDProfilesPreferred":"11111111-aaaa-4bbb-8ccc-000000000001"}},
		"@(1)[4057/99/OTHERSERIAL]":{"DeviceName":"Stream Deck XL","ESDProfilesInfo":{"ESDProfilesPreferred":"bad00000-0000-0000-0000-000000000000"}}}`)
	got, err = DeviceProfiles(two, root, plugin)
	if err != nil || len(got) != 2 {
		t.Fatalf("two devices: %+v, %v", got, err)
	}
	for _, g := range got {
		if g.Device == "Stream Deck" && (g.Keys != 15 || g.Err != "") || g.Device == "Stream Deck XL" && (g.Keys != 0 || g.Err == "") {
			t.Errorf("two devices: %+v", g)
		}
	}
}
