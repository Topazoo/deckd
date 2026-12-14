package wire

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math"
	"sort"
	"strconv"
	"time"

	"github.com/topazoo/deckd/internal/actions"
	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/layout"
	"github.com/topazoo/deckd/internal/pictures"
	"github.com/topazoo/deckd/internal/sources"
)

// RegisterTile adds a tile: keys to place on the home screen where the settings' grid names the tile. keys gets the
// state and how many places the grid gives the tile, and returns at most that many. Names are unique: a name used
// twice stops deckd as it starts, naming it.
func RegisterTile(name string, keys func(s State, n int) []Key) {
	layout.RegisterTile(name, layout.TileFunc(func(in layout.Input, n int) []layout.Key {
		return toKeys(keys(stateOf(in), n), in)
	}))
}

// RegisterTiles adds a family of tiles: every name in the grid that starts with prefix and a colon, such as
// "weather:london" and "weather:paris" for prefix "weather". keys gets the part after the colon, the state and how many
// places the grid gives that name, as a tile's keys do. A prefix is unique, has no colon, and is not script or link,
// which deckd's own keys use; anything else stops deckd as it starts, naming it.
func RegisterTiles(prefix string, keys func(name string, s State, n int) []Key) {
	layout.RegisterTileFamily(prefix, func(name string) layout.Tile {
		return layout.TileFunc(func(in layout.Input, n int) []layout.Key { return toKeys(keys(name, stateOf(in), n), in) })
	})
}

// SetMoreTiles lists tiles of Go code on MORE (layout.SetMoreTiles), after MORE's own keys.
func SetMoreTiles(names []string) { layout.SetMoreTiles("", names) }

// SetStays says whether a page stays on show until a press leaves it, where a page goes home a minute after the last
// press (layout.Stays).
func SetStays(name string, stay bool) { layout.SetStays(name, stay) }

// SetReplaces puts tiles of Go code in the spot of deckd's keys on the home deckd lays out (layout.SetReplaces).
func SetReplaces(tiles map[string]string) { layout.SetReplaces("", tiles) }

// RegisterPage adds a page, which GoTo(name, id) opens. BACK and the title come first on their own; the keys follow,
// in reading order, and a list longer than the page gets NEXT.
func RegisterPage(name string, page func(s State) (title, state string, keys []Key)) {
	layout.RegisterPage(name, func(in layout.Input) (string, string, []layout.Key) {
		title, state, keys := page(stateOf(in))
		return title, state, toKeys(keys, in)
	})
}

// RegisterLayout lays a screen out from code built into deckd: "home", or a page by the name RegisterPage gave it, as
// rows of names (layout's). The settings' layout for a screen wins.
func RegisterLayout(screen string, rows [][]string) { layout.SetCodeLayout(screen, rows) }

// RegisterSource adds a source of data. run runs on its own goroutine while the deck runs, until ctx ends, and calls
// publish with each new value; keys read the latest from State.Data[name]. Publish a plain value or a copy: keys read
// it from other goroutines. A source only reads: anything that changes something is an action.
func RegisterSource(name string, run func(ctx context.Context, publish func(v any))) {
	sources.Register(name, sources.Source(run))
}

