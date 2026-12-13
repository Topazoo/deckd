package deck

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/topazoo/deckd/internal/wire"
)

// OnMore lists tiles on MORE, after MORE's own keys, in place of a spot in the grid: deck.OnMore("weather"). A tile the
// grid puts on home is not listed again.
func OnMore(names ...string) {
	moreMu.Lock()
	defer moreMu.Unlock()
	for _, n := range names {
		if !slices.Contains(more, n) {
			more = append(more, n)
		}
	}
	wire.SetMoreTiles(more)
}

var (
	moreMu sync.Mutex
	more   []string
)

// Replaces puts a tile in the spot of one of deckd's keys on the home deckd lays out, when your settings lay out none:
// deck.Replaces("unread", deck.Plans), or deck.Blank for the first empty spot. The settings' place and grid win.
func Replaces(tile string, p Place) {
	replacesMu.Lock()
	defer replacesMu.Unlock()
	replaces[tile] = p.name
	if p.name == "" || p.name == "blank" {
		replaces[tile] = "blank"
	}
	wire.SetReplaces(maps.Clone(replaces))
}

var (
	replacesMu sync.Mutex
	replaces   = map[string]string{}
)

// Tile puts a key on home, in the place deckd's settings grid names name, or Home's layout puts what Tile returns.
// draw works out the key each time the deck draws it. A name is used once: a second stops deckd as it starts, naming
// it.
func Tile(name string, draw func(d Deck) Key) Place {
	wire.RegisterTile(name, func(s wire.State, n int) []wire.Key {
		k := draw(deckOf(s))
		id := k.ID
		if id == "" {
			id = name
		}
		return own("tile:"+name, []Key{k}, []string{id})
	})
	return Place{name: name, on: "home"}
}

// NewPage makes a page of keys, which a key opens with Opens. draw works out what the page shows each time the deck
// draws it, given the arguments it was opened with (none for the plain page). A layout, when given, puts keys where it
// says (see Layout); a layout that cannot be stops deckd as it starts, naming it.
func NewPage(name string, draw func(d Deck, args Args) Page, layout ...Layout) Opening {
	switch len(layout) {
	case 0:
	case 1:
		rows, err := pageNames(name, layout[0])
		if err != nil {
			panic("deck.NewPage " + name + ": " + err.Error())
		}
		wire.RegisterLayout(name, rows)
	default:
		panic("deck.NewPage " + name + ": one layout at most")
	}
	wire.RegisterPage(name, func(s wire.State) (string, string, []wire.Key) {
		p := draw(deckOf(s), argsOf(s.ID))
		wire.SetStays(name, p.Stay)
		title := p.Title
		if title == "" {
			title = strings.ToUpper(name)
		}
		return title, p.Subtitle, own("page:"+name+":"+s.ID, p.Keys, keyIDs(name, p.Keys))
	})
	return Opening{page: name}
}

// Source adds a source of data: run runs on its own goroutine while deckd runs, until ctx ends, and calls publish with
// each new value, which keys read as Deck.Data[name]. Publish a plain value or a copy: keys read it from other
// goroutines. A source only reads; anything that changes something is a key's OnHold.
func Source(name string, run func(ctx context.Context, publish func(v any))) {
	wire.RegisterSource(name, run)
}

// Browser adds a browser deckd reads tabs from and opens links in, by its app's name, as two AppleScript scripts:
// list prints one record per tab (records split by character 30, fields by character 31: window id, tab id, "true"
// for the tab in front of its window, "true" when pinned, URL, title), or NOTRUNNING; focus runs with a window id and
// a tab id as arguments, brings that tab forward and prints "ok". The settings' "browser" names the one deckd uses.
func Browser(app, list, focus string) { wire.RegisterBrowser(app, list, focus) }

