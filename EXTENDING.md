# Extending deckd

An extension adds keys on home, pages and actions. There are two ways to write one, and they add the same things:

- **In any language:** a program deckd runs for as long as it runs, which talks to deckd in JSON on its standard input
  and output. In Python, [`sdk/python`](sdk/python/README.md) does the talking: a key is a class, its attributes what it
  shows and its methods what a press does, and a page is a class holding its keys. For another language, [docs/protocol.md](docs/protocol.md) is the whole protocol, and
  [`examples/protocol/counter.py`](examples/protocol/counter.py) speaks it by hand in under 100 lines.
- **In Go:** code that registers itself with package `deck`, the public package for extensions, built into a deckd of
  your own. The rest of this page is about this way, and most of it (what a key shows, lanes, actions and effects)
  holds for the other too: the protocol's JSON has the same names as package `deck`.

The deck's rules (a tap never changes anything, a change only from a completed hold, a receipt before it runs, a crash
contained to its own keys) live in deckd itself, so an extension gets them without writing them and cannot switch them
off, in either language.

There are also two smaller ways in: a **script key** (any program that prints one key as JSON, run every so often) and
a **browser** (two AppleScript scripts). Both are below.

Package `deck` is at v0: its names may still change while deckd's own keys move onto it.

Words used here:

- A **key** is one of the Stream Deck's 15 buttons, each a small screen. **Home** is the screen of keys deckd shows
  first; a **page** is another screen of keys, which a key opens.
- A **tile** puts keys on home, in the places the settings' grid gives it.
- A **source** reads something now and then (a count, a status) for keys to show.
- An **action** is what a press does. A **tap** is a short press; a **hold** is a press kept down for a set time,
  one second unless the key says otherwise. Only a hold may change something.
- A **receipt** is a line deckd writes to `~/.deckd/receipts.jsonl` before an action runs, and another after.

## An extension in any language

Name the program in your settings, and its tiles in the grid after its name:

```json
{
  "extensions": {
    "counter": {"command": ["/usr/bin/python3", "~/deck/counter.py"]}
  }
}
```

With `"counter:count"` in the grid, the key shows. deckd sends the program `initialize`, and it answers with what it
adds (its tiles, pages and actions, each action with its effect); it sends its keys when they change, and deckd asks it
to run its actions after deckd's own checks. [docs/protocol.md](docs/protocol.md) has every message with an example,
and what deckd does when an extension stops or sends what it cannot use.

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

Its `go.mod` requires a deckd that has package `deck` (`go get github.com/topazoo/deckd@main` gets the newest).
Build it, then put it on the Stream Deck in place of deckd:

```sh
go build -o bin/mydeck ./cmd/mydeck
bin/mydeck install -yes     # builds the Stream Deck plugin around bin/mydeck and copies it into the app
```

Then quit and reopen the Stream Deck app. (A `dist` folder where you run `install`, from `mydeck bundle`, is copied
instead.) `examples/unread` in this repository is such a module, built and tested in
CI against this checkout (its `go.mod` points at it with a `replace`, which your module leaves out).

An extension can also live inside this repository: a file in `internal/extensions` that registers from its `init`
function. Package `app` links that package in, so nothing else needs editing.

Every name you register (tile, page, source, action) must be unique. A name used twice stops deckd as it starts, with
a message naming it. `deckd doctor` lists the tiles and actions already taken.

## One example with every part

`examples/unread/unread.go` is a whole extension: an UNREAD key for GitHub notifications.

1. A **data source** asks `gh` how many notifications are unread.
2. A **home key** shows the count.
3. A tap on it opens a **page** with OPEN ON GITHUB and MARK ALL READ.
4. MARK ALL READ is an **action** that runs only from a one-second hold.

It registers the four from its `init` function. `Source`, `Tile`, `Page` and `Clear` are the example's own
functions, shown below:

```go
func init() {
	deck.RegisterSource("unread", Source(deck.RunProgram, 2*time.Minute))
	deck.RegisterTile("unread", Tile)
	deck.RegisterPage("unread", Page)
	deck.RegisterAction("unread:clear", deck.Do, Clear)
}
```

Then place it on home: the `grid` in your settings (`~/.config/deckd/config.json`) is three rows of five tile names.
A grid replaces the default whole, so start from the default. This is the default with UNREAD in place of PLANS (a
name repeated gets more places; `deckd doctor` lists the tile names):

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

A source runs on its own goroutine from the moment the deck starts, whether or not any key shows it, and calls
`publish` with each new value. Keys read the latest value from `State.Data`, under the name the source was registered
with: `deck.RegisterSource("unread", ...)` is read as `s.Data["unread"]`. Publish plain values (a struct, not a
pointer you keep changing): keys read them from other goroutines.

