package extensions

// EXTENDING.md walks through this file. It is a whole extension, compiled and run by go test: an UNREAD key for
// GitHub notifications. A source reads how many are unread, a home key shows the count, the key opens a page, and the
// page's MARK ALL READ is an action that runs only from a hold.
//
// It lives in a test file so it never reaches anyone's deck, and so it registers from register() below, once. A real
// extension is a file without _test, registering from func init(); its test calls nothing to register, because the
// package's init functions have run before any test starts.

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/actions"
	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/engine/github"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/layout"
	"github.com/topazoo/deckd/internal/render"
	"github.com/topazoo/deckd/internal/sources"
)

// unread is what the source publishes. Keep it a plain value: tiles read it from other goroutines.
type unread struct {
	Count int
}

// unreadSource asks gh how many notifications are unread, every so often, until the deck stops. For real use, run is
// github.Run (gh with its prompts off); for any other program, sources.Run.
func unreadSource(run sources.Runner, every time.Duration) sources.Source {
	return func(ctx context.Context, publish func(any)) {
		for {
			out, err := run(ctx, github.GH, "api", "notifications", "--jq", "length")
			if n, perr := strconv.Atoi(strings.TrimSpace(string(out))); err == nil && perr == nil {
				publish(unread{Count: n})
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(every):
			}
		}
	}
}

// unreadTile is the home key. A tap may only go somewhere, open something or copy: this one opens the page.
func unreadTile(in layout.Input, n int) []layout.Key {
	k := layout.Key{Face: face.Key{Kind: face.Tile, Icon: "github-logo", Name: "GITHUB", State: "NOT READ YET", Lane: face.Quiet, Mark: face.MarkPage},
		Tap: &layout.Action{Kind: "view", View: "unread", Label: "github notifications"}, Ident: "unread"}
	if u, ok := in.Ext["unread"].(unread); ok {
		k.Face.State = "ALL READ"
		if u.Count > 0 {
			k.Face.State, k.Face.Lane = strconv.Itoa(u.Count)+" UNREAD", face.Turn
		}
	}
	return []layout.Key{k}
}

// unreadPage is the page the key opens: BACK and the title come first on their own; these keys follow.
func unreadPage(in layout.Input) (title, state string, keys []layout.Key) {
	open := layout.Key{Face: face.Key{Kind: face.Tile, Icon: "github-logo", Name: "OPEN ON GITHUB", Lane: face.Quiet, Mark: face.MarkOut},
		Tap: &layout.Action{Kind: "url", URL: "https://github.com/notifications", Label: "github notifications"}, Ident: "unread:open"}
	clear := layout.Key{Face: face.Key{Kind: face.Tile, Icon: "check-circle", Name: "MARK ALL READ", State: "HOLD 1 SECOND", Lane: face.Quiet},
		Hold: &layout.Action{Kind: "unreadClear", Label: "mark GitHub notifications read"}, HoldMs: int(layout.DoHold.Milliseconds()),
		Ident: "unread:clear"}
	return "GITHUB", "NOTIFICATIONS", []layout.Key{open, clear}
}

// unreadClear marks every notification read. Its effect is Do, so the deck runs it only from a completed hold, writes
// a receipt before and after, and in a dry run (deckd preview) only says what it would run.
func unreadClear(ctx context.Context, e *actions.Env, a layout.Action) actions.Result {
	cmd := []string{github.GH, "api", "-X", "PUT", "notifications"}
	if e.DryRun {
		return actions.Result{OK: true, Word: "DRY RUN", Cmd: cmd}
	}
	if out, err := e.Run.Output(ctx, cmd[0], cmd[1:]...); err != nil {
		return actions.Result{Word: "FAILED", Cmd: cmd, Out: string(out)}
	}
	return actions.Result{OK: true, Word: "ALL READ", Cmd: cmd}
}

var registerOnce sync.Once

// register is what the extension's init function does: four names, one per part.
func register() {
	registerOnce.Do(func() {
		sources.Register("unread", unreadSource(github.Run, 2*time.Minute))
		layout.RegisterTile("unread", layout.TileFunc(unreadTile))
		layout.RegisterPage("unread", unreadPage)
		actions.Register("unreadClear", actions.Handler{Effect: actions.Do, Run: unreadClear})
	})
}

func TestTheUnreadExtension(t *testing.T) {
	register()

	// The source, with gh answered by a stand-in.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got := make(chan any, 1)
	fakeGH := func(ctx context.Context, name string, args ...string) ([]byte, error) { return []byte("3\n"), nil }
	go unreadSource(fakeGH, time.Hour)(ctx, func(v any) { got <- v })
	if v := <-got; v != (unread{Count: 3}) {
		t.Fatalf("published %v", v)
	}

	// The key, where the settings' grid puts it, drawn the way the deck draws it.
	path := filepath.Join(t.TempDir(), "config.json")
	grid := `{"grid": [["unread","blank","blank","blank","more"], ["blank","blank","blank","blank","blank"], ["blank","blank","blank","blank","blank"]]}`
	if err := os.WriteFile(path, []byte(grid), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil || len(cfg.Check()) > 0 || len(layout.CheckGrid(cfg.Grid)) > 0 {
		t.Fatalf("settings: %v %v %v", err, cfg.Check(), layout.CheckGrid(cfg.Grid))
	}
	in := layout.Input{Now: time.Now(), Cfg: cfg, Mem: layout.NewMemory(), Ext: map[string]any{"unread": unread{Count: 3}}}
	home := layout.Layout(in)
	if k := home[0]; k.Face.State != "3 UNREAD" || k.Face.Lane != face.Turn || k.Tap == nil || k.Tap.View != "unread" {
		t.Fatalf("home key: %+v %+v", k.Face, k.Tap)
	}

	// The page it opens: 0 is BACK, 1 the title, and the page's own keys start at 2.
	in.View = layout.View{Name: "unread", Entered: in.Now}
	page := layout.Layout(in)
	if page[2].Face.Name != "OPEN ON GITHUB" || page[3].Face.Name != "MARK ALL READ" || page[3].Hold == nil {
		t.Fatalf("page: %+v / %+v", page[2].Face, page[3].Face)
	}

	// Every key draws: render.Draw reports anything that would not fit or could not be drawn, such as a word too
	// long for the key or an icon that is not in internal/render/icons. The result words go through it too.
	done := page[3].Face
	done.Flash = "ALL READ"
	for _, f := range []face.Key{home[0].Face, page[2].Face, page[3].Face, done} {
		if _, problems := render.Draw(f); len(problems) > 0 {
			t.Errorf("%s: %+v", f.Name, problems)
		}
	}

	// The action: a tap is refused, a hold in a dry run says what it would do, a real hold runs it.
	ran := ""
	env := &actions.Env{Receipts: actions.NewReceipts(filepath.Join(t.TempDir(), "receipts.jsonl")), DryRun: true,
		Run: actions.Runner{Output: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			ran = strings.Join(args, " ")
			return nil, nil
		}}}
	if o := env.Perform(ctx, *page[3].Hold, false); o.Word != "HOLD IT" {
		t.Fatalf("a tap: %+v", o)
	}
	if o := env.Perform(ctx, *page[3].Hold, true); o.Word != "DRY RUN" || ran != "" {
		t.Fatalf("a hold in a dry run: %+v, ran %q", o, ran)
	}
	env.DryRun = false
	if o := env.Perform(ctx, *page[3].Hold, true); o.Word != "ALL READ" || ran != "api -X PUT notifications" {
		t.Fatalf("a hold: %+v, ran %q", o, ran)
	}
}
