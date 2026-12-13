package host

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/actions"
	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/layout"
	"github.com/topazoo/deckd/internal/wire"
)

// The test binary started with these arguments is a fake extension: a program on the other end of the protocol, as
// one in Python or TypeScript would be.
func TestMain(m *testing.M) {
	if len(os.Args) > 2 && os.Args[1] == "deckd-test-extension" {
		os.Exit(fake(os.Args[2]))
	}
	os.Exit(m.Run())
}

// fake speaks the protocol on its standard input and output; mode picks how it behaves.
func fake(mode string) int {
	in := bufio.NewReader(os.Stdin)
	enc := json.NewEncoder(os.Stdout)
	send := func(m map[string]any) {
		m["jsonrpc"] = "2.0"
		_ = enc.Encode(m)
	}
	notify := func(method string, params any) { send(map[string]any{"method": method, "params": params}) }
	answer := func(id json.RawMessage, result any) { send(map[string]any{"id": id, "result": result}) }
	manifest := map[string]any{"protocol": 1, "version": "1.0", "tiles": []string{"now"}, "pages": []string{"detail"},
		"actions":   []map[string]string{{"kind": "ping", "effect": "go"}, {"kind": "clear", "effect": "do"}, {"kind": "slow", "effect": "go"}},
		"subscribe": []string{"chats"}}
	if mode == "badproto" {
		manifest["protocol"] = 2
	}
	if mode == "more" { // its tile on MORE, and a name that is not one of its tiles
		manifest["more"] = []string{"now", "nope"}
	}
	if mode == "replaces" { // its tile in the spot of PLANS, and a name that is not one of its tiles
		manifest["replaces"] = map[string]string{"now": "plans", "nope": "usage"}
	}
	if mode == "layouts" { // its detail page laid out in its code
		manifest["layouts"] = map[string]any{"detail": [][]string{{"back", "title", "", "", ""}, {"", "", "", "", ""}, {"", "", "", "", "reset"}}}
	}
	tile := func(words, state string, hold any) {
		k := map[string]any{"face": map[string]any{"icon": "cloud", "words": words, "state": state},
			"tap": map[string]any{"kind": "page", "page": "detail", "id": "north"}, "id": "now"}
		if hold != nil {
			k["hold"] = hold
		}
		notify("tiles/set", map[string]any{"tile": "now", "keys": []any{k}})
	}
	chats, closed := -1, ""
	for {
		line, err := in.ReadBytes('\n')
		if err != nil {
			return 0 // its input closed: deckd is done with it
		}
		var m struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
			Error  *rpcError       `json:"error"`
		}
		_ = json.Unmarshal(line, &m)
		if m.Method == "" && m.Error != nil {
			tile("SKY", fmt.Sprintf("REFUSED %d", m.Error.Code), nil)
			continue
		}
		switch m.Method {
		case "initialize":
			if mode == "silent" {
				continue
			}
			var p InitializeParams
			_ = json.Unmarshal(m.Params, &p)
			if mode == "eager" {
				tile("EARLY", "TOO SOON", nil) // before its answer: deckd cannot know its tiles yet
			}
			answer(m.ID, manifest)
			if mode == "crash" {
				return 3
			}
			var s struct{ City string }
			_ = json.Unmarshal(p.Settings, &s)
			tile("SKY", fmt.Sprintf("%s %s %d", p.Name, s.City, len(p.Tiles)), nil)
			switch mode {
			case "garbage":
				for range 150 {
					fmt.Println("not json")
				}
			case "huge":
				_, _ = os.Stdout.Write(append(bytes.Repeat([]byte("x"), 2<<20), '\n'))
				tile("AFTER", "A LONG LINE", nil)
			case "stderr":
				for i := range 50 {
					fmt.Fprintf(os.Stderr, "line %d \x1b[31mred\x1b[0m\n", i)
				}
			case "undeclared":
				tile("SKY", "MERGE", map[string]any{"kind": "gate"})
			case "asks":
				send(map[string]any{"id": 99, "method": "deck/press", "params": map[string]any{}})
			case "args":
				tile("ARGS", strings.Join(os.Args[3:], " "), nil)
			case "picture":
				dot := "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="
				notify("tiles/set", map[string]any{"tile": "now", "keys": []any{map[string]any{
					"face": map[string]any{"image": dot, "words": "DOT"}, "id": "dot"}}})
			}
		case "state":
			if mode != "basic" {
				continue // only the test of state hears it: elsewhere it would change the tile under the test
			}
			var s struct{ Chats []json.RawMessage }
			_ = json.Unmarshal(m.Params, &s)
			chats = len(s.Chats)
			tile("SKY", strings.TrimSpace(fmt.Sprintf("CHATS %d %s", chats, closed)), nil)
		case "page/open":
			var p PageRef
			_ = json.Unmarshal(m.Params, &p)
			notify("page/set", map[string]any{"page": p.Page, "id": p.ID, "title": "DETAIL", "state": "FOR " + strings.ToUpper(p.ID),
				"keys": []any{
					map[string]any{"face": map[string]any{"words": "PING"}, "tap": map[string]any{"kind": "ping"}, "id": "ping"},
					map[string]any{"face": map[string]any{"words": "CLEAR", "state": "HOLD 1 SECOND"},
						"hold": map[string]any{"kind": "clear", "id": "7"}, "id": "clear"},
					map[string]any{"face": map[string]any{"words": "SLOW"}, "tap": map[string]any{"kind": "slow"}, "id": "slow"},
					map[string]any{"face": map[string]any{"words": "HOME"}, "tap": map[string]any{"kind": "page", "page": "home"}, "id": "home"},
				}})
		case "page/close":
			var p PageRef
			_ = json.Unmarshal(m.Params, &p)
			closed = "CLOSED"
			tile("SKY", strings.TrimSpace(fmt.Sprintf("CHATS %d %s", chats, closed)), nil)
		case "action/run":
			var a ActionRun
			_ = json.Unmarshal(m.Params, &a)
			switch {
			case a.Kind == "ping":
				answer(m.ID, map[string]any{"ok": true, "word": "PONG"})
			case a.Kind == "clear" && a.DryRun:
				answer(m.ID, map[string]any{"ok": true, "word": "DRY RUN"})
			case a.Kind == "clear":
				answer(m.ID, map[string]any{"ok": true, "word": "CLEARED", "lines": []string{"CLEARED", a.ID}})
			}
		case "shutdown":
			if mode == "stubborn" {
				time.Sleep(time.Hour) // no answer, and it never reads its input again
			}
			answer(m.ID, nil)
		}
	}
}