```go
type Unread struct {
	Count int
}

func Source(run func(ctx context.Context, name string, args ...string) ([]byte, error), every time.Duration) func(ctx context.Context, publish func(any)) {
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

A source only reads. `Source` takes the function that runs programs as its first argument: the extension passes
`deck.RunProgram` (it runs a program without a shell; what the program printed on standard error goes into the
error), and a test passes a stand-in that answers as `gh` would. Name programs by their full path: the
Stream Deck app starts deckd with a short PATH, not your shell's. `deck.Program("gh")` finds one in
`/opt/homebrew/bin`, `/usr/local/bin`, `/usr/bin` or `/bin`.

### 2. A home key

A tile returns the keys for its places in the grid (`n` of them; a name repeated in the grid gets more places).

```go
func Tile(s deck.State, n int) []deck.Key {
	k := deck.Key{Face: deck.Face{Icon: "github-logo", Words: "GITHUB", State: "NOT READ YET", Mark: deck.MarkPage},
		Tap: deck.GoTo("unread", ""), ID: "unread"}
	if u, ok := s.Data["unread"].(Unread); ok {
		k.Face.State = "ALL READ"
		if u.Count > 0 {
			k.Face.State, k.Face.Lane = strconv.Itoa(u.Count)+" UNREAD", deck.Turn
		}
	}
	return []deck.Key{k}
}
```

What a key shows (`deck.Face`):

| Field | What it is |
| --- | --- |
| `Kind` | `Tile` (the default: an icon or a picture, words and a bottom line, a button), `Count` (a number set large, with what it counts as the bottom line), `Label` (words on black with no box: information, not a button) or `Picture` (a picture across the whole key, and nothing else) |
| `Words` | the key's words, at most two lines; deckd picks the size and never cuts a word, so shorten text you do not control (a volume or branch name) |
| `State` | the bottom line |
| `Icon` | an icon's name; `deck.Icons()` lists the 58 there are, so check before you plan a key around one |
| `Image` | a picture where the icon would go (or across a `Picture` key): a file, an https address or a `data:` picture; an animated GIF plays at its own speed |
| `Frames`, `Fps` | an animation made in code: pictures shown in turn, `Fps` a second (1 to 60, 10 when 0). deckd plays it, and sends a key to the device only when its frame changes |
| `Lane` | the key's colour, which always means a state (below) |
| `Mark` | `MarkPage` (a chevron: opens a page of keys) or `MarkOut` (an arrow: opens something on the Mac) |
| `Dim` | seen, or not for now: drawn at about half brightness |
| `Spin` | the icon turns once a second, at the settings' `frameRate`: something is running |

The lanes:

| Lane | Looks | Means |
| --- | --- | --- |
| `Turn` | amber fill | your move: something waits on you |
| `Decide` | amber fill, as `Turn` | a decision waits on you (a question, a permission prompt) |
| `Work` | blue words | busy |
| `Stall` | red fill | stuck or failed, and a press fixes it |
| `OK` | green words | done, or passed |
| `Quiet` | grey (also an empty lane) | nothing to do |
| `Warn` | amber words, no fill | nothing to press, but close to a limit (a low battery) |
| `Notice` | red words, no fill | nothing to press, but worth knowing |

The icons are Phosphor Icons, bold weight, in `internal/render/icons`. To add one, copy its `-bold.svg` file from
`@phosphor-icons/core` there without the `-bold` suffix, in a pull request to deckd. A name that is not there draws
nothing, and `deck.Problems` reports it (see Testing).

A key's `ID` says what it is about. When the key in a place gets another ID, deckd ignores taps on it for 400 ms and
holds for 1.5 s, so a press meant for the key before it never lands on the new one.

A key reads `deck.State`: the time, the page on show (`Page`, `ID`), the chats (name, state, lane, since, folder,
repository), the pull requests (repository, number, title, link, open, checks, review, ready) and what each source
published (`Data`). Its lists and map are new for each call; the values in `Data` are shared with every key, so
read them and leave them as they are.

### 3. A page

A page returns its title, a line under the title, and its keys. It gets the same `State` as a tile, with `Page` and
`ID` naming it. deckd puts BACK and the title first and adds NEXT when the keys do not fit on one page. A key opens it
with `Tap: deck.GoTo("unread", "")`. The second argument reaches the page as `s.ID`, for a page that shows one item
of many (one pull request, say); leave it empty for a page with one view.

```go
func Page(s deck.State) (title, state string, keys []deck.Key) {
	open := deck.Key{Face: deck.Face{Icon: "github-logo", Words: "OPEN ON GITHUB", Mark: deck.MarkOut},
		Tap: deck.Open("https://github.com/notifications", "github notifications"), ID: "unread:open"}
	clear := deck.Key{Face: deck.Face{Icon: "check-circle", Words: "MARK ALL READ", State: "HOLD 1 SECOND"},
		Hold: deck.Run("unread:clear", "", "", "mark GitHub notifications read"), ID: "unread:clear"}
	return "GITHUB", "NOTIFICATIONS", []deck.Key{open, clear}
}
```

### 4. An action

A key's `Tap` and `Hold` are actions. Three are deckd's own:

| Made by | Does |
| --- | --- |
| `deck.Open(link, label)` | opens an https link in the browser from your settings, in its tab if one is open |
| `deck.Copy(text, label)` | puts the text on the clipboard |
| `deck.GoTo(page, id)` | opens a page: one you registered, or one of deckd's own (`home`, `more`) |

Anything else is a kind of your own, registered with an **effect**, and named by `deck.Run(kind, id, text, label)`,
whose `id` and `text` your action reads:

| Effect | For | Runs from |
| --- | --- | --- |
| `deck.Go` | bringing something forward, copying | a tap or a hold |
| `deck.Do` | anything that changes something | a completed hold only |

```go
func Clear(ctx context.Context, env deck.Env, a deck.Action) deck.Outcome {
	if env.DryRun {
		return deck.Outcome{OK: true, Word: "DRY RUN"}
	}
	if _, err := env.Run(ctx, gh, "api", "-X", "PUT", "notifications"); err != nil {
		return deck.Outcome{Word: "FAILED"}
	}
	return deck.Outcome{OK: true, Word: "ALL READ"}
}
```

- The kind is any name not taken, such as `unread:clear`. A kind nobody registered answers UNKNOWN.
- A key's hold takes `HoldFor`, one second unless you set it. Put it in the key's bottom line (HOLD 1 SECOND), as
  deckd's own keys do: it is how a reader knows a tap is not enough.
- `Word` replaces the key's words for 3 seconds after the action: a word or two in capitals, such as ALL READ.
  `Lines` shows a few lines on the key for a moment instead.
- Run programs through `env.Run`, so tests and `deckd preview` can stand in for them, and honour `env.DryRun`.
- A key with no hold, where a hold is what you would try, can set `NoHold` (`deck.Refusal{Word: "CAN'T CLEAR",
  Why: "OFFLINE"}`): a press held past a tap shows why and does nothing, where it would otherwise fire the tap.

What deckd does around every action, whatever the action says:

- A `Do` action from a tap is refused with HOLD IT.
- A receipt is written to `~/.deckd/receipts.jsonl` before the action runs, and again after with the result. If the
  first receipt cannot be written, the action does not run.
- An action that panics reports FAILED; a tile that panics shows TILE FAILED in red in its own place. The deck goes on.
- The first press after the Mac was locked or idle for 10 minutes only wakes the deck.
- A hold on an action already running shows that it is running and does nothing.

## Testing an extension

`examples/unread/unread_test.go` is a pattern to copy, and it uses only package `deck`:

- **The source**, with a stand-in for `deck.RunProgram` that answers as the program would, publishing into a channel.
- **The keys**: call your tile and page with a `deck.State` holding your source's value in `Data`, and check what
  they return.
- **Every key draws**: `deck.Problems(key)` names anything that would not fit or could not be drawn, such as words
  too long for the key or an icon that does not exist. Check the words your actions leave on keys too.
- **The action**, pressed the way deckd presses it: `deck.Press(ctx, key, held, env, receipts)` runs the key's tap,
  or its hold when `held` is true, through deckd's rules, with a `deck.Env` whose `Run` records what it was asked to
  run. Check that a tap on an action that changes something is refused (HOLD IT), that a dry run runs nothing, and
  that a real hold runs the command you expect; set `env.DryRun` for each case. To check the tap, press a key with
  the action on its tap: `deck.Press(ctx, deck.Key{Tap: clear.Hold}, false, env, receipts)` answers HOLD IT. Open, Copy and GoTo answer OK without
  running: what they do is in the key.

deckd's own tests check that its rules hold for every key; `deck.Press` checks that your keys ask for the right ones.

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
Vivaldi, Chromium and Safari are built in (`internal/apps/browser.go` has their scripts). Another browser is two
scripts, registered from `init` like the rest:

```go
deck.RegisterBrowser("Some Browser", listScript, focusScript)
```

- The first prints one record per tab, records split by character 30 and fields by character 31: window id, tab id,
  `true` for the tab in front of its window, `true` when pinned, URL, title. It prints `NOTRUNNING` when the browser
  is not open.
- The second runs with two arguments, a window id and a tab id (always arguments, never pasted into the script text),
  brings that tab forward and prints `ok`.

The `browser` setting names the browser the deck reads tabs from and opens links in.

## Reaching the network

Only `app` (the program), `internal/device`, `internal/preview` and `internal/bridge` may import Go's network packages,
and `app/boundary_test.go` fails the build if any other package does, even through what it imports. An extension
reaches the network through a program you already trust (`gh`, `curl`, `aws`), run with `deck.RunProgram` or an
action's `env.Run`, the way the example uses `gh`.

## Trying it

- `cd examples/unread && go test ./...` runs the example's test; `go build -o bin/mydeck ./cmd/mydeck` there builds a
  deckd with it in. The commands below work the same with deckd itself.
- `bin/mydeck preview` shows the live deck in a browser page on this Mac. A click is a tap and pressing and holding is a
  hold; every action there is a dry run unless you start it with `-live`.
- `bin/mydeck frame -view unread -out unread.png` draws one page to a picture.
- `bin/mydeck doctor` lists the tiles and actions it knows and any setting it could not use.

See [ARCHITECTURE.md](ARCHITECTURE.md) for how a change on your Mac reaches a key, and a press reaches an action.
