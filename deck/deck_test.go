package deck

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/actions"
	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/engine/github"
	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/intake/safe"
	"github.com/topazoo/deckd/internal/layout"
	"github.com/topazoo/deckd/internal/render"
)

// Every field of a public face reaches the face the deck draws, for each kind.
func TestEveryFaceFieldReachesTheDeck(t *testing.T) {
	f := toFace(Face{Kind: Count, Icon: "cloud", Words: "12", State: "UNREAD", Lane: Turn, Mark: MarkPage, Dim: true, Spin: true})
	if f.Kind != face.Count || f.Icon != "cloud" || f.Name != "12" || f.State != "UNREAD" || f.Lane != face.Turn ||
		f.Mark != face.MarkPage || !f.Dim || f.Anim != face.AnimSpin {
		t.Fatalf("count face %+v", f)
	}
	for kind, want := range map[Kind]face.Kind{Tile: face.Tile, Label: face.Flat, Count: face.Count} {
		if got := toFace(Face{Kind: kind}).Kind; got != want {
			t.Errorf("kind %d: %v, want %v", kind, got, want)
		}
	}
	if f := toFace(Face{}); f.Lane != face.Quiet || f.Anim != "" || f.Mark != "" {
		t.Fatalf("an empty face: %+v", f)
	}
	for _, l := range []Lane{Quiet, Turn, Decide, Work, Stall, OK, Notice, Warn} {
		if _, over := render.Draw(toFace(Face{Icon: "cloud", Words: "SKY", State: "CLEAR", Lane: l})); len(over) > 0 {
			t.Errorf("lane %s does not draw: %+v", l, over)
		}
	}
}

// A key's tap, hold, hold length, refusal and ID reach the deck; a hold takes one second unless said otherwise.
func TestKeysAndActionsReachTheDeck(t *testing.T) {
	k := toKey(Key{Tap: Open("https://example.com/a", "a page"), Hold: Run("sky:clear", "7", "all", "clear the sky"),
		NoHold: &Refusal{Word: "CAN'T CLEAR", Why: "NO SKY"}, ID: "sky"})
	if k.Ident != "sky" || k.HoldMs != 1000 || k.NoHold == nil || k.NoHold.Word != "CAN'T CLEAR" || k.NoHold.Why != "NO SKY" {
		t.Fatalf("key %+v", k)
	}
	if k.Tap.Kind != "url" || k.Tap.URL != "https://example.com/a" || k.Tap.Label != "a page" {
		t.Fatalf("tap %+v", k.Tap)
	}
	if k.Hold.Kind != "sky:clear" || k.Hold.ID != "7" || k.Hold.Text != "all" {
		t.Fatalf("hold %+v", k.Hold)
	}
	if got := toKey(Key{Hold: Run("x", "", "", ""), HoldFor: 2500 * time.Millisecond}).HoldMs; got != 2500 {
		t.Fatalf("a 2.5 s hold: %d ms", got)
	}
	if got := toKey(Key{Tap: Copy("text", "")}); got.HoldMs != 0 || got.Hold != nil || got.Tap.Kind != "copy" || got.Tap.Text != "text" {
		t.Fatalf("a copy key %+v", got)
	}
	if g := toAction(GoTo("sky", "north")); g.Kind != "view" || g.View != "sky" || g.ID != "north" {
		t.Fatalf("go to %+v", g)
	}
	back := fromAction(*toAction(&Action{Kind: "k", Link: "https://x", Text: "t", Page: "p", ID: "i", Label: "l"}))
	if back != (Action{Kind: "k", Link: "https://x", Text: "t", Page: "p", ID: "i", Label: "l"}) {
		t.Fatalf("an action did not come back whole: %+v", back)
	}
}

// State is what the deck reads: the time and page, each chat as its key names it, the pull requests in a stable order,
// and what sources published.
func TestStateIsWhatTheDeckReads(t *testing.T) {
	now := time.Date(2026, 3, 4, 10, 30, 0, 0, time.UTC)
	in := layout.Input{Now: now, View: layout.View{Name: "sky", ID: "north"}, Ext: map[string]any{"sky": 3},
		Snap: live.Snapshot{Sessions: []live.SessionSnap{{ID: "s1", Name: "cloud survey", NameSource: "user", Lane: "decide",
			State: "ANSWER?", Since: now.Add(-time.Minute), Cwd: "/tmp/sky", Repo: "sky"}},
			PRs: map[string]github.PR{
				"acme/b#2": {Repo: "acme/b", Number: 2, Title: "two", State: "MERGED", Checks: "pass"},
				"acme/a#1": {Repo: "acme/a", Number: 1, Title: "one", State: "OPEN", Checks: "fail", Review: "APPROVED", Ready: false, URL: "https://github.com/acme/a/pull/1"},
			}}}
	s := stateOf(in)
	if !s.Now.Equal(now) || s.Page != "sky" || s.ID != "north" || s.Data["sky"] != 3 {
		t.Fatalf("state %+v", s)
	}
	if len(s.Chats) != 1 || s.Chats[0] != (Chat{Name: "cloud survey", State: "ANSWER?", Lane: Decide, Since: now.Add(-time.Minute), Folder: "/tmp/sky", Repo: "sky"}) {
		t.Fatalf("chats %+v", s.Chats)
	}
	if len(s.PullRequests) != 2 || s.PullRequests[0].Repo != "acme/a" || !s.PullRequests[0].Open || s.PullRequests[0].Checks != "fail" ||
		s.PullRequests[0].Link != "https://github.com/acme/a/pull/1" || s.PullRequests[1].Open {
		t.Fatalf("pull requests %+v", s.PullRequests)
	}
	if stateOf(layout.Input{}).Page != "home" {
		t.Fatal("no page named: want home")
	}
}