// fast is the timing for tests.
var fast = timing{backoff: 20 * time.Millisecond, maxBackoff: 80 * time.Millisecond, initialize: 2 * time.Second,
	action: 300 * time.Millisecond, shutdown: 300 * time.Millisecond, state: 20 * time.Millisecond, pageGone: 100 * time.Millisecond,
	settle: 30 * time.Millisecond}

type logs struct {
	mu    sync.Mutex
	lines []string
}

func (l *logs) logf(f string, a ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, fmt.Sprintf(f, a...))
}

func (l *logs) count(s string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for _, line := range l.lines {
		if strings.Contains(line, s) {
			n++
		}
	}
	return n
}

// settings with one fake extension, named name, in the grid's first place.
func settings(t *testing.T, name, mode string) *config.Config {
	t.Helper()
	cfg, err := config.Parse([]byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Extensions = map[string]config.Extension{name: {Command: []string{os.Args[0], "deckd-test-extension", mode},
		Settings: json.RawMessage(`{"city": "north"}`)}}
	blank := []string{"blank", "blank", "blank", "blank", "blank"}
	cfg.Grid = [][]string{{name + ":now", "blank", "blank", "blank", "more"}, blank, blank}
	return cfg
}

// run starts a host and stops it when the test ends.
func run(t *testing.T, cfg *config.Config, l *logs) (*Host, context.CancelFunc) {
	t.Helper()
	return runWith(t, cfg, l, fast)
}

// runWith is run with the given timings.
func runWith(t *testing.T, cfg *config.Config, l *logs, tm timing) (*Host, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	h := start(ctx, cfg, l.logf, nil, tm)
	t.Cleanup(func() {
		cancel()
		h.Wait()
		if t.Failed() {
			l.mu.Lock()
			t.Logf("the host's log: %q", l.lines)
			l.mu.Unlock()
		}
	})
	return h, cancel
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("waited 10 s for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func draw(cfg *config.Config, view layout.View, snap live.Snapshot) [layout.N]layout.Key {
	return layout.Layout(layout.Input{Now: time.Now(), Cfg: cfg, Mem: layout.NewMemory(), View: view, Snap: snap})
}

// An extension's tile shows its keys where the grid names it, hears what it subscribed to, opens its page, and runs
// its actions after deckd's checks: a tap never runs one of effect do, and a dry run reaches it as one.
func TestAnExtensionShowsItsKeysAndRunsItsActions(t *testing.T) {
	l := &logs{}
	cfg := settings(t, "fake-basic", "basic")
	h, cancel := run(t, cfg, l)
	var home [layout.N]layout.Key
	waitFor(t, "its first keys", func() bool {
		home = draw(cfg, layout.View{}, live.Snapshot{})
		return home[0].Face.Name == "SKY"
	})
	if home[0].Face.State != "fake-basic north 1" {
		t.Fatalf("initialize said %q; want its name, its settings and its one tile", home[0].Face.State)
	}
	if tap := home[0].Tap; tap == nil || tap.Kind != "view" || tap.View != "fake-basic:detail" || tap.ID != "north" {
		t.Fatalf("its tap %+v: want its own page, named as deckd registered it", tap)
	}
	two := live.Snapshot{Sessions: []live.SessionSnap{{ID: "a", Name: "one"}, {ID: "b", Name: "two"}}}
	waitFor(t, "the state it subscribed to", func() bool { return draw(cfg, layout.View{}, two)[0].Face.State == "CHATS 2" })

	view := layout.View{Name: "fake-basic:detail", ID: "north", Entered: time.Now()}
	var page [layout.N]layout.Key
	waitFor(t, "its page", func() bool {
		page = draw(cfg, view, two)
		return page[2].Face.Name == "PING"
	})
	if page[1].Face.Name != "DETAIL" || page[2].Tap.Kind != "fake-basic:ping" || page[3].Hold == nil ||
		page[3].Hold.Kind != "fake-basic:clear" || page[3].HoldMs != 1000 || page[5].Tap.Kind != "view" || page[5].Tap.View != "home" {
		t.Fatalf("page %+v / %+v / %+v / %+v", page[1].Face, page[2].Tap, page[3], page[5].Tap)
	}

	env := &actions.Env{Receipts: actions.NewReceipts(filepath.Join(t.TempDir(), "receipts.jsonl"))}
	ctx := context.Background()
	if o := env.Perform(ctx, *page[2].Tap, false); !o.OK || o.Word != "PONG" {
		t.Fatalf("ping: %+v", o)
	}
	if o := env.Perform(ctx, *page[3].Hold, false); o.OK || o.Word != "HOLD IT" {
		t.Fatalf("an action of effect do on a tap: %+v", o)
	}
	env.DryRun = true
	if o := env.Perform(ctx, *page[3].Hold, true); o.Word != "DRY RUN" {
		t.Fatalf("a dry run: %+v", o)
	}
	env.DryRun = false
	if o := env.Perform(ctx, *page[3].Hold, true); !o.OK || o.Word != "CLEARED" || len(o.Lines) != 2 || o.Lines[1] != "7" {
		t.Fatalf("a hold: %+v", o)
	}
	if o := env.Perform(ctx, *page[4].Tap, false); o.Word != "NO ANSWER" {
		t.Fatalf("an action it never answers: %+v", o)
	}

	waitFor(t, "page/close once its page is gone", func() bool {
		return draw(cfg, layout.View{}, two)[0].Face.State == "CHATS 2 CLOSED"
	})

	cancel()
	done := make(chan struct{})
	go func() { h.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the host did not stop")
	}
	if got := draw(cfg, layout.View{}, two)[0].Face.State; got != "STOPPED" {
		t.Fatalf("after deckd stops it: %q", got)
	}
}

// An extension that exits shows STOPPED, starts again, and after five stops in five minutes stays stopped, until a
// file its command names changes: saving a fix brings it back (customization review, E13).
func TestAnExtensionThatKeepsStoppingIsLeftStopped(t *testing.T) {
	l := &logs{}
	cfg := settings(t, "fake-crash", "crash")
	script := filepath.Join(t.TempDir(), "fix.py")
	if err := os.WriteFile(script, []byte("one"), 0o600); err != nil {
		t.Fatal(err)
	}
	xc := cfg.Extensions["fake-crash"]
	xc.Command = append(xc.Command, script)
	cfg.Extensions["fake-crash"] = xc
	run(t, cfg, l)
	waitFor(t, "the line for giving up", func() bool { return l.count("stopped 5 times in 5m0s") == 1 })
	time.Sleep(10 * fast.maxBackoff) // left stopped: no more runs
	if n := l.count("fake-crash stopped: it exited: exit status 3; starting it again"); n != crashes-1 {
		t.Fatalf("%d restarts logged, want %d: %q", n, crashes-1, l.lines)
	}
	if k := draw(cfg, layout.View{}, live.Snapshot{})[0]; k.Face.Name != "FAKE-CRASH" || k.Face.State != "STOPPED" {
		t.Fatalf("its tile: %+v", k.Face)
	}
	if err := os.WriteFile(script, []byte("two"), 0o600); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "a second round after the save", func() bool { return l.count("stopped 5 times in 5m0s") == 2 })
	if l.count("fake-crash: a file in its command changed; starting it again") != 1 {
		t.Fatalf("the save was not logged once: %q", l.lines)
	}
}

// An extension that names no file of its own in its command stays stopped for good after five stops, as nothing could
// bring it back but a restart of deckd: supervise returns.
func TestAnExtensionWithNoFilesIsLeftStoppedForGood(t *testing.T) {
	l := &logs{}
	cfg := settings(t, "fake-false", "plain")
	xc := cfg.Extensions["fake-false"]
	xc.Command = []string{"/usr/bin/false"} // a program of the system's: not watched
	cfg.Extensions["fake-false"] = xc
	h, _ := run(t, cfg, l)
	done := make(chan struct{})
	go func() { h.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("still waiting on it")
	}
	if l.count("deckd starts it again when deckd starts again") != 1 || l.count("or when a file") != 0 {
		t.Fatal("the line for giving up is not the one for good")
	}
}

// The files a command names that deckd watches: your script and a program you built, never a data file it is handed
// or a program of the system's or a package manager's.
func TestTheFilesDeckdWatches(t *testing.T) {
	dir := t.TempDir()
	script, data, built := filepath.Join(dir, "hello.py"), filepath.Join(dir, "notes.json"), filepath.Join(dir, "mydeck")
	for f, mode := range map[string]os.FileMode{script: 0o600, data: 0o600, built: 0o700} {
		if err := os.WriteFile(f, []byte("x"), mode); err != nil {
			t.Fatal(err)
		}
	}
	got := commandFiles([]string{"/usr/bin/python3", script, data, "-v", "", "no-such-file"})
	if !got[script] || got[data] || got["/usr/bin/python3"] {
		t.Fatalf("watched %v", got)
	}
	if got := commandFiles([]string{built}); !got[built] {
		t.Fatalf("a program you built is not watched: %v", got)
	}
}

// An extension starts again when a file its command names changes, at once and without counting as a stop: six saves
// in a row never make deckd give up on it.
func TestAnExtensionStartsAgainWhenItsFileChanges(t *testing.T) {
	l := &logs{}
	cfg := settings(t, "fake-edit", "plain")
	script := filepath.Join(t.TempDir(), "hello.py")
	if err := os.WriteFile(script, []byte("0"), 0o600); err != nil {
		t.Fatal(err)
	}
	xc := cfg.Extensions["fake-edit"]
	xc.Command = append(xc.Command, script)
	cfg.Extensions["fake-edit"] = xc
	run(t, cfg, l)
	sky := func() bool { return draw(cfg, layout.View{}, live.Snapshot{})[0].Face.Name == "SKY" }
	waitFor(t, "the first run", sky)
	for i := 1; i <= crashes+1; i++ {
		if err := os.WriteFile(script, []byte(strconv.Itoa(i)), 0o600); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "a run after the save", func() bool {
			return l.count("fake-edit: a file in its command changed; starting it again") == i
		})
		waitFor(t, "its key again", sky)
	}
	if l.count("stopped") != 0 {
		t.Fatalf("a save counted as a stop: %q", l.lines)
	}
}