// Sizes to draw pictures at, in deckd's pixels: a whole key is KeyPixels square (a Stream Deck MK.2 shows it at half
// that), a button's picture place IconPixels, or IconWithLinePixels with a bottom line, and keys stand GapPixels apart.
const (
	KeyPixels          = 144
	IconPixels         = 58
	IconWithLinePixels = 46
	GapPixels          = 18
)

// BlockPixels is the size of a picture across wide x tall keys and the gaps between them: 468 x 468 for 3 x 3.
func BlockPixels(wide, tall int) (width, height int) {
	return wide*KeyPixels + (wide-1)*GapPixels, tall*KeyPixels + (tall-1)*GapPixels
}

// ImageOf is a picture as an address a key's Image or an Animation's frame takes.
func ImageOf(img image.Image) string {
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		return "data:invalid" // shows why on the key
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
}

// The two kinds of action every Go key's presses run through: deckd refuses a hold's kind on a tap, and writes a
// receipt before either runs.
const (
	pressKind  = "deck:press"
	holdKind   = "deck:hold"
	doubleKind = "deck:doubletap"
)

func init() {
	wire.RegisterAction(pressKind, wire.Go, pressed(pressKind))
	wire.RegisterAction(holdKind, wire.Do, pressed(holdKind))
	wire.RegisterAction(doubleKind, wire.Go, pressed(doubleKind)) // a tap's reach: it never changes anything outside
}

// pressed runs the handler of the key a press of kind reached, as drawn last. In deckd preview no handler runs.
func pressed(kind string) func(context.Context, wire.Env, wire.Action) wire.Outcome {
	return func(_ context.Context, env wire.Env, a wire.Action) wire.Outcome {
		if env.DryRun {
			return wire.Outcome{OK: true, Word: "DRY RUN"}
		}
		fn := handlerOf(a.ID, kind)
		if fn == nil {
			return wire.Outcome{Word: "GONE"} // the key changed under the press
		}
		return wire.Outcome{OK: true, Word: fn()}
	}
}

type presses struct{ press, hold, double func() string }

// handlers are the presses of the keys as drawn last, by action id; drawn tells which ids each tile and page made, so
// a page drawn again lets go of its keys' old ones; when says when each owner drew last, in draws, so that only the
// pages drawn most lately keep theirs (maxPageOwners).
var handlers = struct {
	sync.Mutex
	by    map[string]presses
	drawn map[string][]string
	when  map[string]uint64
	draws uint64
}{by: map[string]presses{}, drawn: map[string][]string{}, when: map[string]uint64{}}

// maxPageOwners is how many pages (each page for its arguments) keep their keys' presses, as the host keeps an
// extension's 32 pages: a page for one of many things (a PR, a chat) left an entry for each one ever opened (growth
// review of 2026-12-12, S6).
const maxPageOwners = 32

func handlerOf(id, kind string) func() string {
	handlers.Lock()
	defer handlers.Unlock()
	p := handlers.by[id]
	switch kind {
	case holdKind:
		return p.hold
	case doubleKind:
		return p.double
	}
	return p.press
}

// own turns keys drawn for owner (a tile, or a page opened for its arguments) into the deck's, and keeps their presses.
func own(owner string, keys []Key, ids []string) []wire.Key {
	out := make([]wire.Key, len(keys))
	made := make(map[string]presses, len(keys))
	for i, k := range keys {
		action := owner + "\x00" + ids[i]
		out[i] = toWire(k, ids[i], action)
		made[action] = presses{press: k.OnPress, hold: k.OnHold, double: k.OnDoubleTap}
	}
	handlers.Lock()
	defer handlers.Unlock()
	for _, id := range handlers.drawn[owner] {
		delete(handlers.by, id)
	}
	ids2 := make([]string, 0, len(made))
	for id, p := range made {
		handlers.by[id] = p
		ids2 = append(ids2, id)
	}
	handlers.drawn[owner] = ids2
	handlers.draws++
	handlers.when[owner] = handlers.draws
	if strings.HasPrefix(owner, "page:") {
		forgetOldPages()
	}
	return out
}

