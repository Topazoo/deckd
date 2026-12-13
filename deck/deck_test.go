package deck

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/layout"
	"github.com/topazoo/deckd/internal/wire"
)

// A key becomes the deck's: its look in the face, a tap that does one thing, a hold that says how long to hold.
func TestAKeyAsTheDeckRunsIt(t *testing.T) {
	sky := Opening{page: "sky"}
	for _, c := range []struct {
		name string
		k    Key
		tap  *wire.Action
		mark wire.Mark
	}{
		{"opens", Key{Title: "SKY", Opens: sky}, wire.GoTo("sky", ""), wire.MarkPage},
		{"opens with args", Key{Title: "SKY", Opens: sky.With(Args{"city": "north"})}, wire.GoTo("sky", `{"city":"north"}`), wire.MarkPage},
		{"link", Key{Title: "DOCS", Link: "https://example.com"}, wire.Open("https://example.com", "DOCS"), wire.MarkOut},
		{"copy", Key{Title: "COPY", Copy: "text"}, wire.Copy("text", "COPY"), wire.NoMark},
		{"press", Key{Title: "ADD", OnPress: func() string { return "" }}, wire.Run(pressKind, "a", "", "ADD"), wire.NoMark},
	} {
		w := toWire(c.k, "id", "a")
		if *w.Tap != *c.tap || w.Face.Mark != c.mark || w.ID != "id" {
			t.Errorf("%s: tap %+v mark %q", c.name, w.Tap, w.Face.Mark)
		}
	}
	w := toWire(Key{Title: "RESET", OnHold: func() string { return "" }}, "id", "a")
	if w.Tap != nil || w.Hold == nil || w.Hold.Kind != holdKind || w.Face.State != "HOLD 1 SECOND" {
		t.Fatalf("a hold: %+v / %+v", w.Hold, w.Face)
	}
	// A key's own answer to a press that worked goes as the wire's answer, frames and rate as given.
	w = toWire(Key{Title: "ADD", OnPress: func() string { return "ADDED" }, Answer: &Animation{Frames: []string{"/tmp/a.png", "/tmp/b.png"}, Fps: 30}}, "id", "a")
	if w.Answer == nil || len(w.Answer.Frames) != 2 || w.Answer.Fps != 30 || w.Answer.Image != "" {
		t.Fatalf("an answer: %+v", w.Answer)
	}
	if w = toWire(Key{Title: "ADD"}, "id", "a"); w.Answer != nil {
		t.Fatalf("no answer: %+v", w.Answer)
	}
	if w := toWire(Key{OnHold: func() string { return "" }, HoldFor: 2500 * time.Millisecond}, "id", "a"); w.Face.State != "HOLD 2.5 SECONDS" || w.HoldFor != 2500*time.Millisecond {
		t.Fatalf("a long hold: %q %v", w.Face.State, w.HoldFor)
	}
	if w := toWire(Key{Subtitle: "TO STOP", OnHold: func() string { return "" }}, "id", "a"); w.Face.State != "TO STOP" {
		t.Fatalf("a hold with its own words: %q", w.Face.State)
	}
	f := toWire(Key{Title: "3", Subtitle: "UNREAD", Style: Number, Status: YourTurn, Icon: "cloud", Dim: true, Spin: true,
		Animation: &Animation{Frames: []string{"/a.png", "/b.png"}, Fps: 12}, Image: "/ignored.png"}, "id", "a").Face
	if f.Kind != wire.Count || f.Lane != wire.Turn || f.Words != "3" || f.State != "UNREAD" || f.Icon != "cloud" || !f.Dim ||
		!f.Spin || len(f.Frames) != 2 || f.Fps != 12 || f.Image != "" {
		t.Fatalf("a face: %+v", f)
	}
	for st, lane := range map[Status]wire.Lane{Idle: wire.Quiet, YourTurn: wire.Turn, Decide: wire.Decide, Busy: wire.Work,
		Stuck: wire.Stall, Done: wire.OK, Alert: wire.Notice, Warning: wire.Warn} {
		if got := toWire(Key{Status: st}, "id", "a").Face.Lane; got != lane || statusOf(lane) != st {
			t.Errorf("status %q: lane %q", st, got)
		}
	}
	for s, kind := range map[Style]wire.Kind{Button: wire.Tile, Number: wire.Count, Note: wire.Label, Picture: wire.Picture} {
		if got := toWire(Key{Style: s}, "id", "a").Face.Kind; got != kind {
			t.Errorf("style %q: kind %v", s, got)
		}
	}
}