// An extension that speaks another protocol, never answers initialize, or sends what deckd cannot use is stopped,
// and the log says why.
func TestAnExtensionDeckdCannotUseIsStopped(t *testing.T) {
	for _, c := range []struct{ mode, why string }{
		{"badproto", "it speaks protocol 2, deckd speaks 1"},
		{"silent", "no answer to initialize in 2s"},
		{"garbage", "it sent 100 lines deckd could not use"},
	} {
		t.Run(c.mode, func(t *testing.T) {
			l := &logs{}
			run(t, settings(t, "fake-"+c.mode, c.mode), l)
			waitFor(t, c.why, func() bool { return l.count(c.why) > 0 })
		})
	}
}

// A line over 1 MiB is dropped, and the line after it is read.
func TestALineTooLongIsDropped(t *testing.T) {
	l := &logs{}
	cfg := settings(t, "fake-huge", "huge")
	run(t, cfg, l)
	waitFor(t, "the line after the long one", func() bool { return draw(cfg, layout.View{}, live.Snapshot{})[0].Face.Name == "AFTER" })
	if l.count("a line over 1 MiB") != 1 {
		t.Fatalf("log: %q", l.lines)
	}
}

// A key cannot name an action that is not the extension's own, such as deckd's merge.
func TestAKeyCannotNameAnotherAction(t *testing.T) {
	l := &logs{}
	cfg := settings(t, "fake-undeclared", "undeclared")
	run(t, cfg, l)
	var k layout.Key
	waitFor(t, "the key", func() bool {
		k = draw(cfg, layout.View{}, live.Snapshot{})[0]
		return k.Face.State == "MERGE"
	})
	if k.Hold != nil {
		t.Fatalf("its hold reached the deck: %+v", k.Hold)
	}
	waitFor(t, "the log line", func() bool { return l.count(`names action "gate", which is not one of its own`) == 1 })
}