// A whole extension through the public package: a tile on home where the grid names it, the page it opens, and an
// action the deck refuses on a tap, only describes in a dry run, and runs on a hold.
func TestAnExtensionRunsThroughThePublicPackage(t *testing.T) {
	RegisterTile("test-sky", func(s State, n int) []Key {
		state := "NO READING"
		if v, ok := s.Data["test-sky"].(int); ok {
			state = map[bool]string{true: "CLEAR", false: "CLOUDY"}[v == 0]
		}
		return []Key{{Face: Face{Icon: "cloud", Words: "SKY", State: state, Mark: MarkPage}, Tap: GoTo("test-sky", ""), ID: "sky"}}
	})
	RegisterPage("test-sky", func(s State) (string, string, []Key) {
		return "SKY", "NOW", []Key{{Face: Face{Icon: "cloud", Words: "CLEAR IT", State: "HOLD 1 SECOND"},
			Hold: Run("test-sky-clear", "", "", "clear the sky"), ID: "sky:clear"}}
	})
	ran := ""
	RegisterAction("test-sky-clear", Do, func(ctx context.Context, env Env, a Action) Outcome {
		if env.DryRun {
			return Outcome{OK: true, Word: "DRY RUN"}
		}
		out, err := env.Run(ctx, "/bin/echo", "clear")
		if err != nil {
			return Outcome{Word: "FAILED"}
		}
		ran = strings.TrimSpace(string(out))
		return Outcome{OK: true, Word: "CLEARED", Lines: []string{"CLEARED"}}
	})
	cfg, err := config.Parse([]byte(`{"grid": [["test-sky","blank","blank","blank","more"], ["blank","blank","blank","blank","blank"], ["blank","blank","blank","blank","blank"]]}`))
	if err != nil {
		t.Fatal(err)
	}
	in := layout.Input{Now: time.Now(), Cfg: cfg, Mem: layout.NewMemory(), Ext: map[string]any{"test-sky": 0}}
	home := layout.Layout(in)
	if k := home[0]; k.Face.Name != "SKY" || k.Face.State != "CLEAR" || k.Tap == nil || k.Tap.View != "test-sky" {
		t.Fatalf("home key %+v / %+v", k.Face, k.Tap)
	}
	in.View = layout.View{Name: "test-sky", Entered: in.Now}
	page := layout.Layout(in)
	if page[1].Face.Name != "SKY" || page[2].Face.Name != "CLEAR IT" || page[2].Hold == nil || page[2].HoldMs != 1000 {
		t.Fatalf("page %+v / %+v", page[1].Face, page[2])
	}
	env := &actions.Env{Receipts: actions.NewReceipts(filepath.Join(t.TempDir(), "receipts.jsonl")), DryRun: true,
		Run: actions.Runner{Output: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			return []byte(strings.Join(args, " ") + "\n"), nil
		}}}
	ctx := context.Background()
	if o := env.Perform(ctx, *page[2].Hold, false); o.OK {
		t.Fatalf("a tap ran an action of effect Do: %+v", o)
	}
	if o := env.Perform(ctx, *page[2].Hold, true); o.Word != "DRY RUN" || ran != "" {
		t.Fatalf("a hold in a dry run: %+v, ran %q", o, ran)
	}
	env.DryRun = false
	if o := env.Perform(ctx, *page[2].Hold, true); o.Word != "CLEARED" || ran != "clear" {
		t.Fatalf("a hold: %+v, ran %q", o, ran)
	}
}

// An extension's tile that panics costs only its own keys, which say TILE FAILED in red; the deck draws the rest. (A
// panic is rethrown under go test unless the test says it expects one.)
func TestAPanickingTileCostsOnlyItself(t *testing.T) {
	safe.Lenient(t)
	RegisterTile("test-broken", func(State, int) []Key { panic("a bug in an extension") })
	cfg, err := config.Parse([]byte(`{"grid": [["test-broken","blank","blank","blank","more"], ["blank","blank","blank","blank","blank"], ["blank","blank","blank","blank","blank"]]}`))
	if err != nil {
		t.Fatal(err)
	}
	home := layout.Layout(layout.Input{Now: time.Now(), Cfg: cfg, Mem: layout.NewMemory()})
	if home[0].Face.Name != "TILE FAILED" || home[0].Face.State != "test-broken" || home[0].Face.Lane != face.Stall {
		t.Fatalf("the broken tile shows %+v", home[0].Face)
	}
	if home[4].Face.Name != "MORE" {
		t.Fatalf("the rest of home did not draw: %+v", home[4].Face)
	}
}
