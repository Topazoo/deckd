"""Test a deckd extension of your own without deckd: load your file, draw its keys for a deck you describe, and press
them, all in this process. Put deckd_testing.py next to deckd.py.

    import deckd_testing

    def test_hello():
        ext = deckd_testing.load("hello.py", settings={"city": "north"})
        key = ext.tile("hello", deck={"chats": [{"id": "a", "name": "api", "lane": "turn"}]})
        assert key.title == "HELLO" and key.subtitle == "1 CHATS WAIT"
        assert ext.press(key) == "HI"

Your file's deckd.run() returns at once under load, so the file needs no change. deck is the state as deckd sends it
(docs/protocol.md, State): chats, pullRequests, usage and the rest, by their JSON names. Functions given to every()
run when you call ext.tick(), not on a clock, so a test decides when.
"""

import contextlib
import json
import os
import re
import runpy
import shutil
import tempfile
import weakref
from typing import Any, Callable, Optional

import deckd

__all__ = ["load", "Harness", "Drawn", "DrawnPage"]

_STYLE_OF = {kind: style for style, kind in deckd.STYLES.items()}  # a face's kind -> the style a key takes
_RUNS = ("press", "hold", "doubletap")  # the actions your own code answers; the rest are deckd's own


class Drawn:
    """A key as your code drew it: its looks by the names a key takes, and what a tap, a hold and a double tap do."""

    def __init__(self, key: dict) -> None:
        f = key.get("face") or {}
        self.face: dict = f  # the face as deckd gets it
        self.id: str = key.get("id", "")
        self.title: str = f.get("words", "")
        self.subtitle: str = f.get("state", "")
        self.icon: str = f.get("icon", "")
        self.image: str = f.get("image", "")
        self.style: str = _STYLE_OF.get(f.get("kind", ""), f.get("kind", ""))
        self.status: str = deckd._STATUS_OF.get(f.get("lane", ""), "idle")
        self.dim, self.spin = bool(f.get("dim")), bool(f.get("spin"))
        self.tap: Optional[dict] = key.get("tap")
        self.hold: Optional[dict] = key.get("hold")
        self.double_tap: Optional[dict] = key.get("doubleTap")
        self.failed: bool = f.get("words") == "TILE FAILED"  # your code raised: the traceback is in the log

    def __repr__(self) -> str:
        return f"Drawn(title={self.title!r}, subtitle={self.subtitle!r}, id={self.id!r})"


class DrawnPage:
    """A page as your code drew it: its title, the line under it, and its keys in order."""

    def __init__(self, p: dict) -> None:
        self.title: str = p.get("title", "")
        self.subtitle: str = p.get("state", "")
        self.keys: list = [Drawn(k) for k in p.get("keys") or []]
        self.stay: bool = bool(p.get("stay"))
        self.failed: bool = self.title == "PAGE FAILED"

    def key(self, title: str) -> Drawn:
        """The page's key with this title."""
        for k in self.keys:
            if k.title == title:
                return k
        raise KeyError(f"no key {title!r} on the page; it has {', '.join(repr(k.title) for k in self.keys) or 'none'}")


class _Sink:
    """Where the extension writes, in place of deckd: each line it writes, read back as a message."""

    def __init__(self, into: list) -> None:
        self.into = into

    def write(self, text: str) -> None:
        for line in text.splitlines():
            if line.strip():
                self.into.append(json.loads(line))

    def flush(self) -> None:
        pass


