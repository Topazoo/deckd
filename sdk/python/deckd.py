"""Keys for deckd, the Stream Deck program, written in Python.

A tile is a function that returns the keys for its place on the deck, a page a function that returns a page of
keys, and an action a function deckd calls when a key is pressed, after its own checks. deckd runs your file and
talks to it in JSON on its standard input and output (docs/protocol.md in the deckd repository); this module does
that part, so you write the functions:

    import deckd

    @deckd.tile
    def hello(state):
        return deckd.Key("HELLO", state=f"{len(state.chats)} CHATS")

    deckd.serve()

deckd's settings name the file and the grid places its tile:

    "extensions": {"hello": {"command": ["/usr/bin/python3", "/Users/you/deck/hello.py"]}},
    "grid": [["hello:hello", ...], ...]

Python 3.9 or later, and nothing else. A picture may be a file, an https address, PNG bytes (png() makes them from
pixels), or a Pillow image when Pillow is installed.
"""

from __future__ import annotations

import base64
import datetime
import hashlib
import inspect
import json
import os
import re
import struct
import sys
import threading
import time
import traceback
import zlib
from typing import Any, Callable, Iterable, Optional

__all__ = [
    "Key", "Open", "Copy", "GoTo", "Run", "Refusal", "Page", "Done", "State", "Chat", "PullRequest", "Extension",
    "tile", "page", "action", "on_start", "serve", "refresh", "settings", "log", "png",
]

PROTOCOL = 1
LANES = ("quiet", "turn", "decide", "work", "stall", "ok", "notice", "warn")
KINDS = ("tile", "count", "label", "picture")
_NAME = re.compile(r"^[a-z0-9][a-z0-9-]{0,31}$")
_INLINE = 48 << 10  # a picture this small or smaller goes in the message; a bigger one goes in a file


def log(*parts: Any) -> None:
    """Writes a line to deckd's log (your standard error, which deckd keeps)."""
    print(*parts, file=sys.stderr, flush=True)


# What a key shows, and what a press does


class Open:
    """Opens an https address in the browser deckd's settings name: a tap may do it."""

    def __init__(self, link: str, label: str = "") -> None:
        self.link, self.label = link, label

    def _json(self, ext: "Extension") -> dict:
        return _drop({"kind": "open", "link": self.link, "label": self.label})


class Copy:
    """Puts text on the clipboard: a tap may do it."""

    def __init__(self, text: str, label: str = "") -> None:
        self.text, self.label = text, label

    def _json(self, ext: "Extension") -> dict:
        return _drop({"kind": "copy", "text": self.text, "label": self.label})


class GoTo:
    """Opens a page: one of yours by its name, or one of deckd's ("home", "more"). id reaches your page as its id."""

    def __init__(self, page: Any, id: str = "") -> None:
        self.page, self.id = page, id

    def _json(self, ext: "Extension") -> dict:
        name = self.page if isinstance(self.page, str) else ext._name_of(self.page, ext.pages)
        return _drop({"kind": "page", "page": name, "id": self.id, "label": name})


class Run:
    """Runs one of your actions (a function decorated with @action, or its name), with id and text for it to read."""

    def __init__(self, action: Any, id: str = "", text: str = "", label: str = "") -> None:
        self.action, self.id, self.text, self.label = action, id, text, label

    def _json(self, ext: "Extension") -> dict:
        name = self.action if isinstance(self.action, str) else ext._name_of(self.action, ext.actions)
        return _drop({"kind": name, "id": self.id, "text": self.text, "label": self.label})


class Refusal:
    """Why a hold cannot go now: a word in red, and why under it."""

    def __init__(self, word: str, why: str = "") -> None:
        self.word, self.why = word, why


