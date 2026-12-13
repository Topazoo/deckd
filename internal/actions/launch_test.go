package actions

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/layout"
)

// A launcher with no match starts its chat with its prompt as it is, from a tap, or plain claude with no prompt; a
// launcher with a match starts only from a copied link (customization review, S9).
func TestAFixedLauncherStartsItsChat(t *testing.T) {
	env, calls := testEnv(t)
	dir := filepath.Dir(env.Receipts.Path())
	env.Cfg.Launchers = append(env.Cfg.Launchers, config.Launcher{Name: "Standup", Dir: dir, Prompt: "/standup today"},
		config.Launcher{Name: "Plain", Dir: dir}, config.Launcher{Name: "Gone", Dir: filepath.Join(dir, "gone")})
	if out := env.Perform(context.Background(), layout.Action{Kind: "launch", ID: "Standup"}, false); !out.OK || out.Word != "STARTED" {
		t.Fatalf("%+v", out)
	}
	if script := (*calls)[0].args[1]; !strings.Contains(script, "cd '"+dir+"' && claude '/standup today'") {
		t.Fatalf("script %q", script)
	}
	if out := env.Perform(context.Background(), layout.Action{Kind: "launch", ID: "Plain"}, false); !out.OK {
		t.Fatalf("%+v", out)
	}
	if script := (*calls)[1].args[1]; !strings.Contains(script, "do script \"cd '"+dir+"' && claude\"") {
		t.Fatalf("plain: %q", script)
	}
	for id, word := range map[string]string{"Case": "NO LAUNCHER", "Nobody": "NO LAUNCHER", "Gone": "NO FOLDER"} {
		if out := env.Perform(context.Background(), layout.Action{Kind: "launch", ID: id}, false); out.OK || out.Word != word {
			t.Errorf("%s: %+v, want %s", id, out, word)
		}
	}
	if len(*calls) != 2 {
		t.Fatalf("%d calls", len(*calls))
	}
}

// A launcher with no match and {link} in its prompt starts nothing: there is no link to put there.
func TestAFixedLauncherWithALinkInItsPromptStartsNothing(t *testing.T) {
	env, calls := testEnv(t)
	env.Cfg.Launchers = append(env.Cfg.Launchers, config.Launcher{Name: "Odd", Dir: filepath.Dir(env.Receipts.Path()), Prompt: "/investigate {link}"})
	if out := env.Perform(context.Background(), layout.Action{Kind: "launch", ID: "Odd"}, false); out.OK || out.Word != "BAD PROMPT" {
		t.Fatalf("%+v", out)
	}
	if len(*calls) != 0 {
		t.Fatalf("%d calls", len(*calls))
	}
}

// The Stream Deck app comes forward by its bundle id; a dry run runs nothing.
func TestTheStreamDeckAppComesForward(t *testing.T) {
	env, calls := testEnv(t)
	if out := env.Perform(context.Background(), layout.Action{Kind: "streamdeckApp"}, true); !out.OK || out.Word != "OPENED" {
		t.Fatalf("%+v", out)
	}
	if c := (*calls)[0]; c.name != "/usr/bin/open" || strings.Join(c.args, " ") != "-b com.elgato.StreamDeck" {
		t.Fatalf("ran %s %v", c.name, c.args)
	}
	env.DryRun = true
	if out := env.Perform(context.Background(), layout.Action{Kind: "streamdeckApp"}, true); out.Word != "DRY RUN" || len(*calls) != 1 {
		t.Fatalf("dry run: %+v, %d calls", out, len(*calls))
	}
}