// A whole extension through the package: a tile on home that opens a page for one city, whose keys press and hold
// through deckd's rules, a dry run reaching none of the code.
func TestAnExtensionInGo(t *testing.T) {
	count := 0
	week := NewPage("test-week", func(d Deck, args Args) Page {
		return Page{Title: "WEEK", Subtitle: "FOR " + strings.ToUpper(args["city"]), Keys: []Key{
			{Title: "ADD ONE", Icon: "plus-circle", OnPress: func() string { count++; return "ADDED" }},
			{Title: "RESET", Icon: "clock-counter-clockwise", OnHold: func() string { count = 0; return "RESET" }},
			{Title: "ADD ONE"}, // a title twice: the ids stay apart
		}}
	})
	Tile("test-sky", func(d Deck) Key {
		return Key{Title: "NORTH", Subtitle: strings.Repeat("|", len(d.WaitingChats)), Opens: week.With(Args{"city": "north"})}
	})
	cfg, err := config.Parse([]byte(`{"grid": [["test-sky","blank","blank","blank","more"], ["blank","blank","blank","blank","blank"], ["blank","blank","blank","blank","blank"]]}`))
	if err != nil {
		t.Fatal(err)
	}
	snap := live.Snapshot{Sessions: []live.SessionSnap{{ID: "a", Name: "one", Lane: "decide"}, {ID: "b", Name: "two", Lane: "work"}}}
	in := layout.Input{Now: time.Now(), Cfg: cfg, Mem: layout.NewMemory(), Snap: snap}
	home := layout.Layout(in)
	if k := home[0]; k.Face.Name != "NORTH" || k.Face.State != "|" || k.Tap == nil || k.Tap.View != "test-week" ||
		k.Tap.ID != `{"city":"north"}` || k.Face.Mark != face.MarkPage {
		t.Fatalf("home %+v / %+v", k.Face, k.Tap)
	}
	in.View = layout.View{Name: "test-week", ID: `{"city":"north"}`, Entered: in.Now}
	page := layout.Layout(in)
	if page[1].Face.Name != "WEEK" || page[2].Face.Name != "ADD ONE" || page[3].Hold == nil || page[3].HoldMs != 1000 ||
		page[3].Face.State != "HOLD 1 SECOND" || page[2].Ident == page[4].Ident {
		t.Fatalf("page %+v / %+v / %+v", page[1].Face, page[2], page[3])
	}
	if !strings.Contains(page[1].Face.State, "FOR NORTH") && page[1].Face.State != "FOR NORTH" {
		t.Fatalf("the page's line: %q", page[1].Face.State)
	}
	receipts := filepath.Join(t.TempDir(), "receipts.jsonl")
	if o := Press(Key{Title: "ADD ONE", OnPress: func() string { count++; return "ADDED" }}, false, receipts); !o.OK || o.Word != "ADDED" || count != 1 {
		t.Fatalf("a tap: %+v, count %d", o, count)
	}
	if o := Press(Key{Title: "RESET", OnHold: func() string { count = 0; return "RESET" }}, true, receipts); !o.OK || o.Word != "RESET" || count != 0 {
		t.Fatalf("a hold: %+v, count %d", o, count)
	}
	// a dry run, as deckd preview runs a press: none of the code runs
	ran := false
	ws := own("dry", []Key{{OnHold: func() string { ran = true; return "" }}}, []string{"dry"})
	env := wire.Env{DryRun: true}
	if o := wire.Press(t.Context(), ws[0], true, env, receipts); o.Word != "DRY RUN" || ran {
		t.Fatalf("a dry run: %+v, ran %v", o, ran)
	}
	// a press on a key no longer drawn
	if o := pressed(pressKind)(t.Context(), wire.Env{}, wire.Action{ID: "page:gone\x00x"}); o.OK || o.Word != "GONE" {
		t.Fatalf("a key gone: %+v", o)
	}
}