class Key:
    """One key: what it shows (words, a bottom line, an icon or a picture, a colour) and what a tap and a hold do.

    lane is the key's colour, which always means a state: quiet, turn (your move), decide, work (busy), stall (stuck,
    and a press fixes it), ok (done), notice (worth knowing) or warn (close to a limit). kind is tile, count (a
    number set large, with what it counts as the bottom line), label (information, not a button) or picture (a
    picture across the whole key). image is a picture where the icon would go; frames are pictures shown in turn,
    fps a second: an animation, which deckd plays. A hold takes hold_for seconds (one when not given); say so in the
    bottom line.
    """

    def __init__(self, words: str = "", *, state: str = "", icon: str = "", image: Any = None,
                 frames: Optional[Iterable[Any]] = None, fps: int = 0, kind: str = "tile", lane: str = "quiet",
                 mark: str = "", dim: bool = False, spin: bool = False, tap: Any = None, hold: Any = None,
                 hold_for: float = 0, no_hold: Optional[Refusal] = None, id: str = "") -> None:
        if kind not in KINDS:
            raise ValueError(f"kind {kind!r}: one of {', '.join(KINDS)}")
        if lane not in LANES:
            raise ValueError(f"lane {lane!r}: one of {', '.join(LANES)}")
        if mark not in ("", "page", "out"):
            raise ValueError(f"mark {mark!r}: page, out or none")
        if not 0 <= hold_for <= 5:
            raise ValueError(f"hold_for {hold_for}: 0 to 5 seconds (0 is one second)")
        if not 0 <= fps <= 60:
            raise ValueError(f"fps {fps}: 1 to 60 (0 is 10)")
        self.words, self.state, self.icon, self.image = words, state, icon, image
        self.frames = list(frames) if frames is not None else None
        self.fps, self.kind, self.lane, self.mark, self.dim, self.spin = fps, kind, lane, mark, dim, spin
        self.tap, self.hold, self.hold_for, self.no_hold, self.id = tap, hold, hold_for, no_hold, id

    def _json(self, ext: "Extension") -> dict:
        face = _drop({"kind": "" if self.kind == "tile" else self.kind, "icon": self.icon, "words": self.words,
                      "state": self.state, "lane": "" if self.lane == "quiet" else self.lane, "mark": self.mark,
                      "dim": self.dim, "spin": self.spin})
        if self.frames:
            face["frames"] = [ext._picture(f, inline=False) for f in self.frames]
            if self.fps:
                face["fps"] = self.fps
        elif self.image is not None:
            face["image"] = ext._picture(self.image, inline=True)
        key: dict = {"face": face}
        if self.tap is not None:
            key["tap"] = self.tap._json(ext)
        if self.hold is not None:
            key["hold"] = self.hold._json(ext)
            if self.hold_for:
                key["holdMs"] = int(round(self.hold_for * 1000))
        if self.no_hold is not None:
            key["noHold"] = _drop({"word": self.no_hold.word, "why": self.no_hold.why})
        if self.id:
            key["id"] = self.id
        return key


class Page:
    """A page: its title, a line under it, and its keys. deckd puts BACK and the title first, and NEXT when they do
    not fit."""

    def __init__(self, title: str, state: str = "", keys: Iterable[Key] = ()) -> None:
        self.title, self.state, self.keys = title, state, list(keys)


class Done:
    """What an action did: whether it worked, a word for the key (DONE, SENT, FAILED), and lines to show on it for a
    moment."""

    def __init__(self, word: str = "", ok: bool = True, lines: Iterable[str] = ()) -> None:
        self.word, self.ok, self.lines = word, ok, list(lines)


# What a key may read


class Chat:
    """A Claude Code chat deckd sees."""

    def __init__(self, d: dict) -> None:
        self.name: str = d.get("name", "")
        self.state: str = d.get("state", "")  # what it waits for or does: ANSWER?, YOUR TURN, WORKING...
        self.lane: str = d.get("lane", "")
        self.since: Optional[datetime.datetime] = _time(d.get("since"))
        self.folder: str = d.get("folder", "")
        self.repo: str = d.get("repo", "")

    def __repr__(self) -> str:
        return f"Chat({self.name!r}, {self.state!r})"


class PullRequest:
    """One of the pull requests deckd reads."""

    def __init__(self, d: dict) -> None:
        self.repo: str = d.get("repo", "")
        self.number: int = d.get("number", 0)
        self.title: str = d.get("title", "")
        self.link: str = d.get("link", "")
        self.open: bool = d.get("open", False)
        self.checks: str = d.get("checks", "")  # pass, fail, pending or none
        self.review: str = d.get("review", "")
        self.ready: bool = d.get("ready", False)

    def __repr__(self) -> str:
        return f"PullRequest({self.repo!r}, {self.number})"


class State:
    """What a key may read: the page on show, the chats and the pull requests."""

    def __init__(self, d: Optional[dict] = None) -> None:
        d = d or {}
        self.page: str = d.get("page", "home")
        self.id: str = d.get("id", "")
        self.chats = [Chat(c) for c in d.get("chats") or []]
        self.pull_requests = [PullRequest(p) for p in d.get("pullRequests") or []]


