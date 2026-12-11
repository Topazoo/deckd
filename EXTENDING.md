# Extending deckd

A new key, page, data source or action is one Go file that registers itself. The deck's safety rules (a tap never
changes anything, receipts before actions, panics contained) live in the core, so an extension gets them without
writing them and cannot switch them off.

There are also two ways to add things without Go packages of your own: a **script key** (any program that prints
JSON) and a **browser** (two AppleScript scripts).

## Where your file goes

Put it in `internal/extensions`, in a file whose name does not end in `_test.go`, and register from its `init`
function. Package `app` (the program `cmd/deckd` runs) links that package in, so the file is part of the next build;
nothing else needs editing.
deckd's packages are internal to its Go module, so extensions live in your clone of this repository.

Your test needs no registration call: Go runs the package's `init` functions before any test starts. (The example
below is the exception. It lives in a test file so it never reaches anyone's deck, so it registers from a
`register()` helper instead.)

Every name you register (source, tile, page, action) must be unique. A name used twice stops deckd as it starts,
with a message naming it. `deckd doctor` lists the tiles and actions already taken; in a test, `layout.Tiles()` and
`actions.Kinds()` do.

## One example with every part

`internal/extensions/example_test.go` is a whole extension, compiled and run by `go test`: an UNREAD key for GitHub
notifications.

1. A **data source** asks `gh` how many notifications are unread.
2. A **home key** shows the count.
3. A tap on it opens a **page** with OPEN ON GITHUB and MARK ALL READ.
4. MARK ALL READ is an **action** that runs only from a one-second hold.

In a real extension the registrations go in `init`:

```go
func init() {
	sources.Register("unread", unreadSource(github.Run, 2*time.Minute))
	layout.RegisterTile("unread", layout.TileFunc(unreadTile))
	layout.RegisterPage("unread", unreadPage)
	actions.Register("unreadClear", actions.Handler{Effect: actions.Do, Run: unreadClear})
}
```

Then put `"unread"` in the `grid` of your settings (`~/.config/deckd/config.json`, three rows of five tile names;
`deckd doctor` lists the tile names).

### 1. A data source

A source runs on its own goroutine from the moment the deck starts, whether or not any key shows it, and calls
`publish` with each new value. Tiles and pages read the latest value from `in.Ext`, under the name the source was
registered with: `sources.Register("unread", ...)` is read as `in.Ext["unread"]`. Publish plain values (a struct, not
a pointer you keep changing): tiles read them from other goroutines.

```go
type unread struct {
	Count int
}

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
```

A source only reads. To run a program it takes a `sources.Runner`, so a test can answer for the program. For real
use, pass `sources.Run`, which runs the program without a shell and returns what it printed (standard error goes
into the error), or `github.Run` for `gh`, which also turns off gh's prompts. Name programs by their full path, such
as `/usr/bin/pmset`: the Stream Deck app starts the deck with a short PATH, not your shell's. `command -v pmset` in
Terminal prints the full path.

### 2. A home key

A tile returns the keys for its places in the grid (`n` of them; a name repeated in the grid gets more places).

```go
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
```

What a key shows (`face.Key`):

| Field | What it is |
| --- | --- |
| `Name` | the key's words, at most two lines; the renderer picks the size and never cuts a word, so shorten text you do not control (a volume or branch name) |
| `State` | the bottom line |
| `Icon` | a file in `internal/render/icons`, without `.svg`; there are about 60, so check `ls internal/render/icons` before you plan a key around one |
| `Lane` | the key's colour, which always means a state (below) |
| `Mark` | `MarkPage` (a chevron: opens a page of keys) or `MarkOut` (an arrow: opens something on the Mac) |
| `Anim` | a motion the deck draws frame by frame: `face.AnimSpin` turns the key's icon once a second; empty for a still key |
| `Fps` | how many frames a second the key moves at; 0 is the settings' `frameRate`. The deck sets `Phase` itself |

The lanes, from `internal/face`:

| Lane | Looks | Means |
| --- | --- | --- |
| `Turn` | amber fill | your move: something waits on you |
| `Decide` | amber fill, as `Turn` | a decision waits on you (a question, a permission prompt) |
| `Work` | blue words | busy |
| `Stall` | red fill | stuck or failed, and a press fixes it |
| `OK` | green words | done, or passed |
| `Quiet` | grey | nothing to do |
| `Warn` | amber words, no fill | nothing to press, but close to a limit (a low battery) |
| `Notice` | red words, no fill | nothing to press, but worth knowing |

