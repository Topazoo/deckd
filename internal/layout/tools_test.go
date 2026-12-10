package layout

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/config"
)

// A deck with no settings shows nothing about tools someone may not use: no AWS, PLANS, SLACK, browser, docs or
// sites keys, only chats, commands, PRs, Claude use, the microphone and camera, and MORE (2026-12-08: "Atlantis is
// not a feature every developer uses").
func TestADeckWithNoSettingsShowsNoToolKeys(t *testing.T) {
	x := inp(t, snapOf(), NewMemory())
	x.Cfg = bareCfg(t, config.Config{})
	want := [][]string{
		{"chats", "chats", "chats", "allchats", "newchat"},
		{"commands", "prs", "usage", "mic", "camera"},
		{"blank", "blank", "blank", "blank", "more"},
	}
	if g := gridOf(x); !reflect.DeepEqual(g, want) {
		t.Fatalf("grid %v", g)
	}
	k := Layout(x)
	if k[5].Ident != "commands" || k[6].Ident != "prs" || k[14].Tap == nil || k[14].Tap.View != "more" {
		t.Fatalf("commands %q prs %q more %+v", k[5].Ident, k[6].Ident, k[14].Tap)
	}
	for i, key := range k {
		if key.Face.Name == "AWS" || key.Face.Name == "SLACK" || strings.Contains(strings.Join(key.Face.Lines, " "), "PLAN") {
			t.Errorf("key %d is a tool's: %+v", i, key.Face)
		}
	}
}

// With every tool set up, the home is the full grid, key for key as before.
func TestEveryToolSetUpGivesTheFullHome(t *testing.T) {
	if g := gridOf(inp(t, snapOf(), NewMemory())); !reflect.DeepEqual(g, DefaultGrid) {
		t.Fatalf("grid %v", g)
	}
}

// A tool's key in your own grid, while the tool is off, says so and where to turn it on.
func TestAToolKeyInYourOwnGridSaysItsToolIsOff(t *testing.T) {
	x := inp(t, snapOf(), NewMemory())
	row := []string{"blank", "blank", "blank", "blank", "blank"}
	x.Cfg = bareCfg(t, config.Config{Grid: [][]string{{"plans", "blank", "blank", "blank", "more"}, row, row}})
	k := Layout(x)[0]
	if k.Face.Name != "ATLANTIS IS OFF" || k.Face.State != "TURN ON IN SETTINGS" || k.Hold != nil {
		t.Fatalf("%+v", k.Face)
	}
	// With a settings file, a press opens it.
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DECKD_CONFIG", path)
	if config.Path() != path {
		t.Fatalf("settings path %q", config.Path())
	}
	k = Layout(x)[0]
	if k.Tap == nil || k.Tap.Kind != "file" || k.Tap.Path != path {
		t.Fatalf("press: %+v", k.Tap)
	}
}

// With Atlantis off, an "atlantis apply" a chat leaves is a plain command: it is on COMMANDS to copy, its chat's key
// opens the chat, and there is no plan for it and no hold that applies it.
func TestWithAtlantisOffAnApplyIsAPlainCommand(t *testing.T) {
	s := snapOf(withGate(chat("bb02", "infra", "decide", "APPLY", time.Minute), `gh pr comment 7 -R ledgerly/infra --body "atlantis apply -d prod"`, nil))
	x := inp(t, s, NewMemory())
	x.Cfg = bareCfg(t, config.Config{Gates: []string{"merge", "apply"}})
	if n := len(plansOf(x)); n != 0 {
		t.Fatalf("%d plans", n)
	}
	if c := commandsOf(x); len(c) != 1 {
		t.Fatalf("%d commands", len(c))
	}
	if a, ok := offerPage(x, x.Snap.Sessions[0]); ok {
		t.Fatalf("chat key leads to %+v", a)
	}
	if GateOn(x.Cfg, x.Snap.Sessions[0].Gates[0].Gate) {
		t.Fatal("the apply gate is on")
	}
}

// MORE lists the keys your grid leaves off home, so nothing is out of reach, but not the keys of tools that are off:
// a deck with no settings has no PLANS, AWS or SLACK key on MORE either.
func TestMoreLeavesOutToolsThatAreOff(t *testing.T) {
	x := inp(t, snapOf(), NewMemory())
	x.Cfg = bareCfg(t, config.Config{})
	for _, k := range offHome(x) {
		name, _, _ := strings.Cut(k.Ident, ":")
		if _, ok := toolOf[name]; ok {
			t.Errorf("MORE lists %q (%+v)", k.Ident, k.Face)
		}
	}
	// A tool that is on and left off your grid is still on MORE.
	row := []string{"blank", "blank", "blank", "blank", "blank"}
	x.Cfg = bareCfg(t, config.Config{Tools: []string{"atlantis"}, Grid: [][]string{{"chats", "blank", "blank", "blank", "more"}, row, row}})
	found := false
	for _, k := range offHome(x) {
		found = found || k.Ident == "plans"
	}
	if !found {
		t.Error("MORE leaves out PLANS although atlantis is on")
	}
}
