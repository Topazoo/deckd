# deckd for Python

Write a Stream Deck key as a Python class. Give it a value to display and a method to run on a press.
A page groups keys into a 5 × 3 layout. For drawings that cross key boundaries, use the
[Easel client](#draw-custom-easel-boards).

[First page](#a-page) · [Layouts](#a-layout) · [Gauges](#gauges) · [Calls](#yield-a-page-to-meetings) · [Testing](#testing-your-extension)

## Start with a working timer

Use Python 3.9+ and [deckd 0.3.0 or later](../../README.md#install) on macOS. The SDK uses the Python standard library.
With the [Mac installer](../../README.md#mac-installer), follow its Terminal setup and download the
[tour examples](../../examples/tour/README.md). Run `python3 timer.py` in the extracted folder.
That bundle keeps `deckd.py` next to the scripts. For the testing helper and full SDK examples,
use the matching source checkout or Homebrew SDK.

With Homebrew, find the SDK and run the tour timer once from Terminal.

```sh
share="$(brew --prefix topazoo/deckd/deckd)/share/deckd"
python3 "$share/examples/tour/timer.py"
```

A direct invocation prints the settings for that script and exits. **deckd starts the extension** when it reads
your settings. Merge the printed entry into `extensions` in `~/.config/deckd/config.json`.
Replace the sample path below with the full path printed above.

```json
{
  "extensions": {
    "timer": {"command": ["python3", "/path/to/share/deckd/examples/tour/timer.py"]}
  }
}
```

- In Console, replace `"consolefun"` with `"timer:open"` in `grid` or `layouts.home`. You can use any one cell.
- On the classic Home without a custom grid, add `"place": {"timer:open": "blank"}` to use the first empty spot.

Save and run `deckd doctor` to check registration. Open **Focus**, select **25** and tap **Start**.
Hold **Reset** to restore the preset. For a browser test, `deckd preview -live-extensions` runs your extension
handlers for real. Plain `deckd preview` dry-runs presses. Both start the configured extension processes.

In a source checkout, set `share="$PWD"` at the repository root. For your own scripts, copy the two
SDK files into a project directory so Homebrew upgrades leave your edits alone.

```sh
mkdir -p ~/deck
cp "$share/sdk/python/deckd.py" "$share/sdk/python/deckd_testing.py" ~/deck/
cd ~/deck
python3 -c 'import deckd; print(deckd.SDK_VERSION)'
```

Keep the SDK in sync with `deckd --version` when upgrading. Use the interpreter path from `command -v python3`
in your config if your code needs a virtual environment. [Settings](../../docs/settings.md) take precedence over
layouts in code.

## A key

Save this as `hello.py` beside `deckd.py`. Run `python3 hello.py` for its configuration, then place
`hello:hello` on Home. The first name identifies the extension, the second names the tile.

```python
import deckd

@deckd.tile                              # on home, where the grid names it "hello:hello"
class Hello(deckd.Key):
    title = "HELLO"
    icon = "sparkle"
    link = "https://example.com"         # a tap opens it

    def subtitle(self, deck):            # worked out each time the deck draws the key
        return f"{len(deck.waiting_chats)} CHATS WAIT"

deckd.run()
```

![The Hello key reports how many chats are waiting](../../docs/media/sdk-key.png)

`@deckd.tile` converts `FocusTimer` to `focus-timer`. Override that with `name="timer"`.
On the classic layout, `more=True` also lists the key under More and `replaces=deckd.Plans` requests the Plans slot.

## A page

Save this as `counter.py` and place `counter:count` on Home. Tap the number to open the page,
tap **Add One**, then go back. The number on Home changes. A one-second hold resets it.

```python
import deckd

count = 0

@deckd.page(on_call="yield")
class Counter(deckd.Page):               # BACK and the title come first, then these keys, in order
    title = "COUNTER"

    def subtitle(self, deck):
        return f"{len(deck.waiting_chats)} CHATS WAIT"

    class AddOne(deckd.Key):
        title = "ADD ONE"
        icon = "plus-circle"
        def on_press(self):              # a tap
            global count
            count += 1
            return "ADDED"               # a word the key shows for a moment

    class Reset(deckd.Key):
        title = "RESET"
        icon = "clock-counter-clockwise"
        def on_hold(self):               # a one-second hold: the key says HOLD 1 SECOND itself
            global count
            count = 0

@deckd.tile
class Count(deckd.Key):
    style = "number"
    subtitle = "COUNTED"
    opens = Counter                      # a tap opens the page
    def title(self):
        return str(count)

deckd.run()
```

![Counter shows waiting chats, Add One and Reset](../../docs/media/sdk-page.png)

Pages start with Back and the title. Extra keys spill onto the next page. Use `stay = True` to disable
the idle return to Home. For dynamic rows, return a list of `deckd.Key(...)` objects from `keys(self, deck)`.
Give each item an `id` that stays with the item as it moves. To open a specific record, use
`opens = Report(suite="api")` and read `self.suite` on the registered `Report` page.

## A layout

Replace `counter.py` with this example to put Reset on the bottom right. Each list represents a physical row.
Swapping `AddOne` and `Reset` moves their handlers too, just like Start and Reset in the [tour timer](../../examples/tour/timer.py).

```python
import deckd

count = 0

@deckd.page(on_call="yield")
class Counter(deckd.Page):
    title = "COUNTER"

    class AddOne(deckd.Key):
        title = "ADD ONE"
        icon = "plus-circle"
        def on_press(self):
            global count
            count += 1
            return "ADDED"

    class Reset(deckd.Key):
        title = "RESET"
        icon = "clock-counter-clockwise"
        def on_hold(self):
            global count
            count = 0

    layout = [                           # as the deck shows it: three rows of five
        [deckd.Back, deckd.Title, AddOne, None, None],
        [None,       None,        None,   None, None],
        [None,       None,        None,   None, Reset],  # RESET in the bottom right
    ]

@deckd.tile
class Count(deckd.Key):
    style = "number"
    subtitle = "COUNTED"
    opens = Counter
    def title(self):
        return str(count)

deckd.home([                             # home, in code
    [deckd.Chats, deckd.Chats,    deckd.Chats, deckd.AllChats, deckd.NewChat],
    [deckd.AWS,   deckd.Commands, Count,       deckd.PRs,      deckd.Usage],
    [deckd.Slack, deckd.Browsers, deckd.Mic,   deckd.Camera,   deckd.More],
])

deckd.run()
```

![Counter with Reset in the bottom-right corner](../../docs/media/sdk-layout.png)

On a page, `None` fills spaces with unplaced keys in order. `deckd.Blank` reserves an empty cell.
On Home, `None` leaves a cell empty. Use built-in names such as `deckd.Mic`, your own tile classes,
or `deckd.Named("timer:open")` for another extension's tile. Omit `deckd.home(...)` to keep your existing Home.

## Gauges

Use a fraction between 0 and 1 for `progress`. The same value can fill a meter, a dial or a ring around a button.
Use `deckd.LOADING` while the total is unknown. This example uses fixed readings so you can see each style.

```python
import deckd

build = {"done": 42, "total": 100}

@deckd.page(on_call="yield")
class Gauges(deckd.Page):
    title = "GAUGES"

    class Build(deckd.Key):
        style = "meter"                  # the title, the percent set large, a bar and the bottom line
        title = "BUILD"

        def progress(self):              # worked out each time the deck draws the key: 0 to 1
            return build["done"] / build["total"]

        def subtitle(self):
            return f"{build['done']} OF {build['total']}"

    class Disk(deckd.Key):
        style = "dial"
        title = "DISK"
        progress = 0.86
        warn_at, alert_at = 0.8, 0.95    # amber from 80%, red from 95%

    class Upload(deckd.Key):
        title = "UPLOAD"
        icon = "cloud"
        progress = deckd.LOADING         # on a button, a ring round its edge: how far is not known yet

    class Equalizer(deckd.Key):
        style = "levels"
        segments = True                  # each bar stacked of blocks, as an LED meter's
        colors = deckd.SPECTRUM          # green at the bottom to red at the top
        levels = [0.35, 0.6, 0.8, 0.55, 0.9, 0.7, 0.45, 0.3, 0.5, 0.65, 0.4, 0.25]

    layout = [                           # named over nine keys, the equalizer stands across them
        [deckd.Back, deckd.Title, Equalizer, Equalizer, Equalizer],
        [Build,      Disk,        Equalizer, Equalizer, Equalizer],
        [Upload,     None,        Equalizer, Equalizer, Equalizer],
    ]

@deckd.tile
class Open(deckd.Key):
    title = "GAUGES"
    icon = "list-checks"
    opens = Gauges

deckd.run()
```

![Build progress, disk dial, upload indicator and a meter spanning nine keys](../../docs/media/sdk-gauges.png)

To feed a dial from your app, replace the fixed `progress` with a method like `Build.progress` above.
Update the stored values when measurements arrive and call `deckd.refresh()` from your worker.
deckd animates between readings at up to **60 FPS by default**. The `frameRate` setting controls rendering.
Your data source can update much less often.

Repeat the same `levels` or `picture` key across a rectangle to create one display.
The [25-band meter](../../examples/tour/spectrum.py) samples a simulated signal 20 times per second,
uses both bottom rows and stops its worker when the page disappears.

## What a key has

Appearance fields can be constants or synchronous methods taking `self` and optionally `deck`.
Return several changes together from `look()` as a dictionary. Prefix your own private helpers with `_`.

| Field | Behavior |
| --- | --- |
| `title`, `subtitle`, `icon` | Main text, second line and a name in `deckd.ICONS` or your local icons directory |
| `style` | `button`, `number`, `note`, `logo`, `picture`, `meter`, `dial` or `levels` |
| `status` | `idle`, `your-turn`, `decide`, `busy`, `stuck`, `done`, `alert` or `warning` |
| `dim`, `spin` | Dim the tile or rotate its icon |
| `progress`, `reading`, `bars` | Normalized progress, custom reading or up to two meter rows such as `deckd.Bar("Tests", 0.7)` |
| `colors`, `warn_at`, `alert_at` | Hex gradient with optional amber and red thresholds |
| `levels`, `segments`, `peaks` | Values from 0 to 1, optional LED blocks and peak markers |
| `image`, `animation`, `answer` | A picture, a sequence such as `deckd.Animation(frames, fps=12)` or artwork for a successful press |
| `refresh` | Request a redraw after this many seconds for a clock or other changing value |

Choose one tap action per key. `opens` navigates to a page, `link` opens an HTTPS URL, `copy` sets the clipboard,
`chat` focuses a chat and `on_press` runs code. `on_hold` takes one second by default, configurable up to five
with `hold_for`. Adding `on_double_tap` delays a single tap briefly. A handler can return a short word for feedback.

For artwork, pass a file path, PNG bytes, SVG text or a Pillow image. `deckd.png(width, height, pixels)` accepts
RGBA pixels. Draw at `deckd.KEY` (144 px), `deckd.ICON` (58 px), `deckd.ICON_WITH_LINE` (46 px) or
`deckd.block(width_in_keys, height_in_keys)` for the full rectangle including gaps.

## What a key reads

The optional `deck` argument supplies the latest snapshot. The call microphone and the Mac input are separate.

```python
import deckd

@deckd.tile
class Meeting(deckd.Key):
    icon = "users"

    def title(self, deck):
        return "MUTED" if deck.call.mic == "off" else "IN A CALL" if deck.call.in_call else "NO CALL"

    def subtitle(self, deck):
        return "RECORDING" if deck.granola.recording else ""

deckd.run()
```

The center key shows Meet's mute state. This example labels Granola audio activity as RECORDING.
That signal only means Granola is using the input. It does not verify that a recording was saved.
The system field `deck.mac.mic_muted` reports a known zero input level. A separate hardware switch
may mute a microphone even with positive gain.

![Home in a Meet call with the mic off and Granola recording: the example's key says MUTED and RECORDING](../../docs/media/sdk-reads.png)

| `deck.` | |
| --- | --- |
| `chats`, `waiting_chats` | the Claude Code chats, and those that wait on you: `id`, `name`, `state`, `lane`, `waiting`, `since`, `folder`, `repo` |
| `pull_requests` | `repo`, `number`, `title`, `link`, `open`, `checks`, `review`, `ready` |
| `commands` | the commands chats offered you, newest chat first: `id`, `chat` (its id), `kind`, `verb`, `text`, `ready` (a hold on deckd's key would run it now) and `why` (what stops it) |
| `usage` | Claude's use in percent: `five_hour` and `week` (`None` when not known), `five_hour_resets`, `week_resets` |
| `aws` | `signed_in`, `until`, `unsure` |
| `call` | `app`, `in_call`, `link`, `mic`, `camera`, `hand`, `sharing`, `can_leave`, `since`, `problem` |
| `granola` | `installed`, `can_tell`, `recording`, `since` |
| `slack` | `running`, `badge` |
| `badges` | the Dock badges of the apps the deck has keys for, by the app's name: `running`, `label`, `count` |
| `tabs` | `browser`, `id`, `title`, `link`, `front`, `pinned` |
| `meetings` | the next day's meetings: `title`, `start`, `end`, `link` |
| `mac` | `mic_known`, `mic_muted`, `awake_until` |
| `page` | the page on show |

Times are `datetime`s, or `None`. [The protocol](../../docs/protocol.md#state) says what each value means.

## When keys are drawn

deckd refreshes open pages and tiles on state changes, after presses and when you request a refresh.
Use `@deckd.on_start` to read `deckd.settings`. Put slow work in a worker or `@deckd.every(60)`,
which runs immediately and then every 60 seconds. The minimum interval for `every` is one second.
Start hooks, scheduled work and press handlers support `async def` and share one event loop.
Keep rendering methods synchronous and quick. During a hosted run, exceptions and `print()` output
go to `~/.deckd/deckd.log`.

## Yield a page to meetings

`@deckd.page(on_call="yield")` lets deckd switch to call controls before your script sends its first frame.
A suspended page keeps its instance and declared keys. The SDK stops page refreshes. Pause your own
background work in the lifecycle callbacks, as in [spectrum.py](../../examples/tour/spectrum.py).

| Callback | When to use it |
| --- | --- |
| `on_show` | Set up an instance the first time it opens |
| `on_suspend` | Stop polling while a call owns the keys |
| `on_resume` | Restart polling when the user returns to this page |
| `on_hide` | Release resources when the page closes, even if previously suspended |

These optional methods can be asynchronous and accept arguments named `deck` and `reason`.
Returning to the same page resumes it. Ending a call alone does not reopen it. Another page can replace it.

## Draw custom Easel boards

The [queue example](examples/easel_queue.py) draws a simulated burst with a tappable comparison.
Render it without a device, account or live service.

```sh
export DECKD_BIN="$(command -v deckd)"
python3 "$share/sdk/python/examples/easel_queue.py" --render queue.png
```

Hosted extensions receive `DECKD_BIN` automatically. For standalone scripts the SDK uses an explicit
`deckd.Easel(executable="/path/to/deckd")` first, then `DECKD_BIN`, then `~/.deckd/bin/deckd`.
Use the export above for Homebrew. This standalone example builds the graph from individual strokes
and binds a live label to the lower-right key. Save it as `burst.py` beside `deckd.py`.

```python
from pathlib import Path
import deckd

shape = (deckd.sketch()
    .path([2, 31, 11, 25, 20, 28, 30, 6], "#48E5FF", 2)
    .curve(30, 6, 42, 8, 47, 32, 76, 32, "mint", 2)
    .dot(30, 6, 1, "amber")
    .text(30, 14, "Peak")
    .arc(90, 30, 8, 130, 280, "amber", 2)
    .value(90, 30, "left")
    .hotspot(1, 0, {"id": "peak", "label": "Peak", "detail": "Demo arrivals exceeded capacity."})
    .hotspot(4, 1, {"id": "left", "label": "Pending", "value": "360"}))

board: deckd.Board = {
    "id": "burst", "title": "Demo burst",
    "purpose": "What caused the backlog and how much remains?",
    **shape.build(),
}
Path("burst.png").write_bytes(deckd.easel.render(board))
```

The canvas spans x = 0–99 and y = 0–39. Each 20 × 20 region corresponds to a key. Hotspots use key columns
0–4 and rows 0–1. A tap opens the node detail, chart or `child` panel. It only navigates. Use stable node IDs to
bind labels with `value(x, y, node_id)` or change a node with a patch.

| Geometry | Builder methods |
| --- | --- |
| Lines and outlines | `line`, `arrow`, `rect`, `circle`, `path`, `curve`, `arc` accept an optional color and a stroke width of 1–6 native pixels |
| Filled shapes | `box`, `dot`, `polygon` |
| Labels and symbols | `text`, `value`, `badge`, `glyph`, `station` |
| Custom marks | `mark(op, points, color, text, width)` appends a raw operation. Use named colors or `#RRGGBB` |

Paths and polygons use a flat sequence of x,y pairs. A cubic curve takes the start, two control points and the end.
An arc takes its center, radius, start angle and sweep, clockwise in degrees from three o'clock. `build()` returns
a standalone snapshot. The full [Easel data model](../../docs/easel.md) also works as plain dictionaries, including
all built-in layouts, child panels, edges, route highlights, timestamped samples and approved metric descriptors.

### Publish and revise

Enable Easel with `"easel": true` in settings or use the [Console preset](../../docs/console.md).
Run `deckd easel status` after reopening the Stream Deck app. The [chat setup](../../docs/easel.md#local-client-configuration)
is separate. Append the following to `burst.py` only when you want to send the drawing to the deck.

```python
client = deckd.easel
status = client.status(board["id"])
if status["ready"] and status.get("disposition") != "dismissed":
    result = client.draw(board)
    if result.get("revision") and result.get("disposition") != "dismissed":
        # Simulate the next reading. Keep the existing drawing and navigation.
        result = client.patch(board["id"], {
            "revision": result["revision"], "path": ["left"], "value": "240",
        })
    print(result.get("disposition"), result["visible"])
```

| Method | Result |
| --- | --- |
| `status()` or `status(id)` | Readiness and optional board disposition, revision, cursor and selection |
| `draw(board)` | Publish or redraw the same board. Include a stable question in `purpose` for automatic display |
| `patch(id, patch)` | Change one node using its ID path, or set `trace` alone at a panel path. The root path is `[]` |
| `follow(id, after, seconds=8)` | Wait once for navigation after the last cursor for 1–15 seconds. Inspect `changed` and `selection` |
| `clear(id)` | Remove one board |
| `render(board)` | Return PNG bytes without publishing or querying services |

Only `visible=True` indicates that a board is on screen. `waiting_for_home` can open automatically later.
`library_only` includes drawings collected during a meeting. Avoid retries that could reopen dismissed work.
Use `deckd.EaselError.response` for a structured rejection when available. After a conflicting patch, check
`status(id)` and reconcile the revision.

A tap only navigates. Send a safe aggregate or a [timestamped sample](../../docs/easel.md#measured-values).
Keep tokens, personal data and raw logs off the keys. CloudWatch subscriptions require a separate hold on
the device. Each extension gets its own scope. Omit `source` and give standalone boards distinct IDs.
Call the client outside rendering methods. From async code use `asyncio.to_thread`.

## Testing your extension

Run this from the directory containing the `counter.py` from [A page](#a-page) and both SDK files.
The harness drives your real callbacks without a Stream Deck.

```python
import deckd_testing

ext = deckd_testing.load("counter.py")
page = ext.page("counter")
assert ext.press(page.key("ADD ONE")) == "ADDED"
assert ext.tile("count").title == "1"
ext.suspend("counter")
page = ext.resume("counter")
ext.press(page.key("RESET"), hold=True)
assert ext.tile("count").title == "0"
ext.close("counter")
```

Pass synthetic [state](../../docs/protocol.md#state) as `deck=` to `tile` or `page`.
`ext.tick()` runs your scheduled jobs once. Mock live Easel calls in extension tests.

## Examples

- [Tour widgets](../../examples/tour/README.md) with the timer, ten-key meter, TypeScript test dashboard and Ruby UTC clock
- [Counter](examples/counter.py) with a starting value in settings
- [Focus timer](examples/focus.py) with a custom animation
- [Equalizer](examples/equalizer.py) with a pause button
- [Queue sketch](examples/easel_queue.py) with a chart behind a tap and a live value

In a source checkout, run `python3 -m unittest test_deckd` from `sdk/python`.
