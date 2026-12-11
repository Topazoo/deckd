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

A change to the settings starts deckd again, with your file. `deckd doctor` says whether it started and what it adds.
Once `deckd.run()` runs, `print()` writes to deckd's log (`~/.deckd/deckd.log`).

## A page

```python
@deckd.page
class Counter(deckd.Page):               # BACK and the title come first, then these keys, in order
    title = "COUNTER"

    def subtitle(self, deck):
        return f"{len(deck.waiting_chats)} CHATS WAIT"

    class AddOne(deckd.Key):
        title = "ADD ONE"
        icon = "plus-circle"
        def on_press(self):              # a tap
            ...
            return "ADDED"               # a word the key shows for a moment

    class Reset(deckd.Key):
        title = "RESET"
        icon = "clock-counter-clockwise"
        def on_hold(self):               # a one-second hold: the key says HOLD 1 SECOND itself
            ...

@deckd.tile
class Count(deckd.Key):
    style = "number"
    subtitle = "COUNTED"
    opens = Counter                      # a tap opens the page
    def title(self):
        return str(count)
```

On the deck that page is three rows of five keys: BACK, COUNTER (with its line), ADD ONE, RESET, and the rest
empty. More keys than fit get NEXT. A page for one of many things is the page called with arguments: a key with
`opens = Week(city="north")` opens the Week page, whose methods read `self.city`. A page's `keys(self, deck)` method
may return keys made in code, `deckd.Key(title=..., on_press=...)`, after the ones declared inside it.

## What a key has

Each is a value, or a method (taking `self`, and `deck` when it reads what deckd sees) that works the value out.

| | |
| --- | --- |
| `title`, `subtitle` | its words (two lines at most; deckd picks the size and never cuts a word) and its bottom line |
| `icon` | one of deckd's icons by name, such as `plus-circle` (the files in `internal/render/icons`) |
| `image` | a picture where the icon would go: a path, an https address, PNG bytes or a Pillow image. An animated GIF plays at its own speed |
| `animation` | `deckd.Animation(frames, fps=12)`: pictures shown in turn, which deckd plays, so they are smooth however slow Python is |
| `style` | `"button"` (the default), `"number"` (title set large), `"note"` (information, no box) or `"picture"` (an image or animation across the whole key) |
| `status` | the key's colour, which means a state: `"idle"` (the default), `"your-turn"`, `"decide"`, `"busy"`, `"stuck"`, `"done"`, `"alert"`, `"warning"` |
| `dim`, `spin` | drawn at half brightness; its icon turning, for something running |
| `opens` | a tap opens one of your pages |
| `link`, `copy` | a tap opens an https address, or puts text on the clipboard |
| `on_press` | a tap runs it; it may return a word for the key |
| `on_hold` | a one-second hold runs it: for anything that changes something. deckd refuses it on a tap, whatever your code says |
| `hold_for` | how long the hold takes, in seconds: 1 when not given, 5 at most |
| `refresh` | draw the key again every so many seconds, for a key that shows time passing |
| `look` | a method returning a dict of the above, for ones that change together (a timer's title, picture and colour) |

A tap does one thing: `opens`, `link`, `copy` or `on_press`. A name that is not in the table fails as the class is
defined, naming the ones that are. `deckd.png(width, height, pixels)` makes PNG bytes from RGBA pixels, enough to
draw a picture in plain Python.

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