// forgetOldPages lets go of the presses of the pages drawn least lately, past maxPageOwners. Called with handlers held.
func forgetOldPages() {
	var pages []string
	for o := range handlers.drawn {
		if strings.HasPrefix(o, "page:") {
			pages = append(pages, o)
		}
	}
	if len(pages) <= maxPageOwners {
		return
	}
	sort.Slice(pages, func(i, j int) bool { return handlers.when[pages[i]] < handlers.when[pages[j]] })
	for _, o := range pages[:len(pages)-maxPageOwners] {
		for _, id := range handlers.drawn[o] {
			delete(handlers.by, id)
		}
		delete(handlers.drawn, o)
		delete(handlers.when, o)
	}
}

var (
	kinds = map[Style]wire.Kind{Button: wire.Tile, Number: wire.Count, Note: wire.Label, Picture: wire.Picture,
		Meter: wire.Meter, Dial: wire.Dial, Levels: wire.Levels, Logo: wire.Logo}
	lanes = map[Status]wire.Lane{Idle: wire.Quiet, YourTurn: wire.Turn, Decide: wire.Decide, Busy: wire.Work,
		Stuck: wire.Stall, Done: wire.OK, Alert: wire.Notice, Warning: wire.Warn}
)

// toWire is a key as deckd runs it: id is what it is about, action the id its presses carry.
func toWire(k Key, id, action string) wire.Key {
	f := wire.Face{Kind: kinds[k.Style], Icon: k.Icon, Image: k.Image, Words: k.Title, State: k.Subtitle,
		Lane: lanes[k.Status], Dim: k.Dim, Spin: k.Spin}
	if k.Animation != nil {
		f.Image, f.Frames, f.Fps = "", k.Animation.Frames, k.Animation.Fps
	}
	switch {
	case k.Loading:
		f.Progress = &wire.Progress{Loading: true}
	case k.Progress != nil:
		f.Progress = &wire.Progress{Share: *k.Progress}
	}
	f.Reading, f.WarnAt, f.AlertAt, f.Colors = k.Reading, k.WarnAt, k.AlertAt, k.Colors
	f.Levels, f.Segments, f.Peaks = k.Levels, k.Segments, k.Peaks
	for _, b := range k.Bars {
		f.Bars = append(f.Bars, wire.Bar{Label: b.Label, Progress: b.Progress, Reading: b.Reading, Lane: lanes[b.Status]})
	}
	w := wire.Key{Face: f, HoldFor: k.HoldFor, ID: id}
	if a := k.Answer; a != nil { // the key's own answer to a press that worked, in place of deckd's check
		w.Answer = &wire.Answer{Frames: a.Frames, Fps: a.Fps}
	}
	switch {
	case k.Opens.page != "":
		w.Tap = wire.GoTo(k.Opens.page, argsID(k.Opens.args))
		w.Face.Mark = wire.MarkPage
	case k.Link != "":
		w.Tap = wire.Open(k.Link, k.Title)
		w.Face.Mark = wire.MarkOut
	case k.Copy != "":
		w.Tap = wire.Copy(k.Copy, k.Title)
	case k.Chat != "":
		w.Tap = wire.RaiseChat(k.Chat, k.Title)
		w.Face.Mark = wire.MarkOut
	case k.OnPress != nil:
		w.Tap = wire.Run(pressKind, action, "", k.Title)
	}
	if k.OnDoubleTap != nil {
		w.DoubleTap = wire.Run(doubleKind, action, "", k.Title)
	}
	if k.OnHold != nil {
		w.Hold = wire.Run(holdKind, action, "", k.Title)
		if k.Subtitle == "" {
			w.Face.State = holdWords(k.HoldFor)
		}
	}
	return w
}

