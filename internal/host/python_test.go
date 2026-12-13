package host

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/actions"
	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/layout"
	"github.com/topazoo/deckd/internal/wire"
)

// python is the Python a Mac has without Homebrew (3.9), else any python3; the test is skipped without one.
func python(t *testing.T) string {
	t.Helper()
	if _, err := os.Stat("/usr/bin/python3"); err == nil {
		return "/usr/bin/python3"
	}
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3 here")
	}
	return py
}

// node is the Node.js on this machine's PATH; the test is skipped without one.
func node(t *testing.T) string {
	t.Helper()
	n, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node here")
	}
	return n
}

// pythonExtension runs one of the repository's Python files as the extension name, its tile in the grid's middle.
func pythonExtension(t *testing.T, name, script, tile, settings string) (*config.Config, *logs) {
	t.Helper()
	return scriptExtension(t, name, []string{python(t), "-I"}, script, tile, settings)
}

// scriptExtension runs one of the repository's files with the program before it, as the extension name, its tile in
// the grid's middle.
func scriptExtension(t *testing.T, name string, program []string, script, tile, settings string) (*config.Config, *logs) {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("..", "..", script))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Parse([]byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Extensions = map[string]config.Extension{name: {Command: append(program, path), Settings: json.RawMessage(settings)}}
	blank := []string{"blank", "blank", "blank", "blank", "blank"}
	cfg.Grid = [][]string{{name + ":" + tile, "blank", "blank", "blank", "more"}, blank, blank}
	l := &logs{}
	// A real interpreter gets deckd's own time to answer initialize, not the fast timings' 2 s: with the whole suite
	// under -race on a busy Mac, python3 has taken longer than 2 s to start, every time it was started again.
	started := fast
	started.initialize = defaults.initialize
	runWith(t, cfg, l, started)
	return cfg, l
}

// The counter, by hand, with deckd.py and with deckd.mjs, as deckd runs it: its key counting from its settings, its
// page with the chats that wait, ADD ONE from a tap, and RESET only from a hold.
func TestTheCounters(t *testing.T) {
	py := func(t *testing.T) []string { return []string{python(t), "-I"} }
	js := func(t *testing.T) []string { return []string{node(t)} }
	for _, c := range []struct {
		name    string
		program func(*testing.T) []string
		script  string
		page    string
		library bool // written with one of the libraries, which subscribe to all deckd has
	}{
		{"counter", py, "examples/protocol/counter.py", "count", false},
		{"counter-lib", py, "sdk/python/examples/counter.py", "counter", true},
		{"counter-ts", js, "sdk/typescript/examples/counter.mjs", "counter", true},
	} {
		t.Run(c.script, func(t *testing.T) {
			cfg, l := scriptExtension(t, c.name, c.program(t), c.script, "count", `{"start": 5}`)
			snap := live.Snapshot{Sessions: []live.SessionSnap{{ID: "a", Name: "one", Lane: "decide"}, {ID: "b", Name: "two", Lane: "work"}}}
			var home [layout.N]layout.Key
			waitFor(t, "its key, counting from its settings", func() bool {
				home = draw(cfg, layout.View{}, snap)
				return home[0].Face.Name == "5"
			})
			if home[0].Face.State != "COUNTED" || home[0].Tap == nil || home[0].Tap.View != c.name+":"+c.page {
				t.Fatalf("its key: %+v / %+v", home[0].Face, home[0].Tap)
			}
			if x := lookup(c.name); c.library && x != nil {
				x.mu.Lock()
				got := slices.Clone(x.man.Subscribe)
				x.mu.Unlock()
				if !slices.Equal(got, wire.Subscriptions) {
					t.Fatalf("the library subscribes to %v; deckd has %v", got, wire.Subscriptions)
				}
			}
			view := layout.View{Name: c.name + ":" + c.page, Entered: time.Now()}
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
			// The page again, as the deck draws it before a press on it: drawn only on home while the count came, it may
			// have closed (pageGone), and a closed page's keys answer GONE (seen once in CI, on #73).
			waitFor(t, "its page again", func() bool {
				page = draw(cfg, view, snap)
				return page[3].Hold != nil
			})
			if o := env.Perform(ctx, *page[3].Hold, false); o.Word != "HOLD IT" {
				t.Fatalf("RESET from a tap: %+v", o)
			}
			if o := env.Perform(ctx, *page[3].Hold, true); o.Word != "RESET" {
				t.Fatalf("RESET from a hold: %+v", o)
			}
			waitFor(t, "the count reset", func() bool { return draw(cfg, layout.View{}, snap)[0].Face.Name == "0" })
		})
	}
}