The icons are Phosphor Icons, bold weight. To add one, copy its `-bold.svg` file from `@phosphor-icons/core` into
`internal/render/icons` without the `-bold` suffix. A name that is not there draws nothing, and `render.Draw` reports
it (see Testing).

`Ident` says what the key is about. When a key's `Ident` changes, the deck ignores taps on it for 400 ms and holds
for 1.5 s, so a press meant for the key before it never lands on the new one.

### 3. A page

A page returns its title, a line under the title, and its keys. It gets the same `Input` as a tile, `in.Ext`
included. The deck puts BACK and the title first and adds NEXT when the keys do not fit on one page. Open it from a
key with `Tap: &layout.Action{Kind: "view", View: "unread"}`.

```go
func unreadPage(in layout.Input) (title, state string, keys []layout.Key) {
	open := layout.Key{Face: face.Key{Kind: face.Tile, Icon: "github-logo", Name: "OPEN ON GITHUB", Lane: face.Quiet, Mark: face.MarkOut},
		Tap: &layout.Action{Kind: "url", URL: "https://github.com/notifications", Label: "github notifications"}, Ident: "unread:open"}
	clear := layout.Key{Face: face.Key{Kind: face.Tile, Icon: "check-circle", Name: "MARK ALL READ", State: "HOLD 1 SECOND", Lane: face.Quiet},
		Hold: &layout.Action{Kind: "unreadClear", Label: "mark GitHub notifications read"}, HoldMs: int(layout.DoHold.Milliseconds()),
		Ident: "unread:clear"}
	return "GITHUB", "NOTIFICATIONS", []layout.Key{open, clear}
}
```

### 4. An action

A key's `Tap` or `Hold` names an action by its kind. Most keys need only the built-in ones (`deckd doctor` lists
every kind):

| Kind | Set | Does |
| --- | --- | --- |
| `view` | `View`, and `ID` for one item's page | opens a page |
| `back` | | goes back a page |
| `say` | `Lines` | shows a few words on the key for a moment |
| `url` | `URL`, an https link | opens it in the browser from your settings, in its tab if one is open |
| `file` | `Path`, a full path that exists | opens a file (text files as text); a folder or any other file shows in Finder; a missing path answers GONE |
| `copy` | `Text` | puts the text on the clipboard |
| `app` | `Text`, an app named in your settings' `apps` | opens the app |
| `refresh` | `Text`: a source (`github`, `agents`, `focus`, `browser`, `call`, `slack`, `mic`, `aws`), or empty | reads that source again now; empty reads all but `aws` (one AWS CLI start per role); an unknown name answers UNKNOWN |

A new action is a kind with a handler and an **effect**:

| Effect | For | Runs from |
| --- | --- | --- |
| `actions.Look` | something inside the deck (a page, a refresh) | a tap |
| `actions.Go` | opening a link, bringing a window or tab forward, copying | a tap |
| `actions.Do` | anything that changes something | a completed hold only |

```go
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
```

- The kind is any name not taken, such as `unreadClear`; a key names it in `Tap` or `Hold`, and a key's tap and hold
  can be different kinds. A kind nobody registered answers UNKNOWN.
- A key with a hold sets both `Hold` (the action) and `HoldMs` (how long, `layout.DoHold` for one second). Without
  `HoldMs` the hold never arms, and the key acts on taps only.
- `Word` replaces the key's name for 3 seconds after the action: a word or two in capitals, such as ALL READ.
- Run programs through `e.Run`, so tests and `deckd preview` can stand in for them, and honour `e.DryRun`.

What the core does around every action, whatever the handler says:

- A `Do` action from a tap is refused with HOLD IT. A hold is 1 second (`layout.DoHold`, and `layout.GateHold` for
  merges and applies); a key with a hold says HOLD 1 SECOND.
- For `Go` and `Do`, a receipt is written to `~/.deckd/receipts.jsonl` before the handler runs, and again after with
  the result. If the first receipt cannot be written, the action does not run.
- A handler that panics reports FAILED; the deck goes on.
- The first press after the Mac was locked or idle for 10 minutes only wakes the deck.
- A hold on an action already running shows that it is running and does nothing.