class Harness:
    """Your extension, started as deckd starts it, with its keys drawn when you ask."""

    def __init__(self, ext: deckd.Extension, name: str, settings: Optional[dict] = None) -> None:
        self.ext = ext
        self.sent: list = []  # every message the extension sent, in order, as deckd would get it
        ext._out = _Sink(self.sent)
        self._every, ext._every = list(ext._every), []  # every() runs on tick(), not on a clock
        self._id = 0
        self.manifest: dict = self._request("initialize", {"protocol": deckd.PROTOCOL, "deckd": "test", "name": name,
                                                           "capabilities": ["pagePolicies", "pageLifecycle"],
                                                           "settings": settings or {}, "tiles": []})
        ext._cache = tempfile.mkdtemp(prefix="deckd-testing-")  # pictures it writes stay out of your home folder
        weakref.finalize(self, shutil.rmtree, ext._cache, True)
        with _as_deckd(ext):
            ext._handle({"method": "initialized", "params": {}})

    def tile(self, name: str, deck: Optional[dict] = None) -> Drawn:
        """The tile's key, drawn now for deck (the state as deckd sends it), or for the deck given last."""
        if name not in self.ext.tiles:
            raise KeyError(f"no tile {name!r}: the extension has {', '.join(self.ext.tiles) or 'none'}")
        self._see(deck)
        with self.ext._lock, _as_deckd(self.ext):
            self.ext._sent.pop(("tile", name), None)
            self.ext._draw_tile(name)
        keys = self._last("tiles/set", lambda p: p.get("tile") == name)["keys"]
        return Drawn(keys[0])

    def page(self, name: str, deck: Optional[dict] = None, **args: Any) -> DrawnPage:
        """The page, opened and drawn now for deck; args are what a key's opens gives a page for one of many things."""
        if name not in self.ext.pages:
            raise KeyError(f"no page {name!r}: the extension has {', '.join(self.ext.pages) or 'none'}")
        self._see(deck)
        page_id = json.dumps(args, sort_keys=True) if args else ""
        with _as_deckd(self.ext):
            self.ext._handle({"method": "page/open", "params": {"page": name, "id": page_id}})
        return DrawnPage(self._last("page/set", lambda p: p.get("page") == name and p.get("id", "") == page_id))

    def suspend(self, name: str, **args: Any) -> None:
        """Simulate the host yielding this page to a call."""
        self._event("suspend", name, args)

    def resume(self, name: str, **args: Any) -> DrawnPage:
        """Simulate reopening this page after a call."""
        page_id = self._event("resume", name, args)
        return DrawnPage(self._last("page/set", lambda p: p.get("page") == name and p.get("id", "") == page_id))

    def close(self, name: str, **args: Any) -> None:
        """Simulate leaving a page."""
        self._event("close", name, args)

    def _event(self, event: str, name: str, args: dict) -> str:
        if name not in self.ext.pages:
            raise KeyError(name)
        page_id = json.dumps(args, sort_keys=True) if args else ""
        params = {"page": name, "id": page_id, "reason": "call" if event != "close" else ""}
        with _as_deckd(self.ext):
            self.ext._handle({"method": "page/" + event, "params": params})
        return page_id

    def press(self, key: Any, hold: bool = False, double: bool = False) -> str:
        """Presses a key that tile() or page() gave, as deckd does (a tap, a hold, or a double tap), and gives the
        word it answered. A press your code failed raises, and its traceback is in the log."""
        if not isinstance(key, Drawn):
            raise TypeError("press takes a key that tile() or page() gave")
        what = "hold" if hold else "double tap" if double else "tap"
        action = key.hold if hold else key.double_tap if double else key.tap
        if action is None:
            raise ValueError(f"{key.title or key.id}: no {what}")
        if action.get("kind") not in _RUNS:
            raise ValueError(f"{key.title or key.id}: a {what} is deckd's own ({action.get('kind')}), not your code: "
                             f"see the key's {'tap' if what == 'tap' else what.replace(' ', '_')}")
        got = self._request("action/run", {"kind": action["kind"], "id": action.get("id", "")}, call=self.ext._press)
        if not got.get("ok"):
            raise AssertionError(f"{key.title or key.id}: the {what} answered {got.get('word') or 'nothing'}")
        return got.get("word", "")

    def tick(self) -> None:
        """Runs each function given to every() once, as its clock would, then draws the keys again."""
        with _as_deckd(self.ext):
            for _, fn in self._every:
                deckd._settle(fn())
            self.ext.refresh()

    def _see(self, deck: Optional[dict]) -> None:
        if deck is not None:
            with _as_deckd(self.ext):
                self.ext._handle({"method": "state", "params": {"page": "home", **deck}})

    def _request(self, method: str, params: dict, call: Optional[Callable] = None) -> Any:
        self._id += 1
        with _as_deckd(self.ext):
            if call is None:
                self.ext._handle({"jsonrpc": "2.0", "id": self._id, "method": method, "params": params})
            else:
                call(self._id, params)
        for m in reversed(self.sent):
            if m.get("id") == self._id and "method" not in m:
                return m.get("result")
        raise AssertionError(f"{method}: no answer")

    def _last(self, method: str, which: Callable) -> dict:
        for m in reversed(self.sent):
            if m.get("method") == method and which(m.get("params") or {}):
                return m["params"]
        raise AssertionError(f"nothing sent for that {method}")


@contextlib.contextmanager
def _as_deckd(ext: deckd.Extension, run: Optional[Callable] = None) -> Any:
    """While your code runs, deckd's own names (deckd.settings, deckd.refresh, deckd.tile...) are this extension's, as
    they are when deckd runs your file; after, they are what they were."""
    names = {"tile": ext.tile, "page": ext.page, "on_start": ext.on_start, "every": ext.every, "home": ext.home,
             "refresh": ext.refresh, "settings": ext.settings, "easel": ext.easel}
    if run is not None:
        names["run"] = run
    saved = {n: getattr(deckd, n) for n in names}
    for n, v in names.items():
        setattr(deckd, n, v)
    try:
        yield
    finally:
        for n, v in saved.items():
            setattr(deckd, n, v)


def load(path: str, settings: Optional[dict] = None) -> Harness:
    """Runs your extension's file under a harness and starts it as deckd would, with its settings. deckd.run() returns
    at once while the file runs, and the file's keys go to a fresh extension, so each load starts clean."""
    path = os.path.abspath(path)
    ext = deckd.Extension()
    ext.easel._capabilities = frozenset()  # even top-level code in the example must not publish a live drawing
    run_was = deckd.Extension.run
    deckd.Extension.run = lambda self, *a, **k: None  # an extension of its own, run at the end of the file, too
    try:
        with _as_deckd(ext, run=lambda *a, **k: None):
            made = runpy.run_path(path, run_name="__main__")
    finally:
        deckd.Extension.run = run_was
    if not ext.tiles and not ext.pages:  # a file that made its own Extension
        ext = next((v for v in made.values() if isinstance(v, deckd.Extension) and (v.tiles or v.pages)), ext)
    if not ext.tiles and not ext.pages:
        raise ValueError(f"{path}: no tiles or pages")
    name = re.sub(r"[^a-z0-9-]+", "-", os.path.splitext(os.path.basename(path))[0].lower()).strip("-") or "mine"
    return Harness(ext, "test-" + name, settings)
