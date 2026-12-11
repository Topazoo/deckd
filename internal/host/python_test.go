package host

import (
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/actions"
	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/layout"
)

// The Python example in examples/python, run as deckd runs it: its key, its page with the state it subscribed to,
// and its actions through deckd's checks. It needs python3, and is skipped without it.
func TestThePythonExample(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3 here")
	}
	script, err := filepath.Abs("../../examples/python/counter.py")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Parse([]byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Extensions = map[string]config.Extension{"counter": {Command: []string{py, "-I", script}, Settings: json.RawMessage(`{"start": 5}`)}}
	blank := []string{"blank", "blank", "blank", "blank", "blank"}
	cfg.Grid = [][]string{{"counter:count", "blank", "blank", "blank", "more"}, blank, blank}
	l := &logs{}
	run(t, cfg, l)
	snap := live.Snapshot{Sessions: []live.SessionSnap{{ID: "a", Name: "one", Lane: "decide"}, {ID: "b", Name: "two", Lane: "work"}}}
	var home [layout.N]layout.Key
	waitFor(t, "its key, counting from its settings", func() bool {
		home = draw(cfg, layout.View{}, snap)
		return home[0].Face.Name == "5"
	})
	if home[0].Face.State != "COUNTED" || home[0].Tap == nil || home[0].Tap.View != "counter:count" {
		t.Fatalf("its key: %+v / %+v", home[0].Face, home[0].Tap)
	}
	view := layout.View{Name: "counter:count", Entered: time.Now()}
	var page [layout.N]layout.Key
	waitFor(t, "its page, with the chats that wait", func() bool {
		page = draw(cfg, view, snap)
		return page[2].Face.Name == "ADD ONE" && page[1].Face.State == "1 CHATS WAIT"
	})
	env := &actions.Env{Receipts: actions.NewReceipts(filepath.Join(t.TempDir(), "receipts.jsonl"))}
	ctx := context.Background()
	if o := env.Perform(ctx, *page[2].Tap, false); o.Word != "ADDED" {
		t.Fatalf("ADD ONE: %+v (log %q)", o, l.lines)
	}
	waitFor(t, "the count", func() bool { return draw(cfg, layout.View{}, snap)[0].Face.Name == "6" })
	if o := env.Perform(ctx, *page[3].Hold, false); o.Word != "HOLD IT" {
		t.Fatalf("RESET from a tap: %+v", o)
	}
	if o := env.Perform(ctx, *page[3].Hold, true); o.Word != "RESET" {
		t.Fatalf("RESET from a hold: %+v", o)
	}
	waitFor(t, "the count reset", func() bool { return draw(cfg, layout.View{}, snap)[0].Face.Name == "0" })
}