// A page drawn again lets go of its keys' old presses.
func TestAPageDrawnAgainLetsGoOfOldPresses(t *testing.T) {
	own("page:x", []Key{{Title: "A", OnPress: func() string { return "A" }}}, []string{"x/a"})
	own("page:x", []Key{{Title: "B", OnPress: func() string { return "B" }}}, []string{"x/b"})
	if handlerOf("page:x\x00x/a", pressKind) != nil || handlerOf("page:x\x00x/b", pressKind)() != "B" {
		t.Fatal("old presses kept, or new ones lost")
	}
}

// Problems names what in a key would not work or not draw.
func TestProblems(t *testing.T) {
	for _, c := range []struct {
		k    Key
		want string
	}{
		{Key{Title: "X", Link: "https://example.com", OnPress: func() string { return "" }}, "a tap does one thing"},
		{Key{Title: "X", Style: "big"}, `style "big"`},
		{Key{Title: "X", Status: "purple"}, `status "purple"`},
		{Key{Title: "X", HoldFor: 6 * time.Second}, "a hold of 6s"},
		{Key{Title: "X", Icon: "no-such-icon"}, "no-such-icon"},
		{Key{Title: "X", Image: "relative.png"}, "is not a file"},
		{Key{Title: "X", Link: "http://example.com"}, "is not an https link"},
	} {
		if p := strings.Join(Problems(c.k), "; "); !strings.Contains(p, c.want) {
			t.Errorf("%+v: %q, want %q", c.k, p, c.want)
		}
	}
	if p := Problems(Key{Title: "SKY", Subtitle: "CLEAR", Icon: "cloud", Opens: Opening{page: "sky"}}); len(p) != 0 {
		t.Fatalf("a whole key: %q", p)
	}
}

// What a key reads: chats with their status and whether they wait on you, pull requests, sources' data, and the
// rest of what deckd reads (commands, Claude's use, AWS, the call, Granola, Slack, tabs, meetings, the Mac).
func TestWhatAKeyReads(t *testing.T) {
	now := time.Now()
	d := deckOf(wire.State{Now: now, Page: "home", Data: map[string]any{"sky": 1},
		Chats:        []wire.Chat{{Name: "a", Lane: wire.Decide}, {Name: "b", Lane: wire.Work}},
		PullRequests: []wire.PullRequest{{Repo: "acme/a", Number: 3, Open: true}}})
	if len(d.Chats) != 2 || len(d.WaitingChats) != 1 || d.WaitingChats[0].Name != "a" || d.Chats[1].Status != Busy ||
		d.PullRequests[0].Number != 3 || d.Data["sky"] != 1 || d.Page != "home" || !d.Now.Equal(now) {
		t.Fatalf("%+v", d)
	}
	five := 31
	d = deckOf(wire.State{Chats: []wire.Chat{{ID: "s1"}},
		Commands: []wire.Command{{ID: "c1", Chat: "s1", Kind: "merge", Verb: "MERGE", Text: "gh pr merge 3", Why: "NEEDS A REVIEW"}},
		Usage:    &wire.Usage{FiveHour: &five, FiveHourResets: now}, AWS: &wire.AWS{SignedIn: true, Until: now},
		Call:    &wire.Call{App: "meet", InCall: true, Mic: "off", Camera: "on", CanLeave: true},
		Granola: &wire.Granola{Installed: true, Recording: true}, Slack: &wire.Slack{Running: true, Badge: "3"},
		Tabs:     []wire.Tab{{Browser: "Dia", ID: "Dia/w1/t9", Front: true}},
		Meetings: []wire.Meeting{{Title: "Standup", Start: now}}, Mac: &wire.Mac{MicKnown: true, MicMuted: true}})
	if d.Chats[0].ID != "s1" || d.Commands[0] != (Command{ID: "c1", Chat: "s1", Kind: "merge", Verb: "MERGE", Text: "gh pr merge 3", Why: "NEEDS A REVIEW"}) ||
		d.Usage.FiveHour == nil || *d.Usage.FiveHour != 31 || d.Usage.Week != nil || !d.AWS.SignedIn || !d.Call.InCall ||
		d.Call.Mic != "off" || !d.Granola.Recording || d.Slack.Badge != "3" || d.Tabs[0].ID != "Dia/w1/t9" ||
		d.Meetings[0].Title != "Standup" || !d.Mac.MicMuted {
		t.Fatalf("what deckd reads: %+v", d)
	}
	*d.Usage.FiveHour = 99
	if five != 31 {
		t.Fatal("a key changed deckd's own figure")
	}
	if e := deckOf(wire.State{}); e.Usage.Week != nil || e.Call.InCall || e.AWS.SignedIn || len(e.Tabs) != 0 {
		t.Fatalf("nothing read: %+v", e)
	}
	if a := argsOf(argsID(Args{"city": "north", "day": "mon"})); a["city"] != "north" || a["day"] != "mon" {
		t.Fatalf("args back: %v", a)
	}
	if len(argsOf("not json")) != 0 || argsID(nil) != "" {
		t.Fatal("no args")
	}
	if !slices.Contains(Icons(), "cloud") || Program("sh") != "/bin/sh" {
		t.Fatal("icons and programs")
	}
}