// What an extension prints on its standard error goes to deckd's log, 20 lines a minute, printable.
func TestStandardErrorGoesToTheLog(t *testing.T) {
	l := &logs{}
	_, cancel := run(t, settings(t, "fake-stderr", "stderr"), l)
	waitFor(t, "twenty lines", func() bool { return l.count("extension fake-stderr: line ") == logLines })
	cancel()
	waitFor(t, "the count of the rest", func() bool { return l.count("extension fake-stderr: 30 more lines") == 1 })
	if l.count("\x1b") != 0 || l.count("?[31mred?[0m") != logLines {
		t.Fatalf("control characters reached the log: %q", l.lines[:3])
	}
}

// An extension that answers no shutdown and never exits is killed.
func TestAnExtensionThatWillNotStopIsKilled(t *testing.T) {
	l := &logs{}
	cfg := settings(t, "fake-stubborn", "stubborn")
	h, cancel := run(t, cfg, l)
	waitFor(t, "it running", func() bool { return draw(cfg, layout.View{}, live.Snapshot{})[0].Face.Name == "SKY" })
	cancel()
	done := make(chan struct{})
	go func() { h.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("it is still running")
	}
}

// deckd doctor reads each extension's manifest, and says which tiles the grid names that it does not have.
func TestDoctorReadsEachManifest(t *testing.T) {
	cfg := settings(t, "fake-doctor", "basic")
	cfg.Grid[1][0] = "fake-doctor:later"
	cfg.Extensions["fake-missing"] = config.Extension{Command: []string{filepath.Join(t.TempDir(), "no-such-program")}}
	reports := Check(context.Background(), cfg)
	if len(reports) != 2 || reports[0].Name != "fake-doctor" || reports[1].Name != "fake-missing" {
		t.Fatalf("reports %+v", reports)
	}
	if r := reports[0]; r.Err != nil || r.Manifest.Version != "1.0" || len(r.Missing) != 1 || r.Missing[0] != "later" {
		t.Fatalf("fake-doctor: %+v", r)
	}
	if reports[1].Err == nil {
		t.Fatal("a program that is not there: no error")
	}
	if bad := layout.CheckGrid(cfg.Grid); len(bad) != 0 {
		t.Fatalf("the grid names its tiles, which deckd takes: %q", bad)
	}
}