# Pictures


def png(width: int, height: int, pixels: Any) -> bytes:
    """PNG bytes of a picture width x height from its pixels: bytes of R, G, B, A row by row, or a sequence of
    (r, g, b, a) tuples. Enough to draw a frame in plain Python; Pillow images work too."""
    if not isinstance(pixels, (bytes, bytearray)):
        pixels = bytes(v for p in pixels for v in p)
    if len(pixels) != width * height * 4:
        raise ValueError(f"{len(pixels)} bytes of pixels for {width} x {height}: want {width * height * 4}")
    rows = b"".join(b"\x00" + bytes(pixels[y * width * 4:(y + 1) * width * 4]) for y in range(height))

    def chunk(kind: bytes, data: bytes) -> bytes:
        return struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data) & 0xFFFFFFFF)

    return (b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", width, height, 8, 6, 0, 0, 0))
            + chunk(b"IDAT", zlib.compress(rows, 9)) + chunk(b"IEND", b""))


# The extension


class Extension:
    """An extension: its tiles, pages and actions. The module's tile, page, action and serve use one made for you."""

    def __init__(self) -> None:
        self.tiles: dict = {}  # name -> (function, takes the state, seconds between, or None)
        self.pages: dict = {}  # name -> (function, how many arguments it takes)
        self.actions: dict = {}  # name -> (function, effect)
        self.settings: dict = {}  # the settings deckd's settings file gives this extension
        self.name = ""  # its name in deckd's settings: the prefix of its tiles in the grid
        self._lock = threading.RLock()
        self._out = sys.stdout
        self._state = State()
        self._sent: dict = {}  # what was last sent for each tile and page
        self._open: dict = {}  # pages on show, (page, id) -> True
        self._due: dict = {}  # tile -> when it is next due
        self._wake = threading.Event()
        self._cache = ""  # where pictures given as bytes are written
        self._running = False
        self._starts: list = []  # run once deckd has said who this is, before the first keys

    # Registering

    def tile(self, fn: Optional[Callable] = None, *, name: str = "", every: float = 0) -> Any:
        """Makes fn a tile: fn(state) returns a Key or a list of them. It runs again when the state changes, after
        any action, and every `every` seconds when given."""
        def add(f: Callable) -> Callable:
            self.tiles[self._new_name(name or f.__name__, self.tiles)] = (f, _takes(f) >= 1, every or None)
            return f
        return add(fn) if fn is not None else add

    def page(self, fn: Optional[Callable] = None, *, name: str = "") -> Any:
        """Makes fn a page: fn(state, id) returns a Page (or a list of keys). A key opens it with GoTo(fn, id)."""
        def add(f: Callable) -> Callable:
            self.pages[self._new_name(name or f.__name__, self.pages)] = (f, _takes(f))
            return f
        return add(fn) if fn is not None else add

    def action(self, fn: Optional[Callable] = None, *, name: str = "", effect: str = "go") -> Any:
        """Makes fn an action: fn(press) runs when a key's Run names it, and returns Done, a word, or nothing.
        effect is "go" (it opens, brings forward or copies: a tap may run it) or "do" (it changes something: only a
        completed hold runs it, and deckd writes a receipt first). press.dry_run is true in deckd's preview: say what
        you would do, and do nothing."""
        if effect not in ("go", "do"):
            raise ValueError(f"effect {effect!r}: go or do")

        def add(f: Callable) -> Callable:
            self.actions[self._new_name(name or f.__name__, self.actions)] = (f, effect)
            return f
        return add(fn) if fn is not None else add

    def on_start(self, fn: Callable) -> Callable:
        """Runs fn() once deckd has started the extension, with settings filled in, before the first keys are sent."""
        self._starts.append(fn)
        return fn

    def _new_name(self, raw: str, taken: dict) -> str:
        n = raw.strip("_").replace("_", "-").lower()
        if not _NAME.match(n):
            raise ValueError(f"{raw!r}: a name is lower-case letters, digits and dashes, 32 at most")
        if n in taken:
            raise ValueError(f"{n!r} is named twice")
        return n

    def _name_of(self, fn: Callable, among: dict) -> str:
        for n, entry in among.items():
            if entry[0] is fn:
                return n
        raise ValueError(f"{getattr(fn, '__name__', fn)!r} is not one of this extension's")

    # Running

    def serve(self, *, version: str = "", stdin: Any = None, stdout: Any = None) -> None:
        """Runs the extension until deckd stops it: answers deckd, keeps the keys up to date, runs the actions.
        Standard output is deckd's alone from here: print() writes to standard error, which deckd keeps in its log."""
        if stdout is None:
            stdout, sys.stdout = sys.stdout, sys.stderr
        self._out = stdout
        self._version = version
        threading.Thread(target=self._timer, daemon=True).start()
        for line in stdin or sys.stdin:
            if not line.strip():
                continue
            try:
                msg = json.loads(line)
            except ValueError:
                log("deckd sent a line that is not JSON")
                continue
            self._handle(msg)
        self._running = False
        self._wake.set()

    def refresh(self) -> None:
        """Recomputes every tile and every page on show now: call it from your own threads when your data changes."""
        if self._running:
            with self._lock:
                self._show_all()

    def _handle(self, msg: dict) -> None:
        method, params, mid = msg.get("method"), msg.get("params") or {}, msg.get("id")
        if method == "initialize":
            self.name = params.get("name", "")
            self.settings.clear()
            self.settings.update(params.get("settings") or {})
            self._cache = os.path.join(os.path.expanduser("~"), ".deckd", "extensions", self.name or "extension")
            self._reply(mid, self._manifest())
        elif method == "initialized":
            with self._lock:
                for fn in self._starts:
                    try:
                        fn()
                    except Exception:
                        log(f"on_start {getattr(fn, '__name__', fn)} failed:\n{traceback.format_exc()}")
                self._running = True
                self._show_all()
        elif method == "state":
            with self._lock:
                self._state = State(params)
                self._show_all()
        elif method == "page/open":
            with self._lock:
                self._open[(params.get("page", ""), params.get("id", ""))] = True
                self._show_page(params.get("page", ""), params.get("id", ""), force=True)
        elif method == "page/close":
            with self._lock:
                self._open.pop((params.get("page", ""), params.get("id", "")), None)
        elif method == "action/run":
            threading.Thread(target=self._run_action, args=(mid, params), daemon=True).start()
        elif method == "shutdown":
            self._running = False
            self._reply(mid, None)

    def _manifest(self) -> dict:
        wants = any(t[1] for t in self.tiles.values()) or any(p[1] >= 1 for p in self.pages.values())
        return _drop({"protocol": PROTOCOL, "version": self._version, "tiles": list(self.tiles),
                      "pages": list(self.pages),
                      "actions": [{"kind": k, "effect": e} for k, (_, e) in self.actions.items()],
                      "subscribe": ["chats", "pullRequests"] if wants else []})

    def _show_all(self) -> None:
        for name in self.tiles:
            self._show_tile(name)
        for page_name, page_id in list(self._open):
            self._show_page(page_name, page_id)

    def _show_tile(self, name: str) -> None:
        fn, takes_state, every = self.tiles[name]
        if every:
            self._due[name] = time.monotonic() + every
        try:
            got = fn(self._state) if takes_state else fn()
            keys = [k._json(self) for k in _keys(got)]
        except Exception:
            log(f"tile {name} failed:\n{traceback.format_exc()}")
            keys = [{"face": {"kind": "label", "words": "TILE FAILED", "state": name.upper(), "lane": "notice"},
                     "id": f"{name}:failed"}]
        self._send_if_new(("tile", name), "tiles/set", {"tile": name, "keys": keys})

    def _show_page(self, name: str, page_id: str, force: bool = False) -> None:
        if name not in self.pages:
            return
        fn, takes = self.pages[name]
        try:
            got = fn(self._state, page_id) if takes >= 2 else fn(self._state) if takes == 1 else fn()
            if isinstance(got, Page):
                title, line, keys = got.title, got.state, got.keys
            else:
                title, line, keys = name.upper(), "", _keys(got)
            params = _drop({"page": name, "id": page_id, "title": title, "state": line})
            params["keys"] = [k._json(self) for k in keys]
        except Exception:
            log(f"page {name} failed:\n{traceback.format_exc()}")
            params = _drop({"page": name, "id": page_id, "title": "PAGE FAILED", "state": name.upper()})
            params["keys"] = []
        self._send_if_new(("page", name, page_id), "page/set", params, force)

    def _run_action(self, mid: Any, params: dict) -> None:
        kind = params.get("kind", "")
        entry = self.actions.get(kind)
        press = _Press(params)
        if entry is None:
            self._reply(mid, {"ok": False, "word": "UNKNOWN"})
            return
        try:
            got = entry[0](press) if _takes(entry[0]) >= 1 else entry[0]()
            done = got if isinstance(got, Done) else Done(got) if isinstance(got, str) else Done()
            self._reply(mid, _drop({"ok": done.ok, "word": done.word, "lines": done.lines}, keep=("ok",)))
        except Exception:
            log(f"action {kind} failed:\n{traceback.format_exc()}")
            self._reply(mid, {"ok": False, "word": "FAILED"})
        with self._lock:
            self._show_all()  # an action may change what the keys show

    def _timer(self) -> None:
        while True:
            self._wake.wait(0.25)
            if not self._running and self._wake.is_set():
                return
            self._wake.clear()
            now = time.monotonic()
            with self._lock:
                if self._running:
                    for name, when in list(self._due.items()):
                        if when <= now:
                            self._show_tile(name)

    def _send_if_new(self, what: tuple, method: str, params: dict, force: bool = False) -> None:
        text = json.dumps(params, sort_keys=True)
        if not force and self._sent.get(what) == text:
            return
        self._sent[what] = text
        self._write({"jsonrpc": "2.0", "method": method, "params": params})

    def _reply(self, mid: Any, result: Any) -> None:
        self._write({"jsonrpc": "2.0", "id": mid, "result": result})

    def _write(self, msg: dict) -> None:
        line = json.dumps(msg, separators=(",", ":")) + "\n"
        with self._lock:
            self._out.write(line)
            self._out.flush()

    def _picture(self, p: Any, inline: bool) -> str:
        """The address deckd reads a picture from: a string as it is; bytes and Pillow images as a data: address
        when small and inline, else as a file in this extension's own folder, named by what is in it."""
        if isinstance(p, str):
            return p
        if hasattr(p, "save") and hasattr(p, "size"):  # a Pillow image
            import io
            buf = io.BytesIO()
            p.save(buf, format="PNG")
            p = buf.getvalue()
        if not isinstance(p, (bytes, bytearray)):
            raise TypeError(f"a picture is a path, an address, bytes or a Pillow image, not {type(p).__name__}")
        data = bytes(p)
        kind = "gif" if data[:4] == b"GIF8" else "jpeg" if data[:2] == b"\xff\xd8" else "png"
        if inline and len(data) <= _INLINE:
            return f"data:image/{kind};base64," + base64.b64encode(data).decode()
        os.makedirs(self._cache, mode=0o700, exist_ok=True)
        path = os.path.join(self._cache, hashlib.sha256(data).hexdigest()[:24] + "." + kind)
        if not os.path.exists(path):
            tmp = f"{path}.{os.getpid()}.part"
            with open(tmp, "wb") as f:
                f.write(data)
            os.replace(tmp, path)
        return path


