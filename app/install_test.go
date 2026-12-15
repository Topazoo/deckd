package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/topazoo/deckd/internal/bundle"
	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/layout"
)

// installHome is a home folder of the test's own, so install never touches the real Stream Deck app, and a working
// folder with no dist in it.
func installHome(t *testing.T) (plugins string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DECKD_CONFIG", "")
	t.Setenv("CLAUDE_DECK_CONFIG", "")
	t.Chdir(t.TempDir())
	return filepath.Join(home, "Library", "Application Support", "com.elgato.StreamDeck", "Plugins", bundle.PluginUUID+".sdPlugin")
}

func TestConsoleInstall(t *testing.T) {
	to := installHome(t)
	path := config.Path()
	if code := install([]string{"-console"}); code != 0 {
		t.Fatal("preview failed", code)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("dry run wrote settings")
	}
	// This unrelated bundle must never be installed by a Homebrew invocation.
	stale := filepath.Join("dist", bundle.PluginUUID+".sdPlugin")
	if err := os.MkdirAll(stale, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stale, "manifest.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := install([]string{"-console", "-yes"}); code != 0 {
		t.Fatal("install failed", code)
	}
	if _, err := os.Stat(filepath.Join(to, "bin", "deckd")); err != nil {
		t.Fatal("stale bundle selected", err)
	}
	cfg, err := config.Load(path)
	if err != nil || !cfg.Console || !cfg.EaselEnabled() || cfg.GateOn("merge") || len(cfg.Extensions) != 0 {
		t.Fatal("invalid Console defaults", err)
	}
	grid := cfg.HomeGrid()
	if len(grid) != 3 || len(layout.CheckGrid(grid)) != 0 || grid[2][4] != "consolemic" || grid[2][3] != "consolecamera" {
		t.Fatal("incorrect Console layout", grid, layout.CheckGrid(grid))
	}
}

func TestConsoleKeepsExistingSetup(t *testing.T) {
	installHome(t)
	path := filepath.Join(t.TempDir(), "custom.json")
	t.Setenv("DECKD_CONFIG", path)
	const original = `{"console":false,"layouts":{"home":[["my-layout"]]}}`
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := install([]string{"-console", "-yes"}); code != 0 {
		t.Fatal("upgrade failed", code)
	}
	b, err := os.ReadFile(path)
	if err != nil || string(b) != original {
		t.Fatal("upgrade touched existing settings", err)
	}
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