## Testing an extension

`TestTheUnreadExtension` in the example is a pattern to copy:

- **The source**, with a stand-in `Runner` that answers as the program would, publishing into a channel.
- **The keys**, from your settings: load a grid that names your tile with `config.Load`, check it with
  `cfg.Check()` and `layout.CheckGrid`, then call `layout.Layout(in)` with your source's value in `in.Ext`. It returns
  all 15 keys (`[layout.N]layout.Key`, an array), in reading order. A tile shows only where the grid names it; in
  the example's grid, `blank` is an empty key and `more` is the MORE key.
- **A page**: set `in.View = layout.View{Name: "unread", Entered: in.Now}`. Key 0 is BACK, key 1 the title, and your
  keys start at 2. A page has 13 places for keys. When there are more, each page holds 12 and key 14 is NEXT; set
  `in.View.Page = 1` to see the second page. On the last page that key reads FIRST PAGE.
- **Every key draws**: `render.Draw(face)` returns anything that would not fit or could not be drawn, such as a word
  too long for the key or an icon that does not exist. Check your result words too, by setting `Flash` on a face.
- **The action**, through `actions.Env.Perform`. It returns what the key will show (`OK`, `Word`, `Lines`), not the
  command, so record the command in the stand-in, as the example does. An `Env`'s `Run` is an `actions.Runner`
  struct (`Output`, and `Stdin` for a program that reads input), unlike a source's plain `Runner` function. Check
  that a tap is refused with HOLD IT, a hold in a dry run runs nothing, and a real hold runs the command you expect;
  the example flips `env.DryRun` between cases, so set it for each one.
- **Files**: the `file` action checks that its path exists, so point it at `t.TempDir()` in a test.

## A key without Go: script keys

Any program that prints one JSON object can be a key. In your settings:

```json
{
  "scripts": {
    "deploy": {
      "command": ["~/bin/deploy-status"],
      "every": "1m",
      "hold": { "run": ["~/bin/deploy-promote"], "label": "promote to prod", "ms": 1000 }
    }
  }
}
```

and `"script:deploy"` in the grid. What the program prints (every field optional):

```json
{"head": "DEPLOY", "name": "api prod", "state": "GREEN", "lane": "ok", "right": "3m",
 "open": "https://ci.example.com/run/1", "copy": "text for the clipboard", "armed": true}
```

`lane` is one of `decide`, `stall`, `turn`, `work`, `ok`, `quiet`. A tap opens `open` (an https link) or copies
`copy`. A hold runs the settings' `hold.run`, and only while the program says `"armed": true`. The program's output
can never name a command to run: only your settings can.

## A browser

deckd reads tabs and brings one forward through AppleScript. Dia, Google Chrome, Brave Browser, Microsoft Edge,
Vivaldi, Chromium and Safari are built in (`internal/apps/browser.go`). Another browser is two scripts:

```go
apps.RegisterBrowser("Some Browser", apps.Browser{List: listScript, Focus: focusScript})
```

- `List` prints one record per tab, records split by character 30 and fields by character 31: window id, tab id,
  `true` for the tab in front of its window, `true` when pinned, URL, title. It prints `NOTRUNNING` when the browser
  is not open.
- `Focus` runs with two arguments, a window id and a tab id (always arguments, never pasted into the script text),
  brings that tab forward and prints `ok`.

The `browser` setting names the browser the deck reads tabs from and opens links in.

## Reaching the network

Only `app` (the program), `internal/device`, `internal/preview` and `internal/bridge` may import Go's network packages,
and `app/boundary_test.go` fails the build if any other package does, even through what it imports. An extension
reaches the network through a program you already trust, run with `os/exec` (`gh`, `curl`, `aws`), the way the
example uses `gh`.

## Trying it

- `go test ./internal/extensions` runs the example.
- `bin/deckd preview` shows the live deck in a browser page on this Mac. A click is a tap and pressing and holding is a
  hold; every action there is a dry run unless you start it with `-live`.
- `bin/deckd frame -view unread -out unread.png` draws one page to a picture.
- `bin/deckd doctor` lists the tiles and actions it knows and any setting it could not use.

See [ARCHITECTURE.md](ARCHITECTURE.md) for how a change on your Mac reaches a key, and a press reaches an action.