// The focus timer, a ring drawn in plain Python each second: a tap starts it, and it shows the time left on a
// picture of its own; a tap cannot stop it, a hold does.
func TestThePythonFocusTimer(t *testing.T) {
	cfg, l := pythonExtension(t, "focus", "sdk/python/examples/focus.py", "timer", `{"minutes": 2}`)
	var k layout.Key
	waitFor(t, "the timer", func() bool { // its own key, not the host's FOCUS STARTING
		k = draw(cfg, layout.View{}, live.Snapshot{})[0]
		return k.Face.Name == "FOCUS" && k.Face.State == "TAP FOR 2 MIN"
	})
	if k.Tap == nil {
		t.Fatalf("the timer: %+v", k.Face)
	}
	env := &actions.Env{Receipts: actions.NewReceipts(filepath.Join(t.TempDir(), "receipts.jsonl"))}
	ctx := context.Background()
	if o := env.Perform(ctx, *k.Tap, false); o.Word != "STARTED" {
		t.Fatalf("a tap: %+v (log %q)", o, l.lines)
	}
	waitFor(t, "the ring", func() bool {
		k = draw(cfg, layout.View{}, live.Snapshot{})[0]
		return strings.HasPrefix(k.Face.Name, "2:00") || strings.HasPrefix(k.Face.Name, "1:5")
	})
	if !strings.HasPrefix(k.Face.Image, "data:") || k.Hold == nil {
		t.Fatalf("running: %+v, hold %+v", k.Face, k.Hold)
	}
	if o := env.Perform(ctx, *k.Hold, false); o.Word != "HOLD IT" {
		t.Fatalf("a tap on stop: %+v", o)
	}
	if o := env.Perform(ctx, *k.Hold, true); o.Word != "STOPPED" {
		t.Fatalf("a hold on stop: %+v", o)
	}
	waitFor(t, "the timer stopped", func() bool {
		f := draw(cfg, layout.View{}, live.Snapshot{})[0].Face
		return f.Name == "FOCUS" && f.State == "TAP FOR 2 MIN"
	})
}

// The equalizer: its home key is a small equalizer of its own that opens SOUND, where the bars stand across the two
// bottom rows, kept moving by the example's own thread.
func TestThePythonEqualizer(t *testing.T) {
	cfg, l := pythonExtension(t, "eq", "sdk/python/examples/equalizer.py", "equalizer", `{}`)
	waitFor(t, "the home key", func() bool {
		f := draw(cfg, layout.View{}, live.Snapshot{})[0].Face
		return f.Kind == face.Levels && len(f.Levels) == 5 && f.Mark == face.MarkPage
	})
	view := layout.View{Name: "eq:sound", Entered: time.Now()}
	var page [layout.N]layout.Key
	waitFor(t, "the page", func() bool {
		page = draw(cfg, view, live.Snapshot{})
		return page[5].Face.Kind == face.Levels
	})
	for i := 5; i < layout.N; i++ {
		if f := page[i].Face; f.Kind != face.Levels || f.Wide != 5 || f.Tall != 2 || len(f.Levels) != 20 || !f.Segments || !f.HoldPeaks {
			t.Fatalf("key %d: %+v (log %q)", i, f, l.lines)
		}
	}
	if m := page[2].Face; m.Kind != face.Meter || m.Name != "LEVEL" || m.Pct == nil || m.WarnAt != 0.6 {
		t.Fatalf("LEVEL: %+v", m)
	}
	first := page[5].Face.Levels[0]
	waitFor(t, "the bars to move", func() bool { return draw(cfg, view, live.Snapshot{})[5].Face.Levels[0] != first })
}
