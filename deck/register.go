package deck

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/topazoo/deckd/internal/actions"
	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/layout"
	"github.com/topazoo/deckd/internal/sources"
)

// RegisterTile adds a tile: keys to place on the home screen where the settings' grid names the tile. keys gets the
// state and how many places the grid gives the tile, and returns at most that many. Names are unique: a name used
// twice stops deckd as it starts, naming it.
func RegisterTile(name string, keys func(s State, n int) []Key) {
	layout.RegisterTile(name, layout.TileFunc(func(in layout.Input, n int) []layout.Key {
		return toKeys(keys(stateOf(in), n))
	}))
}

// RegisterPage adds a page, which GoTo(name, id) opens. BACK and the title come first on their own; the keys follow,
// in reading order, and a list longer than the page gets NEXT.
func RegisterPage(name string, page func(s State) (title, state string, keys []Key)) {
	layout.RegisterPage(name, func(in layout.Input) (string, string, []layout.Key) {
		title, state, keys := page(stateOf(in))
		return title, state, toKeys(keys)
	})
}

// RegisterSource adds a source of data. run runs on its own goroutine while the deck runs, until ctx ends, and calls
// publish with each new value; keys read the latest from State.Data[name]. Publish a plain value or a copy: keys read
// it from other goroutines. A source only reads: anything that changes something is an action.
func RegisterSource(name string, run func(ctx context.Context, publish func(v any))) {
	sources.Register(name, sources.Source(run))
}

// RegisterAction adds a kind of action, for Run. effect says how far it reaches: Go, or Do, which only a completed
// hold runs. Anything else counts as Do.
func RegisterAction(kind string, effect Effect, run func(ctx context.Context, env Env, a Action) Outcome) {
	e := actions.Do
	if effect == Go {
		e = actions.Go
	}
	actions.Register(kind, actions.Handler{Effect: e, Run: func(ctx context.Context, env *actions.Env, a layout.Action) actions.Result {
		o := run(ctx, Env{DryRun: env.DryRun, Run: runnerOf(env)}, fromAction(a))
		return actions.Result{OK: o.OK, Word: o.Word, Lines: o.Lines}
	}})
}

// RegisterBrowser adds a browser the deck reads tabs from and opens links in, by its app's name ("Some Browser"), as
// two AppleScript scripts. list prints one record per tab, records split by character 30 and fields by character 31:
// window id, tab id, "true" for the tab in front of its window, "true" when pinned, URL, title; it prints NOTRUNNING
// when the browser is not open. focus runs with two arguments, a window id and a tab id (always arguments, never put
// into the script's text), brings that tab and its window forward and prints "ok". The settings' "browser" names the
// browser the deck uses.
func RegisterBrowser(app, list, focus string) {
	registerBrowser(app, apps.Browser{List: list, Focus: focus})
}

var registerBrowser = apps.RegisterBrowser // a test sees what reaches it

func runnerOf(env *actions.Env) func(ctx context.Context, name string, args ...string) ([]byte, error) {
	if env.Run.Output != nil {
		return env.Run.Output
	}
	return func(context.Context, string, ...string) ([]byte, error) {
		return nil, errors.New("no way to run programs here")
	}
}

func toKeys(keys []Key) []layout.Key {
	out := make([]layout.Key, 0, len(keys))
	for _, k := range keys {
		out = append(out, toKey(k))
	}
	return out
}

// toKey is a key as the deck runs it.
func toKey(k Key) layout.Key {
	out := layout.Key{Face: toFace(k.Face), Tap: toAction(k.Tap), Hold: toAction(k.Hold), Ident: k.ID}
	if out.Hold != nil {
		d := k.HoldFor
		if d <= 0 {
			d = time.Second
		}
		out.HoldMs = int(d.Milliseconds())
	}
	if k.NoHold != nil {
		out.NoHold = &layout.Refusal{Word: k.NoHold.Word, Why: k.NoHold.Why}
	}
	return out
}

// toFace is a face as the deck draws it.
func toFace(f Face) face.Key {
	k := face.Key{Kind: face.Tile, Icon: f.Icon, Name: f.Words, State: f.State, Lane: face.Lane(f.Lane), Mark: string(f.Mark), Dim: f.Dim}
	switch f.Kind {
	case Count:
		k.Kind = face.Count
	case Label:
		k.Kind = face.Flat
	}
	if k.Lane == "" {
		k.Lane = face.Quiet
	}
	if f.Spin {
		k.Anim = face.AnimSpin
	}
	return k
}

func toAction(a *Action) *layout.Action {
	if a == nil {
		return nil
	}
	return &layout.Action{Kind: a.Kind, URL: a.Link, Text: a.Text, View: a.Page, ID: a.ID, Label: a.Label}
}

func fromAction(a layout.Action) Action {
	return Action{Kind: a.Kind, Link: a.URL, Text: a.Text, Page: a.View, ID: a.ID, Label: a.Label}
}

// stateOf is what a key may read of what the deck reads.
func stateOf(in layout.Input) State {
	s := State{Now: in.Now, Page: in.View.Name, ID: in.View.ID, Data: map[string]any{}}
	if s.Page == "" {
		s.Page = "home"
	}
	for name, v := range in.Ext {
		s.Data[name] = v
	}
	for _, c := range in.Snap.Sessions {
		s.Chats = append(s.Chats, Chat{Name: layout.DisplayName(c), State: c.State, Lane: Lane(c.Lane), Since: c.Since,
			Folder: c.Cwd, Repo: c.Repo})
	}
	keys := make([]string, 0, len(in.Snap.PRs))
	for k := range in.Snap.PRs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		p := in.Snap.PRs[k]
		s.PullRequests = append(s.PullRequests, PullRequest{Repo: p.Repo, Number: p.Number, Title: p.Title, Link: p.URL,
			Open: p.State == "OPEN", Checks: p.Checks, Review: p.Review, Ready: p.Ready})
	}
	return s
}
