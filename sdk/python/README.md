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

Put `deckd.py` next to your file, then name your file in deckd's settings (`~/.config/deckd/config.json`) and its
key in the grid:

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

A change to the settings starts deckd again, with your file. `deckd doctor` says whether it started and what it adds.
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

More keys than fit get NEXT. A page for one of many things is the page called with arguments: a key with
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

## What a key has

Each is a value, or a method (taking `self`, and `deck` when it reads what deckd sees) that works the value out.

| | |
| --- | --- |
| `title`, `subtitle` | its words (two lines at most; deckd picks the size and never cuts a word) and its bottom line |
| `icon` | one of deckd's icons by name, such as `plus-circle` (the files in `internal/render/icons`) |
| `image` | a picture where the icon would go: a path, an https address, PNG bytes or a Pillow image. An animated GIF plays at its own speed |
| `animation` | `deckd.Animation(frames, fps=12)`: pictures shown in turn, which deckd plays, so they are smooth however slow Python is |
| `answer` | what a press that worked shows where the icon was, in place of deckd's check, with `on_press`'s word under it: a picture, or a `deckd.Animation` deckd plays from its first frame |
| `style` | `"button"` (the default), `"number"` (title set large), `"note"` (information, no box) or `"picture"` (an image or animation across the whole key) |
| `status` | the key's colour, which means a state: `"idle"` (the default), `"your-turn"`, `"decide"`, `"busy"`, `"stuck"`, `"done"`, `"alert"`, `"warning"` |
| `dim`, `spin` | drawn at half brightness; its icon turning, for something running |
| `opens` | a tap opens one of your pages |
| `link`, `copy` | a tap opens an https address, or puts text on the clipboard |
| `on_press` | a tap runs it; it may return a word for the key, shown unless the press changed the key itself (then the change is the answer). It may be `async def`: deckd waits for it |
| `on_hold` | a one-second hold runs it: for anything that changes something. deckd refuses it on a tap, whatever your code says. It may be `async def` too |
| `on_double_tap` | two taps in a row run it, in place of `on_press` twice; it may return a word. deckd waits a moment after a tap on a key with one, so its `on_press` runs that much later |
| `hold_for` | how long the hold takes, in seconds: 1 when not given, 5 at most |
| `refresh` | draw the key again every so many seconds, for a key that shows time passing |
| `look` | a method returning a dict of the above, for ones that change together (a timer's title, picture and colour) |

A key's looks (`title`, `subtitle`, `icon` and the rest) are read on every draw, so they cannot be `async def`: one
that is fails as the class is defined. Do slow work in `on_press`, `deckd.on_start` or a thread, keep the result, and
return it from the look.

A tap does one thing: `opens`, `link`, `copy` or `on_press`. A name that is not in the table fails as the class is
defined, naming the ones that are. `deckd.png(width, height, pixels)` makes PNG bytes from RGBA pixels, enough to
draw a picture in plain Python.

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
| `tabs` | `browser`, `id`, `title`, `link`, `front`, `pinned` |
| `meetings` | the next day's meetings: `title`, `start`, `end`, `link` |
| `mac` | `mic_known`, `mic_muted`, `awake_until` |
| `page` | the page on show |

Times are `datetime`s, or `None`. [The protocol](../../docs/protocol.md#state) says what each value means.

## When keys are drawn

Every key is drawn again when deckd's state changes, after any press, every `refresh` seconds for a key that has it,
and when you call `deckd.refresh()` from a thread of your own; only keys that changed go to deckd.
`@deckd.on_start` runs a function once `deckd.settings` holds your settings, before the first keys. In `deckd
preview` a press runs none of your code: the key says DRY RUN. A key whose code raises shows TILE FAILED (a page,
PAGE FAILED), and the traceback goes to deckd's log.

## Examples

- [`examples/counter.py`](examples/counter.py): a count, a page, a tap and a hold.
- [`examples/focus.py`](examples/focus.py): a focus timer drawn in plain Python, with an animation when the time is up.

deckd's tests run both, as deckd runs them. `python3 -m unittest test_deckd` runs this library's own tests.
