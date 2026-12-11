package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/topazoo/deckd/internal/bundle"
)

// installHome is a home folder of the test's own, so install never touches the real Stream Deck app, and a working
// folder with no dist in it.
func installHome(t *testing.T) (plugins string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Chdir(t.TempDir())
	return filepath.Join(home, "Library", "Application Support", "com.elgato.StreamDeck", "Plugins", bundle.PluginUUID+".sdPlugin")
}

// With no dist folder (a deckd that Homebrew installed has none), install builds the plugin around its own binary
// and copies that: one command sets the deck up.
func TestInstallBuildsThePluginWhenThereIsNone(t *testing.T) {
	to := installHome(t)
	if code := install([]string{"-yes"}); code != 0 {
		t.Fatalf("install -yes: exit %d", code)
	}
	for _, f := range []string{"manifest.json", filepath.Join("bin", "deckd"), filepath.Join("profiles", "deckd.streamDeckProfile")} {
		if _, err := os.Stat(filepath.Join(to, f)); err != nil {
			t.Errorf("installed plugin lacks %s: %v", f, err)
		}
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("HOME"), ".deckd", bundle.ExtensionDir, "manifest.json")); err != nil {
		t.Errorf("the browser extension was not written: %v", err)
	}
}

// Without -yes it only says what it would do, built plugin or not.
func TestInstallWithoutYesCopiesNothing(t *testing.T) {
	to := installHome(t)
	if code := install(nil); code != 0 {
		t.Fatalf("install: exit %d", code)
	}
	if _, err := os.Stat(to); !os.IsNotExist(err) {
		t.Fatalf("install without -yes wrote %s (%v)", to, err)
	}
}

// A plugin folder named with -from that is not there is an error, not a quiet build of another one.
func TestInstallFromAMissingFolderFails(t *testing.T) {
	to := installHome(t)
	if code := install([]string{"-yes", "-from", filepath.Join(t.TempDir(), "nothing")}); code != 1 {
		t.Fatalf("install from a missing folder: exit %d, want 1", code)
	}
	if _, err := os.Stat(to); !os.IsNotExist(err) {
		t.Fatalf("a failed install wrote %s (%v)", to, err)
	}
}