// A manifest names its parts in lower case, once each, and subscribes to what deckd has.
func TestAManifestIsChecked(t *testing.T) {
	good := Manifest{Protocol: 1, Tiles: []string{"now"}, Pages: []string{"detail"}, Subscribe: []string{"chats", "pullRequests"}}
	if err := good.check(); err != nil {
		t.Fatal(err)
	}
	good.Subscribe = wire.Subscriptions // everything deckd has
	if err := good.check(); err != nil {
		t.Fatal(err)
	}
	laid := [][]string{{"back", "title", "", "", ""}, {"", "", "", "", ""}, {"", "", "", "", "reset"}}
	good.Layouts = map[string][][]string{"detail": laid, "home": laid}
	if err := good.check(); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []Manifest{
		{Protocol: 1, Pages: []string{"detail"}, Layouts: map[string][][]string{"other": laid}},
		{Protocol: 1, Pages: []string{"detail"}, Layouts: map[string][][]string{"detail": laid[:2]}},
		{Protocol: 1, Layouts: map[string][][]string{"home": {{"chats"}, {"chats"}, {"chats"}}}},
		{Protocol: 2},
		{Protocol: 1, Tiles: []string{"Now"}},
		{Protocol: 1, Pages: []string{"a", "a"}},
		{Protocol: 1, Actions: []ActionSpec{{Kind: "x:y"}}},
		{Protocol: 1, Actions: []ActionSpec{{Kind: "chat", Effect: wire.Go}}}, // deckd's own: its keys' chat is deckd's
		{Protocol: 1, Actions: []ActionSpec{{Kind: "open", Effect: wire.Go}}},
	} {
		if bad.check() == nil {
			t.Errorf("took %+v", bad)
		}
	}
	// A part of the state this deckd does not have is left out, not refused: a newer library asks for more.
	newer := Manifest{Protocol: 1, Subscribe: []string{"chats", "calendar"}}
	if err := newer.check(); err != nil || !slices.Equal(newer.unknownSubscriptions(), []string{"calendar"}) {
		t.Fatalf("a newer library's subscription: %v, unknown %v", err, newer.unknownSubscriptions())
	}
}

