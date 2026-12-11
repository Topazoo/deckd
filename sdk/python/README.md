# deckd for Python

Write Stream Deck keys for [deckd](../../README.md) in Python: a tile is a function that returns its keys, a page a
function that returns a page of keys, and an action a function deckd calls when a key is pressed. `deckd.py` is one
file, for Python 3.9 or later (the one macOS has), with nothing else to install.

## A key in a few lines

```python
import deckd

@deckd.tile
def hello(state):
    waiting = sum(1 for chat in state.chats if chat.lane in ("turn", "decide"))
    return deckd.Key("HELLO", state=f"{waiting} CHATS WAIT", lane="turn" if waiting else "quiet")

deckd.serve()
```

Put `deckd.py` next to your file (or on Python's path), then name your file in deckd's settings
(`~/.config/deckd/config.json`) and its tile in the grid:

```json
{
  "extensions": {"hello": {"command": ["/usr/bin/python3", "/Users/you/deck/hello.py"]}},
  "grid": [
    ["chats", "chats", "chats", "allchats", "newchat"],
    ["aws", "commands", "hello:hello", "prs", "usage"],
    ["slack", "browser", "mic", "camera", "more"]
  ]
}
```

A change to the settings starts deckd again, with your file. `deckd doctor` says whether it started and what it adds.
Standard output is deckd's: once `deckd.serve()` runs, `print()` writes to deckd's log (`~/.deckd/deckd.log`).

## What a key shows

`deckd.Key(words, ...)` takes:

| | |
| --- | --- |
| `words` | at most two lines; deckd picks the size and never cuts a word |
| `state` | the bottom line |
| `icon` | one of deckd's icons by name (`plus-circle`, `cloud`, `github-logo`...: the files in `internal/render/icons`) |
| `image` | a picture where the icon would go: a file path, an https address, PNG bytes, or a Pillow image. An animated GIF plays at its own speed |
| `frames`, `fps` | an animation: pictures shown in turn, `fps` a second (1 to 60, 10 when 0). deckd plays it, so it is smooth however slow Python is |
| `kind` | `tile` (the default), `count` (a number set large, `state` saying what it counts), `label` (information, not a button) or `picture` (a picture across the whole key) |
| `lane` | the key's colour, which always means a state: `quiet`, `turn` (your move), `decide`, `work` (busy), `stall` (stuck, and a press fixes it), `ok` (done), `notice` (worth knowing), `warn` (close to a limit) |
| `mark` | `page` (a chevron: a tap opens a page of keys) or `out` (an arrow: a tap opens something on the Mac) |
| `tap`, `hold` | what a short press and a held press do (below); `hold_for` is how long the hold takes, one second unless you say, five at most |
| `id` | what the key is about: when the key in a place gets another id, deckd ignores presses for a moment, so a press meant for the old key never acts on the new one |

`deckd.png(width, height, pixels)` makes PNG bytes from RGBA pixels, enough to draw a picture in plain Python:
[`examples/focus.py`](examples/focus.py) draws a ring that empties as the minutes pass.

## What a press does

| | |
| --- | --- |
| `deckd.Open(link)` | opens an https address in the browser |
| `deckd.Copy(text)` | puts text on the clipboard |
| `deckd.GoTo(page, id)` | opens one of your pages (the function, or its name), or one of deckd's: `"home"`, `"more"` |
| `deckd.Run(action, id, text)` | runs one of your actions |

```python
@deckd.action(effect="do")
def clear(press):
    if press.dry_run:          # deckd preview: say what you would do, and do nothing
        return "DRY RUN"
    ...
    return deckd.Done("CLEARED")
```

An action's `effect` is `"go"` (it opens, brings forward or copies: a tap may run it) or `"do"` (it changes
something: only a completed hold runs it, and deckd writes a receipt first). deckd checks that before your function
runs, whatever your keys say. `press.id` and `press.text` are what the key's `Run` gave.

## Pages

```python
@deckd.page
def week(state, id):
    return deckd.Page("WEEK", f"FOR {id.upper()}", [deckd.Key("MONDAY"), deckd.Key("TUESDAY")])
```

A key opens it with `tap=deckd.GoTo(week, "north")`; deckd adds BACK and the title, and NEXT when the keys do not fit.

## When keys change

Tiles run again when deckd's state changes, after any action runs, every `every` seconds for a tile given
`@deckd.tile(every=60)`, and when you call `deckd.refresh()` from a thread of your own. Only a tile whose keys changed
is sent to deckd. `@deckd.on_start` runs a function once `deckd.settings` holds your settings, before the first keys. A
tile that raises shows TILE FAILED on its key, a page PAGE FAILED, and the traceback goes to deckd's log.

## Examples

- [`examples/counter.py`](examples/counter.py): a count, a page, a tap and a hold.
- [`examples/focus.py`](examples/focus.py): a focus timer drawn in plain Python, and an animation when the time is up.

deckd's tests run both, as deckd runs them. `python3 -m unittest test_deckd` runs this library's own tests.