class _Press:
    """What an action gets: the id and text its key's Run gave, and whether this is a dry run."""

    def __init__(self, d: dict) -> None:
        self.id: str = d.get("id", "")
        self.text: str = d.get("text", "")
        self.label: str = d.get("label", "")
        self.dry_run: bool = bool(d.get("dryRun"))


def _keys(got: Any) -> list:
    if got is None:
        return []
    if isinstance(got, Key):
        return [got]
    keys = list(got)
    for k in keys:
        if not isinstance(k, Key):
            raise TypeError(f"a tile returns keys, not {type(k).__name__}")
    return keys


def _takes(fn: Callable) -> int:
    try:
        ps = inspect.signature(fn).parameters.values()
    except (TypeError, ValueError):
        return 1
    return sum(1 for p in ps if p.kind in (p.POSITIONAL_ONLY, p.POSITIONAL_OR_KEYWORD))


def _drop(d: dict, keep: tuple = ()) -> dict:
    """d without its empty fields, which JSON leaves out."""
    return {k: v for k, v in d.items() if k in keep or v not in ("", None, False, 0, [], {})}


def _time(s: Any) -> Optional[datetime.datetime]:
    """An RFC 3339 time as deckd writes it, to the microsecond: Python 3.9 reads no finer, and no Z."""
    if not s:
        return None
    text = re.sub(r"\.(\d+)", lambda m: "." + (m.group(1) + "000000")[:6], str(s)).replace("Z", "+00:00")
    try:
        return datetime.datetime.fromisoformat(text)
    except ValueError:
        return None


_default = Extension()
tile = _default.tile
page = _default.page
action = _default.action
serve = _default.serve
refresh = _default.refresh
on_start = _default.on_start
settings = _default.settings
