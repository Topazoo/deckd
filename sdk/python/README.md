# deckd for Python

Write Stream Deck keys for [deckd](../../README.md) in Python. A key is a class: what it shows are its attributes,
and what a press does are its methods. A page is a class that holds its keys. `deckd.py` is one file, for Python 3.9
or later (the one macOS has), with nothing else to install.

## A key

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

Put `deckd.py` next to your file (take it from the release your deckd is, as `deckd doctor`'s version line says: a
newer library may ask for what an older deckd does not have), then name your file in deckd's settings
(`~/.config/deckd/config.json`) and its key in the grid:

```json
{
  "extensions": {"hello": {"command": ["/usr/bin/python3", "~/deck/hello.py"]}},
  "grid": [
    ["chats", "chats", "chats", "allchats", "newchat"],
    ["aws", "commands", "hello:hello", "prs", "usage"],
    ["slack", "browser", "mic", "camera", "more"]
  ]
}
```

With those settings, the deck draws the HELLO key in the middle of home. The picture's other keys show a day with
the AWS, Slack and browser tools on; with them off, as in the settings above, those keys say AWS IS OFF, SLACK IS OFF
and BROWSER IS OFF, and a tap on one opens your settings ([settings.md](../../docs/settings.md)):

![Home with the example's HELLO key in the middle, saying how many chats wait on you](../../docs/media/sdk-key.png)

A change to the settings starts deckd again, with your file, and saving your file starts your extension again with
it. `deckd doctor` says whether it started and what it adds. One key needs no grid of your own:
`"place": {"hello:hello": "plans"}` in the settings puts it where PLANS is on the home deckd lays out (`"blank"`: the
first empty spot), and `@deckd.tile(replaces=deckd.Plans)` asks for that spot from your code.
A key that needs no spot on home can live on MORE: `@deckd.tile(more=True)` lists it there, after MORE's own keys.
Once `deckd.run()` runs, `print()` writes to deckd's log (`~/.deckd/deckd.log`).

## A page

```python
import deckd

count = 0

@deckd.page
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

A tap on the COUNTED key opens the page: BACK, COUNTER with its line, ADD ONE and RESET, and the rest empty.

![The example's COUNTER page: BACK, its title with how many chats wait, ADD ONE, and RESET on a hold](../../docs/media/sdk-page.png)

More keys than fit get NEXT. A page goes home a minute after the last press; `stay = True` on the page keeps it on
show until a press leaves it, for a dashboard or a timer. A page for one of many things is the page called with arguments: a key with
`opens = Week(city="north")` opens the Week page, whose methods read `self.city`. A page's `keys(self, deck)` method
may return keys made in code, `deckd.Key(title=..., on_press=...)`, after the ones declared inside it.

## A layout

A page's `layout` puts its keys where you want them, three rows of five as the deck shows them, and `deckd.home`
lays out home the same way. deckd's own keys are names, not strings.

```python
import deckd

count = 0

@deckd.page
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

![The COUNTER page laid out: BACK, the title and ADD ONE across the top, RESET on a hold in the bottom right](../../docs/media/sdk-layout.png)

On a page: its own `Key` classes, `deckd.Back`, `deckd.Title`, `deckd.Blank` for a key left empty, and `None` for a
spot its other keys fill in order. On home: `deckd.Chats`, `deckd.AllChats`, `deckd.NewChat`, `deckd.AWS`,
`deckd.Commands`, `deckd.Plans`, `deckd.PRs`, `deckd.Usage`, `deckd.Slack`, `deckd.Browsers`, `deckd.Mic`,
`deckd.Camera`, `deckd.More`, `deckd.Docs`, `deckd.Sites`, `deckd.Artifacts`, `deckd.Granola`, your tiles by their
classes, `deckd.Named("focus:timer")` for any other key in the grid, and `None` for a key left empty. A layout that
cannot be fails as your file loads. Underneath it is JSON, the same as the `layouts` in deckd's settings, and those
win: a screen laid out there is laid out so, whatever the code says.

## Gauges

A key can be a gauge drawn from any number your code keeps: a meter, a dial, a ring round a button, or vertical bars.
Give it `progress` from 0 to 1 (a share: 42% is 0.42, and a number well over 1 is refused as most likely a percent),
or `deckd.LOADING` while it cannot tell how far along it is, and deckd draws the rest.

```python
import deckd

build = {"done": 42, "total": 100}

@deckd.page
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

![The example's GAUGES page: BUILD at 42%, DISK amber past its warning level, UPLOAD loading, and an equalizer across nine keys](../../docs/media/sdk-gauges.png)

deckd eases a gauge from one value to the next, so one that changes in steps still moves smoothly: call
`deckd.refresh()` from your own thread when the numbers change, or give the key `refresh = 1`. A meter's `reading`
takes the percent's place ("1.2 GB"), and `bars = [deckd.Bar("TESTS", 0.7), deckd.Bar("LINT", 1.0, status="done")]`
gives it two rows instead. A `levels` key's `levels` are its bars from left to right; with `peaks = True` deckd keeps
a cap at each bar's recent highest and lets it fall. Name a `levels` key over a rectangle of a layout, on a page or on
home, and its bars stand across those keys. `colors` gives a gauge colours of its own, from empty to full, which deckd
blends; `warn_at` and `alert_at` win over them.

## What a key has

Each is a value, or a method (taking `self`, and `deck` when it reads what deckd sees) that works the value out.

| | |
| --- | --- |
| `title`, `subtitle` | its words (two lines at most; deckd picks the size and never cuts a word) and its bottom line |
| `id` | what the key is about, unique on its page: a tile's is its name, and a page key's is made from its title when not given (`MERGE #12` is `merge-12`). Give `id` to a key whose words change but whose subject does not, or the other way round: deckd ignores taps on a place for a moment when its key's id changes, so a press meant for one key never runs another's |
| `icon` | one of deckd's icons by name, such as `plus-circle` (the files in `internal/render/icons`) |
| `image` | a picture where the icon would go: a path (one that is not full, or `~/`, is next to your script), a `pathlib.Path`, an https address, SVG markup, PNG bytes or a Pillow image. An animated GIF plays at its own speed, and so does an animated Pillow image, sent as a GIF (256 colours; `deckd.Animation` keeps them all) |
| `animation` | `deckd.Animation(frames, fps=12)`: pictures shown in turn, which deckd plays, so they are smooth however slow Python is |
| `answer` | what a press that worked shows where the icon was, in place of deckd's check, with `on_press`'s word under it: a picture, or a `deckd.Animation` deckd plays from its first frame |
| `style` | `"button"` (the default), `"number"` (title set large), `"note"` (information, no box), `"picture"` (an image or animation across the whole key), `"meter"`, `"dial"` or `"levels"` (gauges: see [Gauges](#gauges)); `"logo"` (the picture or icon large, about 96 px, the title as one line under it) |
| `status` | the key's colour, which means a state: `"idle"` (the default), `"your-turn"`, `"decide"`, `"busy"`, `"stuck"`, `"done"`, `"alert"`, `"warning"` |
| `dim`, `spin` | drawn at half brightness; its icon turning, for something running |
| `progress` | a gauge, from 0 to 1, or `deckd.LOADING`: a `"meter"` or `"dial"` fills to it, a `"button"` draws it round its edge |
| `reading`, `bars` | a meter's words in place of the percent (`"1.2 GB"`); its rows in place of its reading and bar, two at most: `[deckd.Bar("TESTS", 0.7)]` |
| `warn_at`, `alert_at` | the gauge turns amber, then red, at or above these (0 to 1) |
| `colors` | the gauge's own colours, `"#rrggbb"`, empty to full (bottom to top on levels), blended; `deckd.SPECTRUM` runs green to red |
| `levels`, `segments`, `peaks` | a `"levels"` key's bars from 0 to 1, left to right; drawn as blocks, as an LED meter's; with a cap at each bar's recent highest |
| `opens` | a tap opens one of your pages |
| `link`, `copy` | a tap opens an https address, or puts text on the clipboard |
| `chat` | a tap brings a chat's Terminal tab forward: a chat from `deck.chats`, or its `id` |
| `on_press` | a tap runs it; it may return a word for the key, shown unless the press changed the key itself (then the change is the answer). It may be `async def`: deckd waits for it |
| `on_hold` | a one-second hold runs it: for anything that changes something. deckd refuses it on a tap, whatever your code says. It may be `async def` too |
| `on_double_tap` | two taps in a row run it, in place of `on_press` twice; it may return a word. deckd waits a moment after a tap on a key with one, so its `on_press` runs that much later |
| `hold_for` | how long the hold takes, in seconds: 1 when not given, 5 at most |
| `refresh` | draw the key again every so many seconds, for a key that shows time passing |
| `look` | a method returning a dict of the above, for ones that change together (a timer's title, picture and colour) |

A key's looks (`title`, `subtitle`, `icon` and the rest) are read on every draw, so they cannot be `async def`: one
that is fails as the class is defined. Do slow work in `on_press`, `deckd.on_start` or `deckd.every`, keep the result,
and return it from the look. A look given to `deckd.Key(...)` may be a function too (`title=lambda deck:
f"{len(deck.chats)} CHATS"`), and a handler that takes `deck` gets it, as looks do. Your own attributes and methods on
a key start with an underscore (`_fetch`); a name the key does not have fails as the class is defined, naming the
nearest one it does. `deckd.ICONS` lists deckd's icons; a name not there is drawn when it is one of yours in
`~/.config/deckd/icons`, and logged once with the nearest of deckd's. A chat's `status` is in the names keys take
(`chat.status == "your-turn"`); `lane` keeps the protocol's.

A tap does one thing: `opens`, `link`, `copy`, `chat` or `on_press`. A name that is not in the table fails as the class is
defined, naming the ones that are. `deckd.png(width, height, pixels)` makes PNG bytes from RGBA pixels, enough to
draw a picture in plain Python.

Draw pictures at deckd's sizes: `deckd.KEY` (144) square for a whole key, `deckd.ICON` (58) for a button's picture, or
`deckd.ICON_WITH_LINE` (46) when it has a bottom line, and `deckd.block(wide, tall)` for one across several keys and
the gaps between them, (468, 468) for 3 x 3. A Stream Deck MK.2 shows a key at half those sizes, so keep lines at
least 2 px wide. Pillow is not part of the Python macOS ships at `/usr/bin/python3`: to draw with it, name a Python
that has it in your extension's command.

## What a key reads

`deck`, which a key's methods get, holds what deckd sees: the same values deckd's own keys are drawn from.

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

In a Meet call with the mic off and Granola recording, with the key in the middle of home:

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

Every key is drawn again when deckd's state changes, after any press, every `refresh` seconds for a key that has it,
and when you call `deckd.refresh()` from a thread of your own; only keys that changed go to deckd.
`@deckd.on_start` runs a function once `deckd.settings` holds your settings, before the first keys. `@deckd.every(60)`
runs a function on a thread of its own every 60 seconds from then on, then draws the keys again: the place to fetch
data from elsewhere. `on_start`, `every` and handlers may be `async def`; they share one event loop, so a client made
in `on_start` still works in a press. In `deckd
preview` a press runs none of your code (the key says DRY RUN), unless it was started with `-live` or
`-live-extensions`. A key whose code raises shows TILE FAILED (a page, PAGE FAILED), and the traceback goes to deckd's
log.

## Yield a page to meetings

Declare call behavior at registration. This lets deckd protect the controls before the first update arrives from
your script. A suspended page keeps its Python object and its declared keys. Drawing and refresh timers stop for
that page. After the call, returning to the same page resumes it. Opening another page of the extension can close it
instead. A call ending on its own never requests a page switch.

```python
import deckd

@deckd.page(on_call="yield")
class Backlog(deckd.Page):
    title = "Queue"

    def on_show(self):
        self._visits = 1

    def on_suspend(self, reason):
        # Stop a subscription here if it is only useful while visible.
        self._paused = reason

    def on_resume(self):
        self._visits += 1

    def on_hide(self):
        self._visits = 0

    def keys(self, deck):
        return [deckd.Key(title="Visits", subtitle=str(self._visits), style="note")]

@deckd.tile
class Queue(deckd.Key):
    title = "Queue"
    opens = Backlog

deckd.run()
```

Callbacks are optional and may be `async def`. Name an argument `deck` for the latest state or `reason` for the
host's reason, such as `"call"`. Keep handlers short. A page refresh does not run `on_show` again. The existing
`stay` flag governs the idle timeout independently of `on_call`. The host handles transitions and cancels stale
presses. The SDK rejects initialization with an explanation if a requested policy or suspend/resume hook needs a
newer host. Existing pages still work on hosts without these features.

## Draw custom Easel boards

An Easel board can combine custom vector art, live values and tap targets across the ten drawing keys.
[The queue demo](examples/easel_queue.py) plots a simulated burst, opens a comparison on tap and revises a label
without moving the reader. Run `python3 examples/easel_queue.py` to inspect its JSON. Use `--render queue.png`
for an offline preview or `--publish` to display the demo and apply one update.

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
    .hotspot(1, 0, {"label": "Peak", "detail": "Demo arrivals exceeded capacity."})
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

The next example continues with the board above. It writes to the device when ready.

```python
client = deckd.easel
if client.status()["ready"]:
    result = client.draw(board)
    latest = client.patch(board["id"], {
        "revision": result["revision"], "path": ["left"], "value": "240",
    })
    print(latest.get("disposition"), latest["visible"])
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

The built-in client uses the host's `DECKD_BIN`, falling back to `~/.deckd/bin/deckd` for standalone scripts.
`deckd.Easel(executable="/path/to/deckd")` selects a specific build. The host scopes extension boards. Do not
supply a source in the drawing. Keep standalone IDs distinct across local scripts. Calls are synchronous. Send
updates from a worker or at a meaningful event, outside a drawing callback. Use `asyncio.to_thread` from async code.
Keep secrets and personal information off the keys and omit raw logs. The SDK reports its version separately
from your extension's version as `deckd.SDK_VERSION`.


## Testing your extension

`deckd_testing.py`, next to `deckd.py`, runs your file in your own tests without deckd: it loads the file (its
`deckd.run()` returns at once), starts it with your settings, draws a key for a deck you describe, and presses it.

```python
import deckd_testing

def test_hello():
    ext = deckd_testing.load("hello.py", settings={"city": "north"})
    key = ext.tile("hello", deck={"chats": [{"id": "a", "name": "api", "lane": "turn"}]})
    assert key.title == "HELLO" and key.subtitle == "1 CHATS WAIT"
    assert ext.press(key) == "HI NORTH"
    week = ext.page("week", city="east")      # a page, with the arguments a key's opens gives it
    assert ext.press(week.key("TUESDAY")) == "TUESDAY IN EAST"
```

A deck is the state as deckd sends it ([protocol](../../docs/protocol.md#state)), by its JSON names. A drawn key has
`title`, `subtitle`, `icon`, `image`, `style`, `status`, and its `tap`, `hold` and `double_tap`; `failed` is true when
your code raised. `ext.press(key, hold=True)` holds it; a press your code failed raises. Functions given to
`@deckd.every` run when you call `ext.tick()`, not on a clock.

After `ext.page("backlog")`, exercise a meeting with `ext.suspend("backlog")`, `ext.resume("backlog")`
and `ext.close("backlog")`. Pass the same page arguments each time. The test host leaves live Easel requests
disabled. Mock the client in tests that need responses.

## Examples

- [`examples/counter.py`](examples/counter.py): a count, a page, a tap and a hold.
- [`examples/focus.py`](examples/focus.py): a focus timer drawn in plain Python, with an animation when the time is up.
- [`examples/equalizer.py`](examples/equalizer.py): an equalizer across ten keys from a made-up signal, its numbers
  sent twenty times a second, with a meter of how loud it is and peaks that deckd holds and lets fall.

- [`examples/easel_queue.py`](examples/easel_queue.py) draws a custom queue graph with tap details and a changing value.

`python3 -m unittest test_deckd` runs this library's own tests.
