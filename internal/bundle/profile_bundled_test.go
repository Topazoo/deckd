package bundle

import (
	"archive/zip"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The plugin bundles its profile and lists it in the manifest: the app switches a device only to a profile the
// plugin's manifest lists, never to one imported by hand (Elgato's SDK, switchToProfile). It installs on the deck's
// first ask, after the app asks the user, whichever way the plugin was installed.
func TestThePluginBundlesItsProfile(t *testing.T) {
	out := t.TempDir()
	bin := filepath.Join(out, "deckd")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	dir, err := Plugin(out, bin, false)
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Profiles []struct {
			Name                        string
			DeviceType                  *int
			Readonly                    *bool
			AutoInstall                 *bool
			DontAutoSwitchWhenInstalled *bool
		}
	}
	b, _ := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err := json.Unmarshal(b, &m); err != nil || len(m.Profiles) != 1 {
		t.Fatalf("manifest profiles %v %+v", err, m.Profiles)
	}
	p := m.Profiles[0]
	if p.Name != ProfileName || p.DeviceType == nil || *p.DeviceType != 0 || p.AutoInstall == nil || *p.AutoInstall ||
		p.DontAutoSwitchWhenInstalled == nil || *p.DontAutoSwitchWhenInstalled || p.Readonly == nil || *p.Readonly {
		t.Errorf("profile entry %+v", p)
	}
	z, err := zip.OpenReader(filepath.Join(dir, ProfileName+".streamDeckProfile"))
	if err != nil {
		t.Fatalf("the bundled profile: %v", err)
	}
	defer z.Close()
	if len(z.File) < 3 {
		t.Errorf("the bundled profile holds %d files", len(z.File))
	}
}