// An extension hears only what it subscribed to: subscribed to the call and the tabs, it gets those and nothing else,
// whatever else deckd reads.
func TestAnExtensionHearsOnlyWhatItSubscribedTo(t *testing.T) {
	five := 40
	all := wire.State{Page: "home", Chats: []wire.Chat{{ID: "a"}}, PullRequests: []wire.PullRequest{{Number: 1}},
		Commands: []wire.Command{{ID: "c"}}, Usage: &wire.Usage{FiveHour: &five}, AWS: &wire.AWS{SignedIn: true},
		Call: &wire.Call{App: "zoom", InCall: true}, Granola: &wire.Granola{Installed: true}, Slack: &wire.Slack{Badge: "1"},
		Badges: map[string]wire.Badge{"Mail": {Running: true, Label: "4"}}, Tabs: []wire.Tab{{ID: "Dia/w1/t1"}}, Meetings: []wire.Meeting{{Title: "x"}}, Mac: &wire.Mac{MicKnown: true}}
	x := &ext{man: Manifest{Subscribe: []string{"call", "tabs"}}}
	x.seeLocked(all)
	v := x.view
	if v.Call == nil || !v.Call.InCall || len(v.Tabs) != 1 || v.Page != "home" {
		t.Fatalf("what it subscribed to: %+v", v)
	}
	if v.Chats != nil || v.PullRequests != nil || v.Commands != nil || v.Usage != nil || v.AWS != nil || v.Granola != nil ||
		v.Slack != nil || v.Badges != nil || v.Meetings != nil || v.Mac != nil {
		t.Fatalf("more than it subscribed to: %+v", v)
	}
	for _, name := range wire.Subscriptions { // each name reaches its own part
		x := &ext{man: Manifest{Subscribe: []string{name}}}
		x.seeLocked(all)
		b, err := json.Marshal(x.view)
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]any
		if err := json.Unmarshal(b, &got); err != nil {
			t.Fatal(err)
		}
		if _, ok := got[name]; !ok || len(got) != 2 { // the page, and that part
			t.Errorf("subscribed to %s: got %s", name, b)
		}
	}
}

// An extension's code may lay out its pages: deckd lays the page out so once the extension starts, and says the layout
// came from it.
func TestAnExtensionLaysOutItsPage(t *testing.T) {
	cfg := settings(t, "fake-laid", "layouts")
	t.Cleanup(func() { layout.SetExtensionLayouts("fake-laid", nil, nil) })
	run(t, cfg, &logs{})
	waitFor(t, "the layout from its code", func() bool { return layout.LayoutSource(cfg, "fake-laid:detail") == "extension fake-laid" })
	if rows := layout.LayoutOf(cfg, "fake-laid:detail"); len(rows) != 3 || rows[2][4] != "reset" {
		t.Fatalf("layout %q", rows)
	}

	// deckd doctor's check reads the layouts too, without running the extension.
	cfg = settings(t, "fake-laid-check", "layouts")
	t.Cleanup(func() { layout.SetExtensionLayouts("fake-laid-check", nil, nil) })
	if r := Check(context.Background(), cfg); len(r) != 1 || r[0].Err != nil {
		t.Fatalf("check: %+v", r)
	}
	if src := layout.LayoutSource(cfg, "fake-laid-check:detail"); src != "extension fake-laid-check" {
		t.Fatalf("after the check: %q", src)
	}
}

// deckd answers a request from an extension with an error: it takes notifications only.
func TestARequestFromAnExtensionIsRefused(t *testing.T) {
	cfg := settings(t, "fake-asks", "asks")
	run(t, cfg, &logs{})
	waitFor(t, "the refusal", func() bool { return draw(cfg, layout.View{}, live.Snapshot{})[0].Face.State == "REFUSED -32601" })
}

// What an extension sends is kept to what the deck can use: a tile shows as many keys as it has places, a page keeps
// 120 keys, and 32 pages are kept, never dropping the one on show.
func TestWhatAnExtensionSendsIsKeptInBounds(t *testing.T) {
	x := &ext{name: "fake-bounds", log: func(string, ...any) {}, kick: func() {}, warned: map[string]bool{}}
	c := newConn()
	x.accept(c, Manifest{Protocol: 1, Tiles: []string{"now"}, Pages: []string{"list"}})
	keys := make([]wire.Key, 200)
	for i := range keys {
		keys[i] = wire.Key{Face: wire.Face{Words: "K"}, ID: strconv.Itoa(i)}
	}
	b, _ := json.Marshal(TilesSet{Tile: "now", Keys: keys})
	if err := x.handle(c, mTilesSet, b); err != nil {
		t.Fatal(err)
	}
	if got := len(x.tileKeys("now", wire.State{}, 3)); got != 3 {
		t.Fatalf("a tile with 3 places shows %d keys", got)
	}
	x.open = PageRef{Page: "list", ID: "0"}
	for i := range 40 {
		b, _ := json.Marshal(PageSet{Page: "list", ID: strconv.Itoa(i), Title: "LIST", Keys: keys})
		if err := x.handle(c, mPageSet, b); err != nil {
			t.Fatal(err)
		}
	}
	if len(x.pages) != maxPages {
		t.Fatalf("%d pages kept", len(x.pages))
	}
	if p, ok := x.pages[PageRef{Page: "list", ID: "0"}]; !ok || len(p.Keys) != maxKeys {
		t.Fatalf("the page on show: kept %v, %d keys", ok, len(p.Keys))
	}
	if _, ok := x.pages[PageRef{Page: "list", ID: "1"}]; ok {
		t.Fatal("the oldest page not on show was kept")
	}
	for _, bad := range []struct{ method, params string }{
		{mTilesSet, `{"tile":"later","keys":[]}`},
		{mPageSet, `{"page":"other","keys":[]}`},
		{mTilesSet, `{"tile":"now","keys":[{"face":{"kind":"gauge"}}]}`},
		{"tiles/clear", `{}`},
	} {
		if x.handle(c, bad.method, json.RawMessage(bad.params)) == nil {
			t.Errorf("took %s %s", bad.method, bad.params)
		}
	}
}