// A key's OnDoubleTap goes to deckd as its double tap, of a tap's kind, and two taps run it, not OnPress.
func TestADoubleTapInGo(t *testing.T) {
	keys := own("tile:twice", []Key{{Title: "COUNT", OnPress: func() string { return "ONCE" }, OnDoubleTap: func() string { return "TWICE" }}},
		[]string{"twice"})
	w := keys[0]
	if w.DoubleTap == nil || w.DoubleTap.Kind != doubleKind || w.Tap == nil || w.Tap.Kind != pressKind {
		t.Fatalf("tap %+v, double tap %+v", w.Tap, w.DoubleTap)
	}
	if o := pressed(doubleKind)(t.Context(), wire.Env{}, *w.DoubleTap); !o.OK || o.Word != "TWICE" {
		t.Fatalf("two taps: %+v", o)
	}
	if o := pressed(pressKind)(t.Context(), wire.Env{}, *w.Tap); !o.OK || o.Word != "ONCE" {
		t.Fatalf("one tap: %+v", o)
	}
	if w := own("tile:once", []Key{{Title: "ONCE", OnPress: func() string { return "" }}}, []string{"once"})[0]; w.DoubleTap != nil {
		t.Fatalf("a key with no double tap: %+v", w.DoubleTap)
	}
}

// The sizes the libraries give for pictures match deckd's own: a 3 x 3 block is 468 square.
func TestBlockPixels(t *testing.T) {
	if w, h := BlockPixels(3, 3); w != 468 || h != 468 || KeyPixels != 144 {
		t.Fatalf("3 x 3: %d x %d", w, h)
	}
	if w, h := BlockPixels(5, 2); w != 792 || h != 306 {
		t.Fatalf("5 x 2: %d x %d", w, h)
	}
}

