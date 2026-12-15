# Extending deckd

Choose the smallest integration that fits your idea. A **tile** occupies one or more Home keys.
A **page** can place up to 15 buttons on screen at a time, with navigation for larger lists.
An **Easel board** draws across ten keys and opens more detail on a tap.

| Build | Start here |
| --- | --- |
| A page with a timer, live meter or test progress | [Tour examples](examples/tour/README.md) in Python, JavaScript and TypeScript |
| A key in a running script | [Python](sdk/python/README.md) or [JavaScript and TypeScript](sdk/typescript/README.md) SDK |
| An extension in another language | [JSON-RPC protocol](docs/protocol.md) and [Ruby clock](examples/tour/utc.rb) |
| A Go extension linked into the app | [Build your own deckd](#your-own-deckd) and [GitHub notifications example](examples/unread/unread.go) |
| A drawing with live data | [Easel](#draw-on-the-easel) for Go, Python, JavaScript or TypeScript |
| A periodically refreshed command or custom browser | [Script keys](#a-key-without-go-script-keys) or [browser scripts](#a-browser) |

## An extension in any language

[Install deckd](README.md#install). With the Mac installer, download the [tour examples](examples/tour/README.md)
and run `python3 timer.py` inside the extracted directory. For deckd 0.3.0 or later installed via Homebrew, find the matching
libraries and examples below. From a checkout, set `share="$PWD"` at the repository root instead.

```sh
deckd --version
share="$(brew --prefix topazoo/deckd/deckd)/share/deckd"
ls "$share/sdk" "$share/examples/tour"
python3 "$share/examples/tour/timer.py"
```

The last command prints a registration example. Merge the `timer` entry into `extensions` in
`~/.config/deckd/config.json`, using the full script path it printed.

```json
{
  "extensions": {
    "timer": {"command": ["python3", "/path/to/share/deckd/examples/tour/timer.py"]}
  }
}
```

Put `timer:open` in one cell of your `grid` or `layouts.home`. In the Console preset, try replacing
`consolefun`. If you use the classic Home without a custom grid, add `"place": {"timer:open": "blank"}`
for the first empty position. Run `deckd doctor` to check the manifest. Tap **Focus** to try the timer.

deckd starts the configured program and exchanges [JSON-RPC messages](docs/protocol.md#initialize)
over stdin and stdout. Protocol 1 supports optional capabilities for page events, call policies and
Easel. The SDK handles negotiation. For manual implementations, answer `initialize` with the manifest,
wait for `initialized`, then publish your first keys.

**Trust the code you install.** An extension runs as your user. The host enforces holds for actions declared
as `do` and records receipts in `~/.deckd/receipts.jsonl`. It cannot control arbitrary work inside a script.
Use a tap for navigation and a completed hold for changes outside the extension. Even a dry-run preview
starts your processes and data sources.

## Reusable extensions and local setup

Keep grid choices, account names, optional integrations and private artwork in your local settings
directory. Share code and synthetic examples separately. The Go package and both scripting libraries
can register pages and call policies without enabling a dashboard.

- Set `"easel": true` in `~/.config/deckd/config.json` to use drawings with your existing layout.
  The optional `"easel"` tile opens the library. Add it to a chosen position in your grid.
- For a new installation, `deckd install -console -yes` creates the [Console dashboard](docs/console.md)
  with Easel. An existing config stays intact. To switch, [merge the preset grid](docs/console.md#existing-settings)
  into your settings. Connect [Claude Code or Codex](docs/easel.md#local-client-configuration) separately.
- Use SDK files from the same release as the executable. `deckd doctor` reports `sdkVersion` when
  the extension provides it and shows the bundled version if they differ. Update each extension's
  local library copy alongside your own script. Check the TypeScript declarations as well.

### Give meetings priority

Register the call behavior before the first draw. With `onCall` set to `"yield"`, the host protects
the controls even while the script is busy. A call cancels outstanding presses from that page,
shows the meeting controls and makes Back return to Home. The user can return to the page
after the call. The `stay` option controls the ordinary idle timeout separately.

The Python SDK accepts `on_call` on the page decorator. This example exposes a page from a tile.

```python
import deckd

@deckd.page(on_call="yield")
class Queue(deckd.Page):
    title = "Queue"
    stay = True

    def keys(self, deck):
        return [deckd.Key(title="Waiting", subtitle=str(len(deck.waiting_chats)), style="note")]

@deckd.tile
class Overview(deckd.Key):
    title = "Overview"
    opens = Queue

deckd.run()
```

JavaScript and TypeScript take `onCall` in the third argument to `page`.

```js
import { page, run, tile } from "./deckd.mjs";

const queue = page("queue", (deck) => ({
  title: "Queue", stay: true,
  keys: [{ title: "Waiting", subtitle: String(deck.waitingChats.length), style: "note" }],
}), { onCall: "yield" });
tile("overview", () => ({ title: "Overview", opens: queue }));
run();
```

In Go, `deck.NewPageWithOptions(name, opts, draw, rows...)` accepts the same optional layout
as `deck.NewPage` and returns a `deck.Opening`. Import `github.com/topazoo/deckd/deck` and
`strconv` for this example.

```go
var queue = deck.NewPageWithOptions("queue", deck.PageOptions{OnCall: "yield"},
	func(d deck.Deck, _ deck.Args) deck.Page {
		return deck.Page{Title: "Queue", Stay: true, Keys: []deck.Key{
			{Title: "Waiting", Subtitle: strconv.Itoa(len(d.WaitingChats)), Style: deck.Note},
		}}
	})

func init() {
	deck.Tile("overview", func(deck.Deck) deck.Key {
		return deck.Key{Title: "Overview", Opens: queue}
	})
}
```

| Transition | Python page method | JavaScript page option | Go `deck.PageOptions` |
| --- | --- | --- | --- |
| Open a page instance | `on_show` | `onShow` | `OnShow` |
| Pause during a call | `on_suspend` | `onSuspend` | `OnSuspend` |
| Explicitly return to the same instance | `on_resume` | `onResume` | `OnResume` |
| Retire the instance | `on_hide` | `onHide` | `OnHide` |

Callbacks observe transitions. Use them to start and stop subscriptions. Keep the handlers short
and synchronize shared state. Go observers receive a `deck.PageEvent` with `Page`, `Args` and `Reason`
on a separate worker. The host handles input cancellation without waiting for a callback.
The [wire lifecycle](docs/protocol.md#meeting-interruptions) describes how instance IDs work.

### Draw on the Easel

For a diagram, use the [Go client](deck/easel/easel.go), [Python SDK](sdk/python/README.md#draw-custom-easel-boards)
or [JavaScript SDK](sdk/typescript/README.md#custom-easel-drawings). The same drawing model lets you
place custom paths, filled polygons, curves, glyphs and live readings across a 100 × 40 canvas.
Bind a cell on the 5 × 2 drawing area to a detail or a child panel. Taps only navigate.

Start with the [Python queue](sdk/python/examples/easel_queue.py) or [JavaScript cache map](sdk/typescript/examples/cache.mjs).
Hosted scripts receive `DECKD_BIN`. For standalone clients, point it at the current executable.
These examples render PNGs locally without publishing drawings or requesting live data.

```sh
export DECKD_BIN="$(command -v deckd)"
python3 "$share/sdk/python/examples/easel_queue.py" --render queue.png
node "$share/sdk/typescript/examples/cache.mjs" > cache.png
```

In Go, use `easel.Sketch(title).Add(mark).Hotspot(column, row, node).Board(id, purpose)`.
Check the result with `easel.Validate`, then use `easel.Client{}` to render, draw or patch it.
The client looks for its explicit absolute `Executable`, then `DECKD_BIN`, then `~/.deckd/bin/deckd`.

Supply a stable ID and purpose, then patch the same board as
measurements change. Run the client from a worker or at a milestone so rendering a key never waits
for another process. During a call, accepted drawings remain in the library. Check visibility before
saying a drawing appeared on the keys.

## Your own deckd

Go builds one program from your code and deckd's, so an extension lives in a module of your own with a short `main`:

```go
// cmd/mydeck/main.go
package main

import (
	"github.com/topazoo/deckd/app"

	_ "example.com/you/deck-extras/unread" // each package registers what it adds from its init function
)

func main() { app.Main() }
```

Replace the example import with your own package path. In a module of your own, pin the matching
deckd release. Build on macOS using the [project toolchain](go.mod). The commands below target 0.3.0.

```sh
go get github.com/topazoo/deckd@v0.3.0
go mod tidy
go build -trimpath -o bin/mydeck ./cmd/mydeck
bin/mydeck install
```

The last command previews the destination. To install the custom build in place of the current plugin,
run `bin/mydeck install -yes`, then quit and reopen the Stream Deck app. The installer bundles the
executable you ran. Only an explicit `-from` selects a prebuilt plugin. If your build uses Spectrum,
embed the microphone purpose string as in [the macOS build script](scripts/build-console-macos.sh).

To try a working module directly from the source tree, use [examples/unread](examples/unread).
Its [go.mod](examples/unread/go.mod) includes a local `replace` for CI. Leave that directive out when
depending on a published tag.

An extension can also live inside this repository: a file in `internal/extensions` that registers from its `init`
function. Package `app` links that package in, so nothing else needs editing.

Every name you register (tile, page, source, action) must be unique. A name used twice stops deckd as it starts, with
a message naming it. `deckd doctor` lists the tiles and actions already taken.

## One example with every part

`examples/unread/unread.go` is a whole extension: an UNREAD key for GitHub notifications.

1. A **data source** asks `gh` how many notifications are unread.
2. A **home key** shows the count; a tap opens a **page** with OPEN ON GITHUB and MARK ALL READ.
3. MARK ALL READ runs only from a one-second hold.

```go
func init() {
	deck.Source("unread", Source(2*time.Minute))
	deck.Tile("unread", Tile)
}

// Notifications is the page the key opens: OPEN ON GITHUB, and MARK ALL READ, which only a hold runs.
var Notifications = deck.NewPage("unread", func(d deck.Deck, _ deck.Args) deck.Page {
	return deck.Page{Title: "GITHUB", Subtitle: "NOTIFICATIONS", Keys: []deck.Key{
		{Title: "OPEN ON GITHUB", Icon: "github-logo", Link: "https://github.com/notifications"},
		{Title: "MARK ALL READ", Icon: "check-circle", OnHold: MarkAllRead},
	}}
})
```

Then place it on home: the `grid` in your settings (`~/.config/deckd/config.json`) is three rows of five tile names.
For a custom layout, replace one cell with `"unread"`. This classic grid shows Unread in place of Plans.

```json
{
  "grid": [
    ["chats", "chats", "chats", "allchats", "newchat"],
    ["aws", "commands", "unread", "prs", "usage"],
    ["slack", "browser", "mic", "camera", "more"]
  ]
}
```

### 1. A data source

A source runs on its own goroutine from the moment deckd starts, whether or not any key shows it, and calls
`publish` with each new value. Keys read the latest from `Deck.Data`, under the source's name:
`deck.Source("unread", ...)` is read as `d.Data["unread"]`. Publish plain values (a struct, not a pointer you keep
changing): keys read them from other goroutines.

```go
type Unread struct {
	Count int
}

func Source(every time.Duration) func(ctx context.Context, publish func(any)) {
	return func(ctx context.Context, publish func(any)) {
		for {
			out, err := run(ctx, gh, "api", "notifications", "--jq", "length")
			if n, perr := strconv.Atoi(strings.TrimSpace(string(out))); err == nil && perr == nil {
				publish(Unread{Count: n})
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

A source only reads. `run` is the example's own variable holding `deck.RunProgram` (it runs a program without a shell;
what the program printed on standard error goes into the error), so a test can stand in for `gh`. Name programs by
their full path: the Stream Deck app starts deckd with a short PATH. `deck.Program("gh")` finds one in
`/opt/homebrew/bin`, `/usr/local/bin`, `/usr/bin` or `/bin`.

### 2. A home key

`deck.Tile(name, draw)` puts a key on home where the grid names it (`deck.Replaces(name, deck.Plans)` puts it where
PLANS is on the home deckd lays out, when your settings lay out none, and `deck.OnMore(name)` lists it on MORE too, for
a key that needs no spot on home); `draw` works out the key each time the deck draws
it, from what deckd sees (`deck.Deck`: the chats, the chats that wait on you, the pull requests, the commands chats
offered, Claude's use, the AWS sign-in, the call, Granola, Slack, the browser tabs, the day's meetings, the Mac, and
what sources published; the same values deckd's own keys are drawn from).

```go
func Tile(d deck.Deck) deck.Key {
	k := deck.Key{Title: "GITHUB", Subtitle: "NOT READ YET", Icon: "github-logo", Opens: Notifications}
	if u, ok := d.Data["unread"].(Unread); ok {
		k.Subtitle = "ALL READ"
		if u.Count > 0 {
			k.Subtitle, k.Status = strconv.Itoa(u.Count)+" UNREAD", deck.YourTurn
		}
	}
	return k
}
```

To drive a dial from application state, send `Progress: deck.Share(float64(done) / float64(total))`
when `total > 0`. Use `Loading: true` when the total is unknown. The host interpolates between readings
at up to 60 FPS by default. The `frameRate` setting caps rendering independently of input sampling.

#### Key fields

| Field | What it is |
| --- | --- |
| `Title` | its words, at most two lines; deckd picks the size and never cuts a word, so shorten text you do not control (a volume or branch name) |
| `Subtitle` | the bottom line |
| `Icon` | Use `deck.Icons()` to list available names |
| `Image` | a picture where the icon would go: a file, an https address, or `deck.ImageOf(img)` for one your code drew. An animated GIF plays at its own speed. Draw it at `deck.IconPixels` (58), `deck.KeyPixels` (144) for a whole key, or `deck.BlockPixels(wide, tall)` across keys |
| `Animation` | `&deck.Animation{Frames: ..., Fps: 12}`: pictures shown in turn, which deckd plays, and sends to the device only when the frame changes |
| `Answer` | what a press that worked shows where the icon was, in place of deckd's check, with `OnPress`'s word under it: a `*deck.Animation`, of one frame for a picture, played from its first frame |
| `Style` | `deck.Button` (the default: an icon or a picture, the title and the bottom line, in a box), `deck.Number` (the title set large, with what it counts as the bottom line), `deck.Note` (words on black, no box: information, not a button), `deck.Picture` (a picture or an animation across the whole key), or a gauge: `deck.Meter` (the title, the reading set large, a bar), `deck.Dial` (the same on an arc) or `deck.Levels` (vertical bars); `deck.Logo` (the picture or icon large, about 96 px, the title as one line under it) |
| `Status` | the key's colour, which always means a state (below) |
| `Dim`, `Spin` | drawn at about half brightness, for seen or not for now; its icon turning, for something running |
| `Progress`, `Loading` | a gauge: `deck.Share(0.42)`, from 0 to 1, which a `Meter` or `Dial` fills to and a `Button` draws round its edge; or `Loading` while it cannot tell how far along it is. deckd eases it from one value to the next |
| `Reading`, `Bars` | a meter's words in place of the percent (`"1.2 GB"`); its rows in place of its reading and bar, two at most: `[]deck.Bar{{Label: "TESTS", Progress: 0.7}}` |
| `WarnAt`, `AlertAt` | the gauge turns amber, then red, at or above these (0 to 1) |
| `Colors` | the gauge's own colours, `"#rrggbb"`, empty to full (bottom to top on `Levels`), blended; `deck.Spectrum` runs green to red |
| `Levels`, `Segments`, `Peaks` | a `Levels` key's bars from 0 to 1, left to right; drawn as blocks, as an LED meter's; with a cap at each bar's recent highest. Named over a rectangle of a `deck.Layout`, the key stands across those keys |
| `Opens` | a tap opens one of your pages, with a chevron in the corner |
| `Link`, `Copy` | a tap opens an https address (with an arrow in the corner), or puts text on the clipboard |
| `Chat` | a tap brings a chat's Terminal tab forward, by its `ID` from `Deck.Chats`; deckd finds the tab |
| `OnPress` | a tap runs it; it returns a word the key shows for a moment, such as ADDED, or "" for none. A press that changed the key itself shows the change instead |
| `OnHold` | a completed hold runs it: for anything that changes something. With no `Subtitle`, the key says HOLD 1 SECOND |
| `OnDoubleTap` | two taps in a row run it, in place of `OnPress` twice; it may return a word. deckd waits a moment after a tap on a key with one, so its `OnPress` runs that much later |
| `HoldFor` | how long the hold takes: one second when 0, five at most |
| `ID` | what the key is about, unique on its page: a tile's is its name, and a page key's is made from its title when empty. When the key in a place gets another id, deckd ignores taps on it for a moment, so give `ID` to a key whose words change but whose subject does not (a count in the title), or the other way round |

A tap does one thing: `Opens`, `Link`, `Copy`, `Chat` or `OnPress`.

The statuses:

| Status | Looks | Means |
| --- | --- | --- |
| `deck.YourTurn` | amber fill | your move: something waits on you |
| `deck.Decide` | amber fill, as `YourTurn` | a decision waits on you (a question, a permission prompt) |
| `deck.Busy` | blue words | working |
| `deck.Stuck` | red fill | stuck or failed, and a press fixes it |
| `deck.Done` | green words | done, or passed |
| `deck.Idle` | grey (the default) | nothing to do |
| `deck.Warning` | amber words, no fill | nothing to press, but close to a limit (a low battery) |
| `deck.Alert` | red words, no fill | nothing to press, but worth knowing |

The icons are Phosphor Icons, bold weight, in `internal/render/icons`. To add one for everyone, copy its `-bold.svg`
file from `@phosphor-icons/core` there without the `-bold` suffix, in a pull request to deckd; to add one for yourself,
put it in `~/.config/deckd/icons` as `<name>.svg`, and keys and settings take it by that name (`deckd doctor` lists
every icon). A name that is not there draws
nothing, and `deck.Problems` reports it (see Testing).

When the key in a place gets another `ID`, deckd ignores taps on it for 400 ms and holds for 1.5 s, so a press meant
for the key before it never lands on the new one.

### 3. A page

`deck.NewPage(name, draw)` makes a page and returns what a key's `Opens` takes. `draw` returns a `deck.Page`: its
title, the line under it, and its keys. On the deck a page is BACK, then the title, then its keys in order, left to
right and top to bottom; deckd adds NEXT when they do not fit.

A page for one of many things takes arguments: `Opens: week.With(deck.Args{"city": "north"})` opens the week page
for one city, and its draw function gets them as `args["city"]`.

A `deck.Layout` puts keys where you want them, three rows of five as the deck shows them: on a page, the `deck.Key`
values its draw returns (named by their ID or title), `deck.Back`, `deck.Title`, `deck.Blank` for a key left empty,
and `nil` for a spot its other keys fill in order. `deck.Home` lays out home the same way, with deckd's own keys
(`deck.Chats`, `deck.Mic`, `deck.More`...), the tiles `deck.Tile` returns, and `deck.Named("focus:timer")` for any
other key in the grid. A layout that cannot be stops deckd as it starts, naming it. The settings' `layouts` win.

```go
var addOne = deck.Key{Title: "ADD ONE", Icon: "plus-circle", OnPress: add}
var reset = deck.Key{Title: "RESET", Icon: "clock-counter-clockwise", OnHold: zero}

var Counter = deck.NewPage("counter", func(d deck.Deck, _ deck.Args) deck.Page {
	return deck.Page{Title: "COUNTER", Keys: []deck.Key{addOne, reset}}
}, deck.Layout{
	{deck.Back, deck.Title, addOne, nil, nil},
	{nil, nil, nil, nil, nil},
	{nil, nil, nil, nil, reset}, // RESET in the bottom right
})
```

### 4. What a press does

`MarkAllRead` is `OnHold` on the page's second key:

```go
func MarkAllRead() string {
	if _, err := run(context.Background(), gh, "api", "-X", "PUT", "notifications"); err != nil {
		return "FAILED"
	}
	return "ALL READ"
}
```

The host applies the following rules when dispatching presses.

- `OnHold` never runs from a tap: a tap on such a key is refused with HOLD IT.
- The host tries to record receipts in `~/.deckd/receipts.jsonl` before and after dispatch. A failed start
  receipt blocks `OnHold`. A tap can proceed even if logging fails.
- Plain `deckd preview` dry-runs press handlers. `-live-extensions` enables extension actions, including Go handlers. `-live` also enables built-in actions.
- A press that panics reports FAILED; a tile that panics shows TILE FAILED in red in its own place. The deck goes on.
- The first press after the Mac was locked or idle for 10 minutes only wakes the deck.
- A press on a key whose code is still running shows that it is running and does nothing.

## Testing an extension

`examples/unread/unread_test.go` is a pattern to copy, and it uses only package `deck`:

- **The source**, with a stand-in for `run` that answers as `gh` would, publishing into a channel.
- **The keys**: call your tile with a `deck.Deck` holding your source's value in `Data`, and check the key it returns.
- **Every key draws**: `deck.Problems(key)` names anything that would not work or not draw: a tap that does two
  things, words too long for the key, an icon that does not exist, a picture deckd cannot read. Check the words your
  presses leave on keys too.
- **The press**, the way deckd runs it: `deck.Press(key, held, receipts)` runs its tap, or its hold when `held` is
  true, through deckd's rules. A tap on a key that only holds runs nothing.

deckd's own tests check that its rules hold for every key.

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

`lane` is one of `decide`, `stall`, `turn`, `work`, `ok`, `notice`, `warn`, `quiet`, or a library's name for one
(`your-turn`, `busy`, `stuck`, `done`, `alert`, `warning`, `idle`). With `"icon"` (one of deckd's icons by name) or
`"image"` (a picture: a full path, `~/`, an https address or a `data:image` address, in any format deckd reads), the
key is a button with that picture, `name` its words and `state` its line; `head` and `right` are not shown then. A tap
opens `open` (an https link) or copies `copy`. A hold runs the settings' `hold.run`, and only while the program says
`"armed": true`. The program's output
can never name a command to run: only your settings can.

A key that only runs a command of yours needs no program: give the script a `hold` and no `command`, and a `title` and
`icon` if you like. It is always armed, a tap says to hold, and a hold runs the command:

```json
{"scripts": {"dark": {"title": "DARK MODE", "icon": "monitor-arrow-up",
  "hold": {"run": ["/usr/bin/osascript", "-e", "tell application \"System Events\" to tell appearance preferences to set dark mode to not dark mode"], "label": "dark mode"}}}}
```

## A browser

deckd reads tabs and brings one forward through AppleScript. Dia, Google Chrome, Brave Browser, Microsoft Edge,
Vivaldi, Chromium and Safari are built in (`internal/apps/browser.go` has their scripts). Another browser is two
scripts, registered from `init` like the rest:

```go
deck.Browser("Some Browser", listScript, focusScript)
```

- The first prints one record per tab, records split by character 30 and fields by character 31: window id, tab id,
  `true` for the tab in front of its window, `true` when pinned, URL, title. It prints `NOTRUNNING` when the browser
  is not open.
- The second runs with two arguments, a window id and a tab id (always arguments, never pasted into the script text),
  brings that tab forward and prints `ok`.

The `browser` setting names the browser the deck reads tabs from and opens links in.

## Reaching the network

For code contributed to this repository, [the boundary test](app/boundary_test.go) restricts network imports
to the application entry points, device, preview, browser bridge and media tooling. The Go example runs
`gh` through `deck.RunProgram`. External programs and independent modules run with their own permissions.
Keep network calls off the render path.

## Trying it

- `cd examples/unread && go test ./...` runs the example's test; `go build -o bin/mydeck ./cmd/mydeck` there builds a
  deckd with it in. The commands below work the same with deckd itself.
- `bin/mydeck preview` shows the live deck in a browser page on this Mac. A click is a tap and pressing and holding is a
  hold; every action there is a dry run unless you start it with `-live`. `-live-extensions` runs your keys' own
  actions for real and keeps deckd's own (merges, applies) dry runs.
- `bin/mydeck frame -view unread -out unread.png` draws one page to a picture.
- `bin/mydeck doctor` lists the tiles it knows and any setting it could not use.

See [ARCHITECTURE.md](ARCHITECTURE.md) for how a change on your Mac reaches a key, and a press reaches an action.