// holdWords is what a key with a hold says when it says nothing else: how long to hold it.
func holdWords(d time.Duration) string {
	if d <= time.Second {
		return "HOLD 1 SECOND"
	}
	return "HOLD " + strings.TrimSuffix(strings.TrimSuffix(d.Round(100*time.Millisecond).String(), "s"), ".0") + " SECONDS"
}

var slug = regexp.MustCompile(`[^a-z0-9]+`)

// keyIDs names a page's keys by their titles (or their places, untitled), unique on the page, unless they say.
func keyIDs(page string, keys []Key) []string {
	ids := make([]string, len(keys))
	used := map[string]bool{} // every id given so far: a "-2" made for one key may be another's own name
	for i, k := range keys {
		base := k.ID
		if base == "" {
			base = strings.Trim(slug.ReplaceAllString(strings.ToLower(k.Title), "-"), "-")
			if base == "" {
				base = "key"
			}
			base = page + "/" + base
		}
		id := base
		for n := 2; used[id]; n++ {
			id = base + "-" + strconv.Itoa(n)
		}
		used[id] = true
		ids[i] = id
	}
	return ids
}

// argsID is how a page's arguments travel: as JSON, keys sorted, or nothing for none.
func argsID(a Args) string {
	if len(a) == 0 {
		return ""
	}
	b, err := json.Marshal(a)
	if err != nil {
		return ""
	}
	return string(b)
}

func argsOf(id string) Args {
	a := Args{}
	if id != "" {
		_ = json.Unmarshal([]byte(id), &a) // an id deckd made from argsID; another reads as no arguments
	}
	return a
}

// deckOf is what a key may read of the state deckd hands a draw.
func deckOf(s wire.State) Deck {
	d := Deck{Now: s.Now, Page: s.Page, Data: s.Data}
	for _, c := range s.Chats {
		st := statusOf(c.Lane)
		ch := Chat{ID: c.ID, Name: c.Name, State: c.State, Status: st, Waiting: st == YourTurn || st == Decide, Since: c.Since,
			Folder: c.Folder, Repo: c.Repo}
		d.Chats = append(d.Chats, ch)
		if ch.Waiting {
			d.WaitingChats = append(d.WaitingChats, ch)
		}
	}
	for _, p := range s.PullRequests {
		d.PullRequests = append(d.PullRequests, PullRequest{Repo: p.Repo, Number: p.Number, Title: p.Title, Link: p.Link,
			Open: p.Open, Checks: p.Checks, Review: p.Review, Ready: p.Ready})
	}
	for _, c := range s.Commands {
		d.Commands = append(d.Commands, Command(c))
	}
	if u := s.Usage; u != nil {
		d.Usage = Limits{FiveHour: copyInt(u.FiveHour), FiveHourResets: u.FiveHourResets, Week: copyInt(u.Week), WeekResets: u.WeekResets}
	}
	if a := s.AWS; a != nil {
		d.AWS = AWSSignIn(*a)
	}
	if c := s.Call; c != nil {
		d.Call = Call(*c)
	}
	if g := s.Granola; g != nil {
		d.Granola = GranolaApp(*g)
	}
	if sl := s.Slack; sl != nil {
		d.Slack = SlackApp(*sl)
	}
	for app, b := range s.Badges {
		if d.Badges == nil {
			d.Badges = map[string]DockBadge{}
		}
		d.Badges[app] = DockBadge(b)
	}
	for _, t := range s.Tabs {
		d.Tabs = append(d.Tabs, Tab(t))
	}
	for _, m := range s.Meetings {
		d.Meetings = append(d.Meetings, Meeting{Title: m.Title, Start: m.Start, End: m.End, Link: m.Link})
	}
	if m := s.Mac; m != nil {
		d.Mac = Mac(*m)
	}
	return d
}

// copyInt is a copy of what p points to, or nil: a key reading the deck's figures cannot change them for another.
func copyInt(p *int) *int {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func statusOf(l wire.Lane) Status {
	for s, lane := range lanes {
		if lane == l {
			return s
		}
	}
	return Idle
}