// An answer is kept to what a key shows: a word of at most 24 characters, and at most 4 lines of at most 40.
func TestAnAnswerIsKeptToWhatAKeyShows(t *testing.T) {
	long := strings.Repeat("A", 25)
	o := tidy(wire.Outcome{OK: true, Word: long, Lines: []string{"ONE", strings.Repeat("B", 41), "TWO", "THREE", "FOUR", "FIVE"}})
	if o.Word != "DONE" || !slices.Equal(o.Lines, []string{"ONE", "TWO", "THREE", "FOUR"}) {
		t.Fatalf("%+v", o)
	}
	if got := tidy(wire.Outcome{Word: long}).Word; got != "FAILED" {
		t.Fatalf("a long word that did not work: %q", got)
	}
	if w := strings.Repeat("É", 24); tidy(wire.Outcome{OK: true, Word: w}).Word != w {
		t.Fatal("24 characters of two bytes each were cut as 48")
	}
}

// An action whose effect changed since deckd registered it is refused until deckd starts again: a go that became a
// do must not run from a tap.
func TestAnActionWhoseEffectChangedIsRefused(t *testing.T) {
	l := &logs{}
	x := &ext{name: "fake-flip", log: l.logf, kick: func() {}, warned: map[string]bool{}}
	c := newConn()
	x.accept(c, Manifest{Protocol: 1, Actions: []ActionSpec{{Kind: "flip", Effect: wire.Go}}})
	x.accept(c, Manifest{Protocol: 1, Actions: []ActionSpec{{Kind: "flip", Effect: wire.Do}}})
	if o := x.run(context.Background(), "flip", false, wire.Action{}); o.Word != "RESTART DECKD" {
		t.Fatalf("%+v", o)
	}
	if l.count("action flip changed its effect since deckd started") != 1 {
		t.Fatalf("log %q", l.lines)
	}
}

// Keys sent before the answer to initialize are dropped, and logged; the extension runs on.
func TestKeysBeforeTheManifestAreDropped(t *testing.T) {
	l := &logs{}
	cfg := settings(t, "fake-eager", "eager")
	run(t, cfg, l)
	waitFor(t, "the keys sent after the answer", func() bool { return draw(cfg, layout.View{}, live.Snapshot{})[0].Face.Name == "SKY" })
	if l.count("a notification before its answer to initialize") != 1 {
		t.Fatalf("log %q", l.lines)
	}
}

// A picture an extension sends reaches the deck by a short name, not the picture itself.
func TestAnExtensionsPictureReachesTheDeck(t *testing.T) {
	cfg := settings(t, "fake-picture", "picture")
	run(t, cfg, &logs{})
	var k layout.Key
	waitFor(t, "its picture", func() bool {
		k = draw(cfg, layout.View{}, live.Snapshot{})[0]
		return k.Face.Name == "DOT"
	})
	if !strings.HasPrefix(k.Face.Image, "data:") || len(k.Face.Image) > 40 {
		t.Fatalf("its picture's name: %q", k.Face.Image)
	}
}

// ~/ in the program or an argument of an extension's command is your home, as the settings say.
func TestAnExtensionsArgumentsUnderHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cfg := settings(t, "fake-args", "args")
	x := cfg.Extensions["fake-args"]
	x.Command = append(x.Command, "~/deck/sky.txt", "not~/home")
	cfg.Extensions["fake-args"] = x
	run(t, cfg, &logs{})
	var k layout.Key
	waitFor(t, "its arguments", func() bool {
		k = draw(cfg, layout.View{}, live.Snapshot{})[0]
		return k.Face.Name == "ARGS"
	})
	if want := filepath.Join(home, "deck", "sky.txt") + " not~/home"; k.Face.State != want {
		t.Fatalf("arguments %q, want %q", k.Face.State, want)
	}
}

// Problems are logged once each, and past maxWarned of them the log says so once and goes quiet: before, every new
// problem past the cap was logged, with no end (review of PR 62).
func TestWarningsStopAtTheirCap(t *testing.T) {
	var lines []string
	x := &ext{name: "fake-noisy", log: func(f string, a ...any) { lines = append(lines, fmt.Sprintf(f, a...)) }, warned: map[string]bool{}}
	for i := 0; i < maxWarned+50; i++ {
		x.warnOnce(fmt.Sprintf("problem %d", i), "problem %d", i)
		x.warnOnce(fmt.Sprintf("problem %d", i), "problem %d again", i)
	}
	if len(lines) != maxWarned+1 || !strings.Contains(lines[maxWarned], "no more are logged") {
		t.Fatalf("%d lines; the last: %q", len(lines), lines[len(lines)-1])
	}
}