// RegisterAction adds a kind of action, for Run. effect says how far it reaches: Go, or Do, which only a completed
// hold runs. Anything else counts as Do. open, copy and page are the deck's own kinds, and taken.
func RegisterAction(kind string, effect Effect, run func(ctx context.Context, env Env, a Action) Outcome) {
	if internalKinds[kind] != "" {
		panic("deck: action " + kind + " is the deck's own")
	}
	e := actions.Do
	if effect == Go {
		e = actions.Go
	}
	h := actions.Handler{Effect: e, Yours: true}
	h.Run = func(ctx context.Context, env *actions.Env, a layout.Action) actions.Result {
		o := run(ctx, Env{DryRun: env.DryRunFor(h), Run: runnerOf(env)}, fromAction(a))
		return actions.Result{OK: o.OK, Word: o.Word, Lines: o.Lines}
	}
	actions.Register(kind, h)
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

func toKeys(keys []Key, in layout.Input) []layout.Key {
	out := make([]layout.Key, 0, len(keys))
	for _, k := range keys {
		lk := toKey(k)
		lk.Tap, lk.Hold, lk.DoubleTap = chatAction(lk.Tap, in), chatAction(lk.Hold, in), chatAction(lk.DoubleTap, in)
		out = append(out, lk)
	}
	return out
}

// chatAction makes a chat action a raise of the chat's tab, which deckd finds by the chat's ID in what it sees, so
// code that names a chat never names a terminal. A chat deckd does not see, or one with no tab, says so on a tap.
func chatAction(a *layout.Action, in layout.Input) *layout.Action {
	if a == nil || a.Kind != kindChat {
		return a
	}
	for _, s := range in.Snap.Sessions {
		if s.ID == a.ID && s.Tty != "" {
			label := a.Label
			if label == "" {
				label = "raise " + s.Name
			}
			return &layout.Action{Kind: "raise", Tty: s.Tty, Session: s.ID, Label: label}
		}
	}
	return &layout.Action{Kind: "say", Lines: []string{"THAT CHAT", "HAS NO TAB"}}
}

// toKey is a key as the deck runs it.
func toKey(k Key) layout.Key {
	out := layout.Key{Face: toFace(k.Face), Tap: toAction(k.Tap), Hold: toAction(k.Hold), DoubleTap: toAction(k.DoubleTap), Ident: k.ID}
	if a := k.Answer; a != nil { // the press's own answer, as a picture's name the deck plays
		switch {
		case len(a.Frames) > 0:
			out.Answer = pictures.Frames(a.Frames, framesFps(a.Fps))
		case a.Image != "":
			out.Answer = pictures.Name(a.Image)
		}
	}
	if out.Hold != nil {
		d := min(k.HoldFor, maxHold)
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
	k := face.Key{Kind: face.Tile, Icon: f.Icon, Name: f.Words, State: f.State, Lane: face.Quiet, Dim: f.Dim}
	switch f.Kind {
	case Count:
		k.Kind = face.Count
	case Label:
		k.Kind = face.Flat
	case Picture:
		k.Kind = face.Picture
	case Meter:
		k.Kind = face.Meter
	case Dial:
		k.Kind = face.Dial
	case Levels:
		k.Kind = face.Levels
	case Logo: // a button whose picture is the point: drawn large, its words one line under it
		k.Logo = true
	}
	gaugeOf(f, &k)
	if k.Kind == face.Tile || k.Kind == face.Picture { // a count and a label show no picture
		switch {
		case len(f.Frames) > 0:
			k.Image = pictures.Frames(f.Frames, framesFps(f.Fps))
		case f.Image != "":
			k.Image = pictures.Name(f.Image)
		}
	}
	if lanes[f.Lane] {
		k.Lane = face.Lane(f.Lane)
	}
	if f.Mark == MarkPage || f.Mark == MarkOut {
		k.Mark = string(f.Mark)
	}
	if f.Spin {
		k.Anim = face.AnimSpin
	}
	return k
}

// gaugeOf puts a face's gauge on k, as k's kind draws it: Progress as a Meter's or a Dial's percent, a Tile's ring,
// or Loading; the Meter's rows (two at most), and a Levels key's bars (maxLevels at most). Colours that are not
// "#rrggbb", and lanes that are not lanes, are left out; numbers outside 0 to 1 are taken as the nearer end.
func gaugeOf(f Face, k *face.Key) {
	share := func(v float64) float64 { // not a number (0/0 from a total of 0) is 0: a NaN eased stays NaN for good
		if math.IsNaN(v) {
			return 0
		}
		return min(max(v, 0), 1)
	}
	pct := func(v float64) int { return int(math.Round(share(v) * 100)) }
	if p := f.Progress; p != nil {
		switch {
		case p.Loading && (k.Kind == face.Meter || k.Kind == face.Dial || k.Kind == face.Tile):
			k.Loading = true
		case p.Loading: // a key with no gauge shows nothing loading, and would be drawn each frame for nothing
		case k.Kind == face.Meter || k.Kind == face.Dial:
			v := pct(p.Share)
			k.Pct = &v
		case k.Kind == face.Tile:
			v := share(p.Share)
			k.Progress = &v
		}
	}
	if k.Kind == face.Meter || k.Kind == face.Dial {
		k.Reading = f.Reading
	}
	if k.Kind == face.Meter {
		for _, b := range f.Bars[:min(len(f.Bars), maxBars)] {
			row := face.Bar{Label: b.Label, Pct: pct(b.Progress), Reading: b.Reading}
			if lanes[b.Lane] && b.Lane != Quiet {
				row.Lane = face.Lane(b.Lane)
			}
			k.Bars = append(k.Bars, row)
		}
	}
	if k.Kind == face.Levels {
		k.Levels = make([]float64, 0, min(len(f.Levels), maxLevels))
		for _, v := range f.Levels[:min(len(f.Levels), maxLevels)] {
			k.Levels = append(k.Levels, share(v))
		}
		k.Segments, k.HoldPeaks = f.Segments, f.Peaks
	}
	k.WarnAt, k.AlertAt = share(f.WarnAt), share(f.AlertAt)
	for _, c := range f.Colors[:min(len(f.Colors), maxColors)] {
		if hexColor(c) {
			k.Colors = append(k.Colors, c)
		}
	}
}

// The most rows a Meter has, bars a Levels key has, and colours a gauge blends.
const (
	maxBars   = 2
	maxLevels = 64
	maxColors = 8
)

// hexColor reports whether c is a colour as "#rrggbb".
func hexColor(c string) bool {
	if len(c) != 7 || c[0] != '#' {
		return false
	}
	_, err := strconv.ParseUint(c[1:], 16, 32)
	return err == nil
}

// lanes are the lanes a face may name; any other draws as Quiet.
var lanes = map[Lane]bool{Quiet: true, Turn: true, Decide: true, Work: true, Stall: true, OK: true, Notice: true, Warn: true}

// internalKinds are the deck's own kinds of action as the core names them.
var internalKinds = map[string]string{kindOpen: "url", kindCopy: "copy", kindPage: "view"}

func toAction(a *Action) *layout.Action {
	if a == nil {
		return nil
	}
	kind := a.Kind
	if k := internalKinds[kind]; k != "" {
		kind = k
	}
	return &layout.Action{Kind: kind, URL: a.Link, Text: a.Text, View: a.Page, ID: a.ID, Label: a.Label}
}

func fromAction(a layout.Action) Action {
	kind := a.Kind
	for public, k := range internalKinds {
		if k == kind {
			kind = public
		}
	}
	return Action{Kind: kind, Link: a.URL, Text: a.Text, Page: a.View, ID: a.ID, Label: a.Label}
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
		s.Chats = append(s.Chats, Chat{ID: c.ID, Name: layout.DisplayName(c), State: c.State, Lane: Lane(c.Lane),
			Since: c.Since, Folder: c.Cwd, Repo: c.Repo})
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
	for _, c := range layout.Commands(in) {
		s.Commands = append(s.Commands, Command{ID: CommandID(c.Chat, c.Text), Chat: c.Chat, Kind: c.Kind, Verb: c.Verb,
			Text: c.Text, Ready: c.Ready, Why: c.Why})
	}
	s.Usage = usageOf(in)
	signedIn := !in.Snap.SSO.IsZero() && in.Now.Before(in.Snap.SSO)
	s.AWS = &AWS{SignedIn: signedIn, Until: in.Snap.SSO, Unsure: !signedIn && in.Snap.SSOUnsure}
	c := in.Apps.Call
	s.Call = &Call{App: c.App, InCall: layout.InCall(in), Link: c.URL, Mic: c.Mic, Camera: c.Cam, Hand: c.Hand,
		Sharing: c.Share, CanLeave: c.Leave, Since: c.Since, Problem: c.Err}
	g := in.Apps.Granola
	s.Granola = &Granola{Installed: g.Installed, CanTell: g.Known, Recording: g.Recording, Since: g.Since}
	s.Slack = &Slack{Running: in.Apps.Slack.Running, Badge: in.Apps.Slack.Badge}
	for app, b := range in.Apps.Badges {
		if s.Badges == nil {
			s.Badges = map[string]Badge{}
		}
		s.Badges[app] = Badge{Running: b.Running, Label: b.Label}
	}
	for _, t := range in.Apps.Browser.Tabs {
		s.Tabs = append(s.Tabs, Tab{Browser: t.App, ID: t.Ref(), Title: t.Title, Link: t.URL, Front: t.Front, Pinned: t.Pinned})
	}
	for _, e := range in.Calendar.Events {
		if !e.Declined && !e.AllDay {
			s.Meetings = append(s.Meetings, Meeting{Title: e.Title, Start: e.Start, End: e.End, Link: e.Link})
		}
	}
	m := in.Apps.MacMic
	s.Mac = &Mac{MicKnown: m.Known, MicMuted: m.Known && m.Volume == 0}
	if in.Now.Before(in.AwakeUntil) {
		s.Mac.AwakeUntil = in.AwakeUntil
	}
	return s
}

// CommandID is what a command a chat offered goes by: the same while the chat offers it, and short.
func CommandID(chat, text string) string {
	h := sha256.Sum256([]byte(chat + "\x00" + text))
	return hex.EncodeToString(h[:8])
}

// usageOf is Claude's use as the deck's key reads it: a limit whose reset time has passed is left out until new
// figures come.
func usageOf(in layout.Input) *Usage {
	u := in.Snap.Usage
	if u == nil {
		return &Usage{}
	}
	passed := func(at time.Time) bool { return !at.IsZero() && !in.Now.Before(at) }
	out := &Usage{FiveHourResets: u.FiveResetsAt, WeekResets: u.ResetsAt}
	if u.Five != nil && !passed(u.FiveResetsAt) {
		five := *u.Five
		out.FiveHour = &five
	}
	if !u.NoWeek && !passed(u.ResetsAt) {
		week := u.Pct
		out.Week = &week
	}
	return out
}

// framesFps is the rate frames play at: 10 a second when a face does not say.
func framesFps(fps int) int {
	if fps <= 0 {
		return 10
	}
	return fps
}

// PageEvent reports a transition without giving an extension control of focus.
type PageEvent = layout.PageEvent

func SetPagePolicy(name string, yield bool, notify func(PageEvent)) {
	layout.SetPagePolicy(name, layout.PagePolicy{YieldToCall: yield, Notify: notify})
}