// A page that says Stay stays on show until a press leaves it; the runtime asks layout.Stays.
func TestAPageThatStays(t *testing.T) {
	NewPage("test-board", func(d Deck, a Args) Page { return Page{Title: "BOARD", Stay: true, Keys: []Key{{Title: "UP"}}} })
	NewPage("test-tools", func(d Deck, a Args) Page { return Page{Keys: []Key{{Title: "GO"}}} })
	cfg, err := config.Parse([]byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	in := layout.Input{Now: time.Now(), Cfg: cfg, Mem: layout.NewMemory()}
	for view, want := range map[string]bool{"test-board": true, "test-tools": false} {
		in.View = layout.View{Name: view, Entered: in.Now}
		layout.Layout(in)
		if got := layout.Stays(in.View, cfg); got != want {
			t.Errorf("%s stays %v, want %v", view, got, want)
		}
	}
}

// OnMore lists a Go tile on MORE, after MORE's own keys, unless home has it.
func TestATileOnMore(t *testing.T) {
	Tile("test-radar", func(d Deck) Key { return Key{Title: "RADAR", Icon: "globe"} })
	OnMore("test-radar", "test-radar")
	t.Cleanup(func() { wire.SetMoreTiles(nil) })
	cfg, err := config.Parse([]byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	listed := func() int {
		n := 0
		for p := 0; ; p++ { // each page once: a page past the last draws the last again
			next := false
			for _, k := range layout.Layout(layout.Input{Now: time.Now(), Cfg: cfg, Mem: layout.NewMemory(), View: layout.View{Name: "more", Page: p}}) {
				if k.Face.Name == "RADAR" {
					n++
				}
				next = next || (k.Tap != nil && k.Tap.Kind == "page" && k.Tap.Page == p+1)
			}
			if !next {
				return n
			}
		}
	}
	if n := listed(); n != 1 {
		t.Fatalf("MORE lists RADAR %d times, want once", n)
	}
	cfg.Grid = [][]string{{"test-radar", "blank", "blank", "blank", "more"}, {"blank", "blank", "blank", "blank", "blank"},
		{"blank", "blank", "blank", "blank", "blank"}}
	if n := listed(); n != 0 {
		t.Fatalf("MORE lists RADAR while home has it")
	}
}

// A Go key reads the Dock badges deckd reads, with their counts.
func TestDockBadges(t *testing.T) {
	d := deckOf(wire.State{Badges: map[string]wire.Badge{"Mail": {Running: true, Label: "4"}, "Messages": {Running: true, Label: "•"}}})
	if b := d.Badges["Mail"]; b.Count() != 4 || !b.Running || d.Badges["Messages"].Count() != 0 {
		t.Fatalf("badges %+v", d.Badges)
	}
}

// A key's Chat brings that chat's tab forward: deckd finds the tab by the chat's ID; a chat it does not see says so.
func TestAKeyBringsAChatForward(t *testing.T) {
	Tile("test-chat", func(d Deck) Key { return Key{Title: "ONE", Chat: "a"} })
	Tile("test-gone", func(d Deck) Key { return Key{Title: "GONE", Chat: "zzz"} })
	cfg, err := config.Parse([]byte(`{"grid": [["test-chat","test-gone","blank","blank","more"], ["blank","blank","blank","blank","blank"], ["blank","blank","blank","blank","blank"]]}`))
	if err != nil {
		t.Fatal(err)
	}
	snap := live.Snapshot{Sessions: []live.SessionSnap{{ID: "a", Name: "one", Lane: "decide", Tty: "ttys003"}}}
	home := layout.Layout(layout.Input{Now: time.Now(), Cfg: cfg, Mem: layout.NewMemory(), Snap: snap})
	if a := home[0].Tap; a == nil || a.Kind != "raise" || a.Tty != "ttys003" || a.Session != "a" || home[0].Face.Mark != face.MarkOut {
		t.Fatalf("chat key: %+v / %+v", home[0].Face, a)
	}
	if a := home[1].Tap; a == nil || a.Kind != "say" || strings.Join(a.Lines, " ") != "THAT CHAT HAS NO TAB" {
		t.Fatalf("a chat deckd does not see: %+v", a)
	}
	if p := Problems(Key{Title: "X", Chat: "a", Link: "https://example.com"}); len(p) == 0 || !strings.Contains(p[0], "a tap does one thing") {
		t.Fatalf("problems %q", p)
	}
}

// Replaces puts a Go tile in the spot of one of deckd's keys on the home deckd lays out.
func TestATileReplacesAKey(t *testing.T) {
	Tile("test-swap", func(d Deck) Key { return Key{Title: "SWAP"} })
	Replaces("test-swap", Commands)
	t.Cleanup(func() { wire.SetReplaces(nil) })
	cfg, err := config.Parse([]byte(`{"tools": ["github", "aws", "atlantis", "slack", "browser", "calls"]}`))
	if err != nil {
		t.Fatal(err)
	}
	home := layout.Layout(layout.Input{Now: time.Now(), Cfg: cfg, Mem: layout.NewMemory()})
	found := -1
	for i, k := range home {
		if k.Face.Name == "SWAP" {
			found = i
		}
	}
	if found < 0 {
		t.Fatalf("SWAP is not on home: %+v", home)
	}
}