// An extension may list its tiles on MORE: MORE shows the tile's key after its own, unless home has it. A name that is
// not one of its tiles is logged and left out (customization review, S6).
func TestAnExtensionListsItsTileOnMore(t *testing.T) {
	cfg := settings(t, "fake-more", "more")
	cfg.Grid[0][0] = "blank"
	t.Cleanup(func() { layout.SetMoreTiles("fake-more", nil) })
	l := &logs{}
	run(t, cfg, l)
	onMore := func() bool {
		for p := range 4 {
			for _, k := range draw(cfg, layout.View{Name: "more", Page: p}, live.Snapshot{}) {
				if k.Face.Name == "SKY" {
					return true
				}
			}
		}
		return false
	}
	waitFor(t, "the tile on MORE", onMore)
	if l.count(`more names "nope", which is not one of its tiles`) != 1 {
		t.Errorf("the name that is not a tile was not logged once: %q", l.lines)
	}
	cfg.Grid[0][0] = "fake-more:now"
	if onMore() {
		t.Fatal("MORE lists the tile while home has it")
	}
}

// An extension's tile may take the spot of one of deckd's keys on the home deckd lays out; a name that is not one of
// its tiles is logged and left out (customization review, E14).
func TestAnExtensionTileReplacesAKey(t *testing.T) {
	cfg := settings(t, "fake-swap", "replaces")
	cfg.Grid = nil // the home deckd lays out
	t.Cleanup(func() { layout.SetReplaces("fake-swap", nil) })
	l := &logs{}
	run(t, cfg, l)
	waitFor(t, "the tile on home (where PLANS was, or the first empty spot while its tool is off)", func() bool {
		for _, k := range draw(cfg, layout.View{}, live.Snapshot{}) {
			if k.Face.Name == "SKY" {
				return true
			}
		}
		return false
	})
	if l.count(`replaces names "nope", which is not one of its tiles`) != 1 {
		t.Errorf("the name that is not a tile was not logged once: %q", l.lines)
	}
}

// A data file the command hands an extension is not watched, so writing it never starts the extension again; a watched
// file that keeps changing, more than maxChanges times a minute, is let go, so nothing restarts it forever.
func TestDataFilesAndBusyFilesDoNotLoop(t *testing.T) {
	l := &logs{}
	cfg := settings(t, "fake-busy", "plain")
	dir := t.TempDir()
	data, script := filepath.Join(dir, "notes.json"), filepath.Join(dir, "busy.py")
	for _, f := range []string{data, script} {
		if err := os.WriteFile(f, []byte("0"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	xc := cfg.Extensions["fake-busy"]
	xc.Command = append(xc.Command, data, script)
	cfg.Extensions["fake-busy"] = xc
	run(t, cfg, l)
	waitFor(t, "the first run", func() bool { return draw(cfg, layout.View{}, live.Snapshot{})[0].Face.Name == "SKY" })
	for i := range 5 {
		if err := os.WriteFile(data, []byte(strconv.Itoa(i)), 0o600); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * fast.settle)
	}
	if n := l.count("a file in its command changed"); n != 0 {
		t.Fatalf("writing the data file started it again %d times", n)
	}
	for i := 1; i <= maxChanges+1; i++ {
		if err := os.WriteFile(script, []byte(strconv.Itoa(i)), 0o600); err != nil {
			t.Fatal(err)
		}
		if i <= maxChanges {
			waitFor(t, "a run after the change", func() bool { return l.count("a file in its command changed; starting it again") == i })
		}
	}
	waitFor(t, "letting the busy file go", func() bool { return l.count("deckd stops watching them") == 1 })
	if err := os.WriteFile(script, []byte("more"), 0o600); err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * fast.settle)
	if n := l.count("a file in its command changed; starting it again"); n != maxChanges {
		t.Fatalf("%d restarts, want %d: it is still watched", n, maxChanges)
	}
}

// deckd doctor's check names a tile the settings' place gives an extension that its manifest does not have, as it
// does one the grid names: the deck would show NO TILE there.
func TestCheckNamesAPlacedTileTheExtensionLacks(t *testing.T) {
	cfg := settings(t, "fake-placed", "plain")
	cfg.Grid = nil
	cfg.Place = map[string]string{"fake-placed:now": "plans", "fake-placed:noww": "usage", "other:x": "prs"}
	r := Check(context.Background(), cfg)
	if len(r) != 1 || r[0].Err != nil || !slices.Equal(r[0].Missing, []string{"noww"}) {
		t.Fatalf("check: %+v", r)
	}
}
