package scripts

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/config"
)

func TestRunReadsTheScriptsJSON(t *testing.T) {
	r := run(context.Background(), config.Script{Command: []string{"/bin/echo", `{"head":"DEPLOY","name":"api prod","state":"GREEN","lane":"ok","armed":true}`}})
	if !r.OK || r.Out.Name != "api prod" || r.Out.Lane != "ok" || !r.Out.Armed {
		t.Fatalf("%+v", r)
	}
	if r := run(context.Background(), config.Script{Command: []string{"/bin/echo", "not json"}}); r.OK || r.Error == "" {
		t.Fatalf("bad output read as good: %+v", r)
	}
	if r := run(context.Background(), config.Script{Command: []string{"/nonexistent/script"}}); r.OK {
		t.Fatalf("missing program read as good: %+v", r)
	}
	// ~/ in an argument is your home, as the settings say: the script reads a file there
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.WriteFile(filepath.Join(home, "key.json"), []byte(`{"name":"from home"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := run(context.Background(), config.Script{Command: []string{"/bin/cat", "~/key.json"}}); !r.OK || r.Out.Name != "from home" {
		t.Fatalf("an argument under ~/: %+v", r)
	}
}

// A script that never stops printing is cut off at the cap at once, not after its timeout.
func TestEndlessOutputIsCutOffAtTheCap(t *testing.T) {
	start := time.Now()
	r := run(context.Background(), config.Script{Command: []string{"/usr/bin/yes"}})
	if r.OK || r.Error != "output over 64 KB" {
		t.Fatalf("%+v", r)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("took %v", d)
	}
}
