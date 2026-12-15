"""Keys for deckd, the Stream Deck program, written in Python as classes.

A key is a class: what it shows are its attributes (title, subtitle, icon, image, animation...), and what a press
does are its own: opens, link or copy for a tap that goes somewhere, on_press for a tap that runs your code, on_hold
for a one-second hold. A page is a class that holds its keys, in the order the deck shows them after BACK and the
page's title. deckd runs your file and talks to it in JSON on its standard input and output; this module does that.

    import deckd

    @deckd.tile                          # on home, where deckd's settings grid says "<extension>:hello"
    class Hello(deckd.Key):
        title = "HELLO"
        icon = "sparkle"
        def subtitle(self, deck):        # worked out each time the deck draws the key
            return f"{len(deck.waiting_chats)} CHATS WAIT"

    deckd.run()

Python 3.9 or later, and nothing else. A picture may be a file, an https address, PNG bytes (png() makes them from
pixels), or a Pillow image when Pillow is installed.
"""

from __future__ import annotations

import asyncio
import base64
import copy
import datetime
import hashlib
import inspect
import json
import os
import re
import struct
import subprocess
import sys
import threading
import time
import traceback
import zlib
from typing import Any, Callable, Iterable, Literal, Optional, TypedDict

__all__ = ["Key", "Page", "Animation", "Bar", "Deck", "Chat", "PullRequest", "tile", "page", "on_start", "every", "home",
           "run", "refresh", "settings", "log", "png", "Named", "LOADING", "SPECTRUM", "ICONS", "SDK_VERSION",
           "easel", "Easel", "EaselError", "EaselResponse", "Board", "Panel", "Patch", "Node", "Edge", "Mark",
           "Sample", "Metric", "Sketch", "sketch"]

PROTOCOL = 1
SDK_VERSION = "0.3.0"

# What a key may say about itself: how it looks, and what a press does.
LOOKS = ("title", "subtitle", "icon", "image", "animation", "answer", "style", "status", "dim", "spin", "hold_for", "refresh",
         "id", "progress", "reading", "bars", "warn_at", "alert_at", "colors", "levels", "segments", "peaks")
DOES = ("opens", "link", "copy", "chat", "on_press", "on_hold", "on_double_tap")
STYLES = {"button": "", "number": "count", "note": "label", "picture": "picture", "meter": "meter", "dial": "dial",
          "levels": "levels", "logo": "logo"}

# A gauge's progress while it cannot tell how far along it is: a stretch slides along the bar or arc, or travels round
# a button's edge.
LOADING = "loading"
# An equalizer's colours from the bottom up, green to red, for a gauge's colors.
SPECTRUM = ["#22b83a", "#9ccc1e", "#f2c21c", "#f07a1a", "#e8321e"]

# Sizes to draw pictures at, in deckd's pixels: a key is KEY square (a Stream Deck MK.2 shows it at half that), the
# picture place on a button ICON square, or ICON_WITH_LINE with a bottom line, and keys stand GAP apart, which a picture
# across several keys spans (block).
KEY, ICON, ICON_WITH_LINE, GAP = 144, 58, 46, 18


def block(wide: int, tall: int) -> tuple:
    """The size of a picture across wide x tall keys and the gaps between them, in pixels: (width, height)."""
    return (wide * KEY + (wide - 1) * GAP, tall * KEY + (tall - 1) * GAP)
_COLOR = re.compile(r"^#[0-9a-fA-F]{6}$")
STATUSES = {"idle": "", "your-turn": "turn", "decide": "decide", "busy": "work", "stuck": "stall", "done": "ok",
            "alert": "notice", "warning": "warn"}
# deckd's own icons by name (internal/render/icons; a test keeps the two the same). A key's icon may also be one of
# your own in ~/.config/deckd/icons, so a name not here is drawn if deckd finds it, and logged once with the nearest.
ICONS = (
    "app-window", "arrow-left", "arrow-square-out", "arrow-up-right", "book-open-text", "browsers",
    "caret-double-left", "caret-double-right", "caret-right", "chat-circle", "chat-circle-dots", "chat-circle-text",
    "chats-circle", "check-circle", "circle-notch", "clock-counter-clockwise", "cloud", "coffee", "copy",
    "dots-three-outline", "file-text", "folder-simple", "gear", "git-branch", "git-merge", "git-pull-request",
    "github-logo", "globe", "hand-grabbing", "hand-palm", "hash", "hourglass-medium", "key", "lifebuoy", "link",
    "list-checks", "lock-key", "microphone", "microphone-slash", "monitor-arrow-up", "notebook", "phone-x",
    "plus-circle", "question", "receipt", "robot", "shield-check", "slack-logo", "sparkle", "stack", "terminal",
    "terminal-window", "ticket", "users", "video-camera", "video-camera-slash", "warning", "x-circle",
)
_STATUS_OF = {lane: status for status, lane in STATUSES.items() if lane}  # the protocol's lane -> a key's status
_NAME = re.compile(r"^[a-z0-9][a-z0-9-]{0,31}$")
_INLINE = 48 << 10  # a picture this small goes in the message; a bigger one goes in a file
_PICTURE_FILE = re.compile(r"^[0-9a-f]{24}\.(png|gif|jpeg|svg)(\.\d+\.part)?$")  # what _picture writes, and nothing else
_HERE = os.path.dirname(os.path.abspath(sys.argv[0] if sys.argv and sys.argv[0] else "."))  # the extension's own folder
_PICTURE_KEEP = 24 * 3600  # seconds a picture file stays unused: one in use is touched each time it is sent


def log(*parts: Any) -> None:
    """Writes a line to deckd's log."""
    print(*parts, file=sys.stderr, flush=True)


_loop: Optional[asyncio.AbstractEventLoop] = None
_loop_lock = threading.Lock()


def _settle(got: Any) -> Any:
    """What a press, a hold, a start or an every gave back, awaited when it is async def: deckd waits for it to finish.
    Every coroutine runs on one event loop of the extension's own, so a client made in an async on_start still works
    in a press; asyncio.run made a loop each time, and closed it (customization review, E2)."""
    if not inspect.iscoroutine(got):
        return got
    global _loop
    with _loop_lock:
        if _loop is None:
            _loop = asyncio.new_event_loop()
            threading.Thread(target=_loop.run_forever, name="deckd-async", daemon=True).start()
    return asyncio.run_coroutine_threadsafe(got, _loop).result()


_ASYNC_OK = ("on_press", "on_hold", "on_double_tap")
_PAGE_EVENTS = ("on_show", "on_hide", "on_suspend", "on_resume")


def _check_not_async(owner: str, name: str, value: Any) -> None:
    """A look is read on every draw, so it cannot wait: an async def look would draw its coroutine, not its words."""
    if name not in _ASYNC_OK and inspect.iscoroutinefunction(value):
        raise TypeError(f"{owner}.{name}: a look is read on every draw and cannot be async def. Do slow work in "
                        f"on_press, on_start or a thread, keep the result, and return it here")


class Animation:
    """Pictures shown in turn, fps a second (1 to 120), looping: deckd plays them, so they move smoothly however slow
    the code that made them. Each picture is what a key's image may be."""

    def __init__(self, frames: Any, fps: int = 10) -> None:
        self.frames = list(frames)
        if not self.frames:
            raise ValueError("an animation needs frames")
        if not 1 <= fps <= 120:
            raise ValueError(f"fps {fps}: 1 to 120")
        self.fps = fps


def _share(v: Any, what: str, level: bool = False) -> float:
    """v as a share from 0 to 1. A little over 1 (rounding, a count past its total) is 1, and below 0 is 0; more than
    _OVER is refused with a hint, since it is most likely a percent (42 for 0.42). A level (a bar of a levels key) is a
    signal that may run over: any number outside is taken as the nearer end. Not a number (NaN) is 0."""
    if isinstance(v, bool) or not isinstance(v, (int, float)):
        raise TypeError(f"{what} {v!r}: a number from 0 to 1")
    v = float(v)
    if not level and v > _OVER:
        raise ValueError(f"{what} {v:g}: a share from 0 to 1, so {v:g}% is {v / 100:g}")
    return 0.0 if v != v else min(max(v, 0.0), 1.0)


_OVER = 1.05  # the most a share may be over 1 and still be taken as 1


class Bar:
    """One row of a meter: what it measures, how full it is from 0 to 1, the words in place of its percent, and its
    own status, which colours the row: "done" green, "warning" amber, "alert" red (else the key's colour)."""

    def __init__(self, label: str, progress: float, reading: Optional[str] = None, status: Optional[str] = None) -> None:
        if status is not None and status not in STATUSES:
            raise ValueError(f"Bar {label!r}: status {status!r} is one of {', '.join(STATUSES)}")
        self.label, self.progress, self.reading, self.status = label, _share(progress, f"Bar {label!r}: progress"), reading, status

    def _json(self) -> dict:
        row = {"label": _str(self.label), "progress": self.progress}  # a row at 0 still says 0%
        row.update(_drop({"reading": _str(self.reading), "lane": STATUSES[self.status] if self.status else ""}))
        return row


class Key:
    """A key. Subclass it and give it attributes, each a value or a method that works the value out:

        title, subtitle      its words (two lines at most) and its bottom line
        icon                 one of deckd's icons by name, such as "plus-circle"
        image                a picture where the icon would go: a path, an https address, PNG bytes or a Pillow image
        animation            Animation(frames, fps): pictures deckd plays where the icon would go
        style                "button" (the default), "number" (title set large), "note" (no box) or "picture" (an
                             image or animation across the whole key)
        status               the key's colour, which means a state: "idle" (the default), "your-turn", "decide",
                             "busy", "stuck", "done", "alert" or "warning"
        dim, spin            drawn at half brightness; its icon turning (something is running)
        progress             a gauge, from 0 to 1, or deckd.LOADING: a "meter" or "dial" fills to it, a "button"
                             draws it round its edge; deckd eases it from one value to the next
        reading              a meter's or dial's words set large in place of the percent, such as "1.2 GB"
        bars                 a meter's rows in place of its reading and bar, two at most: [deckd.Bar("TESTS", 0.7)]
        warn_at, alert_at    the gauge turns amber, then red, at or above these (0 to 1)
        colors               the gauge's own colours, "#rrggbb", empty to full (bottom to top on levels), blended:
                             one is its colour; deckd.SPECTRUM runs green to red, as an equalizer's
        levels               a "levels" key's bars, each from 0 to 1, left to right; repeat the key over a rectangle
                             of a layout to stretch them across those keys
        segments, peaks      levels: bars stacked of blocks, as an LED meter's; a cap at each bar's recent highest
        opens                a tap opens a page: a Page class, or one called with arguments, Week(city="north")
        link, copy           a tap opens an https address, or puts text on the clipboard
        on_press(self)       a tap runs this; it may return a word for the key, such as "ADDED"
        on_hold(self)        a one-second hold runs this: for anything that changes something
        hold_for             how long the hold takes, in seconds (1 when not given, 5 at most)
        refresh              draw the key again every so many seconds, for a key that shows time passing
        look(self)           a dict of the attributes above, for ones that change together

    A method may take deck as well as self, for what deckd sees: deck.chats, deck.waiting_chats, deck.pull_requests.
    A key inside a page reads the page's arguments as self.page.city. Key(title=..., on_press=...) makes a key without
    a class, for a page's keys() to return.
    """

    page: Any = None  # the page a key is on, set as the page is drawn

    def __init__(self, **attrs: Any) -> None:
        for name, value in attrs.items():
            _check_attr(type(self).__name__, name, LOOKS + DOES + ("look",))
            _check_not_async(type(self).__name__, name, value)
            setattr(self, name, value)
        taps = [n for n in ("opens", "link", "copy", "chat", "on_press") if n in attrs]
        if len(taps) > 1:
            raise TypeError(f"a tap does one thing, but this key has {' and '.join(taps)}")

    def __init_subclass__(cls, **kw: Any) -> None:
        super().__init_subclass__(**kw)
        for name in vars(cls):
            if not name.startswith("_"):
                _check_attr(cls.__name__, name, LOOKS + DOES + ("look", "page"))
                _check_not_async(cls.__name__, name, vars(cls)[name])
        taps = [n for n in ("opens", "link", "copy", "chat", "on_press") if n in vars(cls)]
        if len(taps) > 1:
            raise TypeError(f"{cls.__name__}: a tap does one thing, but it has {' and '.join(taps)}")


class Page:
    """A page of keys: its title, a line under it, and its keys, declared inside it as Key classes in the order the
    deck shows them after BACK and the title (deckd adds NEXT when they do not fit). title and subtitle may be
    methods; keys(self, deck) may return more keys, made with Key(...). Calling a page class with arguments,
    Week(city="north"), is that page for one thing: its methods read self.city.

    layout, three rows of five as the deck shows them, puts keys where you want them: its own Key classes,
    deckd.Back, deckd.Title, deckd.Blank for a key left empty, and None for a spot its other keys fill in order.
    stay = True keeps the page on show until a press leaves it (a dashboard, a timer), where a page goes home a minute
    after the last press. Use @deckd.page(on_call="yield") to let the host immediately switch to Meeting.
    Define on_show, on_suspend, on_resume and on_hide for work tied to that page's lifetime."""

    def __init__(self, **params: Any) -> None:
        for name, value in params.items():
            if not isinstance(value, (str, int, float, bool)) or name.startswith("_"):
                raise TypeError(f"{type(self).__name__}({name}=...): a page's arguments are words and numbers")
            setattr(self, name, value)
        self._params = dict(params)

    def __init_subclass__(cls, **kw: Any) -> None:
        super().__init_subclass__(**kw)
        for name, value in vars(cls).items():
            if not name.startswith("_") and not (isinstance(value, type) and issubclass(value, Key)):
                _check_attr(cls.__name__, name, ("title", "subtitle", "keys", "layout", "stay") + _PAGE_EVENTS)
                if name in _PAGE_EVENTS:
                    if not callable(value):
                        raise TypeError(f"{cls.__name__}.{name} must be a method")
                else:
                    _check_not_async(cls.__name__, name, value)


def _check_attr(owner: str, name: str, allowed: tuple) -> None:
    if name in allowed:
        return
    import difflib
    near = difflib.get_close_matches(name, allowed, n=1, cutoff=0.75)
    hint = f" Did you mean {near[0]}?" if near else f" Your own attributes and methods start with an underscore: _{name}."
    raise AttributeError(f"{owner}.{name}: not something it has.{hint} It may have {', '.join(allowed)}")


# Layouts


class Place:
    """One of deckd's own keys in a layout: deckd.Back and deckd.Title on a page, the home keys (deckd.Chats,
    deckd.Mic, deckd.More...) on home, deckd.Blank on either. deckd.Named("focus:timer") is any other home key, by
    the name deckd's settings grid gives it."""

    def __init__(self, name: str, on: str) -> None:
        self.name, self.on = name, on  # on: "page", "home" or "both"

    def __repr__(self) -> str:
        return f"deckd.Named({self.name!r})" if self.on == "home" and self.name not in _HOME_KEYS else f"<deckd {self.name}>"


Back, Title, Blank = Place("back", "page"), Place("title", "page"), Place("blank", "both")
_HOME_KEYS = ("chats", "allchats", "newchat", "aws", "commands", "plans", "prs", "usage", "slack", "browser", "mic",
              "camera", "more", "docs", "sites", "artifacts", "granola")
Chats, AllChats, NewChat, AWS, Commands, Plans, PRs, Usage, Slack, Browsers, Mic, Camera, More, Docs, Sites, \
    Artifacts, Granola = (Place(n, "home") for n in _HOME_KEYS)


def Named(name: str) -> Place:
    """A home key by the name deckd's settings grid gives it: another extension's tile ("focus:timer"), a link
    ("link:docs") or a script ("script:deploy")."""
    if not isinstance(name, str) or not name.strip():
        raise ValueError(f"Named({name!r}): a key's name in the grid, such as \"focus:timer\"")
    return Place(name, "home")


def _rows(what: str, rows: Any) -> list:
    """rows as lists, checked to be three rows of five, as the deck shows them."""
    if not isinstance(rows, (list, tuple)) or len(rows) != 3 or \
            any(not isinstance(r, (list, tuple)) or len(r) != 5 for r in rows):
        raise ValueError(f"{what}: a layout is 3 rows of 5 keys, as the deck shows them")
    return [list(r) for r in rows]


# What deckd sees


class Chat:
    """A Claude Code chat deckd sees."""

    def __init__(self, d: dict) -> None:
        self.id: str = d.get("id", "")  # the chat's own id, which stays as long as the chat
        self.name: str = d.get("name", "")
        self.state: str = d.get("state", "")  # what it waits for or does: ANSWER?, YOUR TURN, WORKING...
        self.lane: str = d.get("lane", "")
        # status is the lane in the names keys take (your-turn, decide, busy, stuck, done, alert, warning, idle), so
        # a key can say status = chat.status; lane keeps the protocol's own.
        self.status: str = _STATUS_OF.get(self.lane, "idle")
        self.waiting: bool = self.lane in ("turn", "decide")  # it waits on you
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


class Command:
    """A command a chat offered you (a line of its reply starting with "! "), as COMMANDS lists it."""

    def __init__(self, d: dict) -> None:
        self.id: str = d.get("id", "")  # the same while the chat offers it
        self.chat: str = d.get("chat", "")  # the chat's id
        self.kind: str = d.get("kind", "")  # merge, apply, approve, deploy, release, sso, script, command, deployment or batch (docs/protocol.md)
        self.verb: str = d.get("verb", "")  # what deckd's key says it does: MERGE, APPLY, RUN...
        self.text: str = d.get("text", "")  # the command, without the "! "
        self.ready: bool = d.get("ready", False)  # deckd's checks pass: a hold on its key would run it now
        self.why: str = d.get("why", "")  # when not ready, what stops it: NEEDS A REVIEW...

    def __repr__(self) -> str:
        return f"Command({self.verb!r}, {self.text!r})"


class Limits:
    """How much of Claude's limits is used, in percent. None for a limit not read yet, or whose reset time has
    passed (until new figures come), as on deckd's own key."""

    def __init__(self, d: dict) -> None:
        self.five_hour: Optional[int] = d.get("fiveHour")
        self.five_hour_resets: Optional[datetime.datetime] = _time(d.get("fiveHourResets"))
        self.week: Optional[int] = d.get("week")
        self.week_resets: Optional[datetime.datetime] = _time(d.get("weekResets"))


class AWSSignIn:
    """The AWS sign-in."""

    def __init__(self, d: dict) -> None:
        self.signed_in: bool = d.get("signedIn", False)
        self.until: Optional[datetime.datetime] = _time(d.get("until"))  # when the sign-in ends
        self.unsure: bool = d.get("unsure", False)  # it ended, and AWS could not be asked whether it still works


class Call:
    """The Zoom, Meet or Teams call you are in, as deckd reads it."""

    def __init__(self, d: dict) -> None:
        self.app: str = d.get("app", "")  # zoom, meet or teams; "" when there is no call
        self.in_call: bool = d.get("inCall", False)  # in the call itself, not a waiting room
        self.link: str = d.get("link", "")  # meet and teams: the call page's address
        self.mic: str = d.get("mic", "")  # on or off; "" when deckd cannot tell
        self.camera: str = d.get("camera", "")  # likewise
        self.hand: str = d.get("hand", "")  # up or down; "" when the call shows no hand
        self.sharing: str = d.get("sharing", "")  # zoom: on or off; "" when deckd cannot tell
        self.can_leave: bool = d.get("canLeave", False)
        self.since: Optional[datetime.datetime] = _time(d.get("since"))
        self.problem: str = d.get("problem", "")  # what keeps deckd from reading it: ASKING, ACCESSIBILITY, ALLOW, NO MENU or FAILED


class GranolaApp:
    """The Granola meeting notes app."""

    def __init__(self, d: dict) -> None:
        self.installed: bool = d.get("installed", False)
        self.can_tell: bool = d.get("canTell", False)  # this Mac can say whether it records (macOS 14.2 and later)
        self.recording: bool = d.get("recording", False)
        self.since: Optional[datetime.datetime] = _time(d.get("since"))


class SlackApp:
    """The Slack app."""

    def __init__(self, d: dict) -> None:
        self.running: bool = d.get("running", False)
        self.badge: str = d.get("badge", "")  # its Dock badge: a count, "•", or "" for none


class DockBadge:
    """What an app shows on its Dock icon. deckd reads it for the apps it has keys for: the settings' apps and
    app:<name> keys."""

    def __init__(self, d: dict) -> None:
        self.running: bool = d.get("running", False)
        self.label: str = d.get("label", "")  # a count, "•", or "" for none

    @property
    def count(self) -> int:
        """The badge's number: 0 for none or a dot."""
        return int(self.label) if self.label.isascii() and self.label.isdigit() else 0


class Tab:
    """A browser tab deckd sees."""

    def __init__(self, d: dict) -> None:
        self.browser: str = d.get("browser", "")  # as deckd's settings name it: Dia, Google Chrome...
        self.id: str = d.get("id", "")
        self.title: str = d.get("title", "")
        self.link: str = d.get("link", "")
        self.front: bool = d.get("front", False)  # the tab you are looking at
        self.pinned: bool = d.get("pinned", False)

    def __repr__(self) -> str:
        return f"Tab({self.browser!r}, {self.title!r})"


class Meeting:
    """One of the next day's meetings from deckd's calendar feed, declined ones left out."""

    def __init__(self, d: dict) -> None:
        self.title: str = d.get("title", "")
        self.start: Optional[datetime.datetime] = _time(d.get("start"))
        self.end: Optional[datetime.datetime] = _time(d.get("end"))
        self.link: str = d.get("link", "")  # its Meet, Zoom or Teams link

    def __repr__(self) -> str:
        return f"Meeting({self.title!r})"


class Mac:
    """The Mac's own microphone and sleep."""

    def __init__(self, d: dict) -> None:
        self.mic_known: bool = d.get("micKnown", False)  # the microphone's level has been read
        self.mic_muted: bool = d.get("micMuted", False)  # its level is zero: no app hears you
        self.awake_until: Optional[datetime.datetime] = _time(d.get("awakeUntil"))  # kept awake until then


# What a Deck subscribes to: everything deckd has.
_SUBSCRIBE = ["chats", "pullRequests", "commands", "usage", "aws", "call", "granola", "slack", "badges", "tabs",
              "meetings", "mac"]


class Deck:
    """What a key may read of what deckd sees, the same values deckd's own keys are drawn from: the chats, the pull
    requests, the commands chats offered, Claude's use, the AWS sign-in, the call, Granola, Slack, the browser tabs,
    the day's meetings, the Mac, and the page on show."""

    def __init__(self, d: Optional[dict] = None) -> None:
        d = d or {}
        self.page: str = d.get("page", "home")
        self.chats = [Chat(c) for c in d.get("chats") or []]
        self.waiting_chats = [c for c in self.chats if c.waiting]
        self.pull_requests = [PullRequest(p) for p in d.get("pullRequests") or []]
        self.commands = [Command(c) for c in d.get("commands") or []]
        self.usage = Limits(d.get("usage") or {})
        self.aws = AWSSignIn(d.get("aws") or {})
        self.call = Call(d.get("call") or {})
        self.granola = GranolaApp(d.get("granola") or {})
        self.slack = SlackApp(d.get("slack") or {})
        self.badges = {app: DockBadge(b) for app, b in (d.get("badges") or {}).items()}  # by the app's name
        self.tabs = [Tab(t) for t in d.get("tabs") or []]
        self.meetings = [Meeting(m) for m in d.get("meetings") or []]
        self.mac = Mac(d.get("mac") or {})


# Easel. The SDK uses the same JSON fields as the CLI and the assistant tools.
# Rendering, board ownership and the final decision to show a board live in deckd.


class _Sample(TypedDict):
    values: list[float]
    at: str  # RFC 3339 time of the most recent observation


class Sample(_Sample, total=False):
    unit: str
    label: str


class _Metric(TypedDict):
    profile: str
    region: str
    namespace: str
    name: str
    stat: Literal["Average", "Sum", "Minimum", "Maximum", "SampleCount"]


class Metric(_Metric, total=False):
    dimensions: dict[str, str]


class _Mark(TypedDict):
    op: str
    points: list[int]


class Mark(_Mark, total=False):
    color: str
    width: int
    text: str


_Edge = TypedDict("_Edge", {"from": str, "to": str})


class Edge(_Edge, total=False):
    label: str


class _Content(TypedDict, total=False):
    state: Literal["idle", "active", "done", "blocked", "warning"]
    value: str
    sample: Sample
    metric: Metric
    icon: str
    detail: str
    child: Panel


class _Node(TypedDict):
    label: str


class Node(_Content, _Node, total=False):
    id: str
    x: int
    y: int


class _Patch(TypedDict):
    path: list[str]


class Patch(_Content, _Patch, total=False):
    revision: int
    label: str
    trace: list[str]


class _Drawing(TypedDict, total=False):
    kind: Literal["auto", "plan", "flow", "system", "list", "metro", "orbit", "spotlight", "waterfall",
                  "compare", "trend", "skyline", "sketch"]
    ink: list[Mark]
    nodes: list[Node]
    edges: list[Edge]
    trace: list[str]


class Panel(_Drawing):
    title: str


class _Board(Panel):
    id: str


class Board(_Board, total=False):
    purpose: str


class _Response(TypedDict):
    ok: bool
    connected: bool
    ready: bool
    visible: bool


class EaselResponse(_Response, total=False):
    disposition: Literal["visible", "waiting_for_home", "library_only", "dismissed", "unavailable"]
    queued: bool
    id: str
    revision: int
    scene: str
    advice: str
    reason: str
    mode: str
    cursor: int
    selection: list[str]
    changed: bool
    columns: int
    rows: int
    error: str


class Sketch:
    """Chain marks on a 100 × 40 canvas and bind 5 × 2 physical key cells to nodes.
    build() returns an independent snapshot for ** expansion into a Board or child Panel.
    """

    def __init__(self) -> None:
        self._ink: list[Mark] = []
        self._nodes: list[Node] = []

    def mark(self, op: str, points: Iterable[int], color: str = "", text: str = "",
             width: Optional[int] = None) -> Sketch:
        """Append a raw ink operation. deckd validates the full composition at render or draw."""
        coords = list(points)
        if not all(type(p) is int for p in coords):
            raise TypeError("sketch coordinates must be integers")
        if width is not None and (type(width) is not int or not 1 <= width <= 6):
            raise ValueError("a stroke needs a width of 1–6 pixels")
        mark: Mark = {"op": op, "points": coords}
        if color:
            mark["color"] = color
        if text:
            mark["text"] = text
        if width is not None:
            mark["width"] = width
        self._ink.append(mark)
        return self

    def line(self, x1: int, y1: int, x2: int, y2: int, color: str = "", width: Optional[int] = None) -> Sketch:
        return self.mark("line", [x1, y1, x2, y2], color, width=width)

    def arrow(self, x1: int, y1: int, x2: int, y2: int, color: str = "", width: Optional[int] = None) -> Sketch:
        return self.mark("arrow", [x1, y1, x2, y2], color, width=width)

    def rect(self, x1: int, y1: int, x2: int, y2: int, color: str = "", width: Optional[int] = None) -> Sketch:
        return self.mark("rect", [x1, y1, x2, y2], color, width=width)

    def box(self, x1: int, y1: int, x2: int, y2: int, color: str = "") -> Sketch:
        return self.mark("box", [x1, y1, x2, y2], color)

    def circle(self, x: int, y: int, radius: int, color: str = "", width: Optional[int] = None) -> Sketch:
        return self.mark("circle", [x, y, radius], color, width=width)

    def dot(self, x: int, y: int, radius: int, color: str = "") -> Sketch:
        return self.mark("dot", [x, y, radius], color)

    def path(self, points: Iterable[int], color: str = "", width: Optional[int] = None) -> Sketch:
        return self.mark("path", points, color, width=width)

    def polygon(self, points: Iterable[int], color: str = "") -> Sketch:
        return self.mark("polygon", points, color)

    def curve(self, x1: int, y1: int, cx1: int, cy1: int, cx2: int, cy2: int, x2: int, y2: int,
              color: str = "", width: Optional[int] = None) -> Sketch:
        return self.mark("curve", [x1, y1, cx1, cy1, cx2, cy2, x2, y2], color, width=width)

    def arc(self, x: int, y: int, radius: int, start: int, sweep: int,
            color: str = "", width: Optional[int] = None) -> Sketch:
        """Degrees run clockwise from three o'clock."""
        return self.mark("arc", [x, y, radius, start, sweep], color, width=width)

    def text(self, x: int, y: int, text: str, color: str = "") -> Sketch:
        return self.mark("text", [x, y], color, text)

    def value(self, x: int, y: int, node_id: str, color: str = "") -> Sketch:
        """Show a node's value as it changes, without having to redraw the artwork."""
        return self.mark("value", [x, y], color, node_id)

    def badge(self, x: int, y: int, text: str, color: str = "") -> Sketch:
        return self.mark("badge", [x, y], color, text)

    def glyph(self, x: int, y: int, icon: str, color: str = "") -> Sketch:
        return self.mark("glyph", [x, y], color, icon)

    def station(self, x: int, y: int, color: str = "") -> Sketch:
        return self.mark("station", [x, y], color)

    def hotspot(self, x: int, y: int, node: Node) -> Sketch:
        """Give a physical key a detail, live reading or child panel. A tap only navigates."""
        if type(x) is not int or type(y) is not int or not (0 <= x < 5 and 0 <= y < 2):
            raise ValueError("a hotspot needs a column 0–4 and a row 0–1")
        if any(n["x"] == x and n["y"] == y for n in self._nodes):
            raise ValueError("use a different key for each hotspot (x=0..4, y=0..1)")
        self._nodes.append({**copy.deepcopy(node), "x": x, "y": y})
        return self

    def build(self) -> _Drawing:
        return {"kind": "sketch", "ink": copy.deepcopy(self._ink), "nodes": copy.deepcopy(self._nodes)}


def sketch() -> Sketch:
    """Start an empty freehand drawing."""
    return Sketch()


class EaselError(RuntimeError):
    """The host rejected a request or could not run. response holds any structured reply."""

    def __init__(self, message: str, response: Optional[EaselResponse] = None) -> None:
        super().__init__(message)
        self.response = response


class Easel:
    """Local client. Pass board data on stdin, never through a shell or an extension's protocol stdout."""

    def __init__(self, executable: Optional[str] = None) -> None:
        self._executable = executable
        self._capabilities: Optional[frozenset[str]] = None

    def _execute(self, verb: str, data: object, timeout: int) -> subprocess.CompletedProcess:
        if verb == "rpc" and self._capabilities is not None and "easelV1" not in self._capabilities:
            raise EaselError("This host does not advertise easelV1. Update deckd to use Easel.")
        executable = self._executable or os.environ.get("DECKD_BIN") or "~/.deckd/bin/deckd"
        raw = json.dumps(data, ensure_ascii=False, allow_nan=False, separators=(",", ":")).encode("utf-8")
        if len(raw) > 32 << 10:
            raise ValueError("Easel messages must fit in 32 KiB")
        try:
            return subprocess.run([os.path.expanduser(executable), "easel", verb], input=raw,
                                  capture_output=True, timeout=timeout)
        except subprocess.TimeoutExpired as exc:
            raise EaselError("Easel timed out. Check status before retrying a write.") from exc
        except OSError as exc:
            raise EaselError("Cannot start deckd. Check DECKD_BIN or install the local CLI.") from exc

    def _rpc(self, op: str, *, timeout: int = 5, **payload: Any) -> EaselResponse:
        result = self._execute("rpc", {"op": op, **payload}, timeout)
        try:
            response = json.loads(result.stdout)
        except ValueError as exc:
            raise EaselError("Expected an Easel JSON response. Check the deckd version.") from exc
        if not isinstance(response, dict) or not isinstance(response.get("ok"), bool):
            raise EaselError("Malformed Easel response")
        if result.returncode or not response["ok"]:
            raise EaselError(response.get("error") or response.get("reason") or "deckd rejected the Easel request", response)
        return response

    def status(self, id: str = "") -> EaselResponse:
        """Check readiness, optionally including one board's disposition and selected path."""
        return self._rpc("status", **({"id": id} if id else {}))

    def draw(self, board: Board) -> EaselResponse:
        """Publish or replace a board. Inspect visible before announcing that it is on the keys."""
        if "source" in board:
            raise ValueError("deckd supplies the board source")
        return self._rpc("draw", board=board)

    def patch(self, id: str, patch: Patch) -> EaselResponse:
        """Change a node or a trace. Use the last revision to guard against conflicting updates."""
        return self._rpc("patch", id=id, patch=patch)

    def follow(self, id: str, after: int, seconds: int = 8) -> EaselResponse:
        """Wait once for navigation. A tap never requests an external action."""
        if type(after) is not int or after < 0 or type(seconds) is not int or not 1 <= seconds <= 15:
            raise ValueError("use a nonnegative cursor and a wait of 1 to 15 whole seconds")
        return self._rpc("follow", id=id, after=after, seconds=seconds, timeout=seconds + 5)

    def clear(self, id: str) -> EaselResponse:
        """Remove one board by ID."""
        return self._rpc("clear", id=id)

    def render(self, board: Board) -> bytes:
        """Return a PNG of the drawing rows offline, without publishing or querying a metric."""
        if "source" in board:
            raise ValueError("deckd supplies the board source")
        result = self._execute("render", board, 10)
        if result.returncode or not result.stdout.startswith(b"\x89PNG\r\n\x1a\n"):
            error = result.stderr.decode("utf-8", errors="replace").strip()
            raise EaselError(error[:256] or "deckd did not return a PNG")
        return result.stdout



# Pictures


def png(width: int, height: int, pixels: Any) -> bytes:
    """PNG bytes of a picture width x height from its pixels: bytes of R, G, B, A row by row, or a sequence of
    (r, g, b, a) tuples. Enough to draw a picture in plain Python."""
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
    """The tiles and pages of one extension, and its conversation with deckd. The module's tile, page, on_start, run
    and refresh use one made for you."""

    def __init__(self) -> None:
        self.tiles: dict = {}  # name -> Key class
        self._more: list = []  # the tiles MORE lists
        self._replaces: dict = {}  # tile -> the home key whose spot it takes
        self.pages: dict = {}  # name -> Page class
        self._policies: dict = {}
        self.capabilities: frozenset[str] = frozenset()
        self.easel = Easel()
        self.settings: dict = {}  # this extension's settings, from deckd's settings file
        self.name = ""  # its name in deckd's settings: the prefix of its tiles in the grid
        self._starts: list = []
        self._every: list = []  # (seconds, function) from every()
        self._icons_noted: set = set()  # icon names not deckd's, logged once each
        self._page_keys: dict = {}  # (page, its id) -> its key classes' instances, kept while the page is open
        self._lock = threading.RLock()
        self._out: Any = sys.stdout
        self._version = ""
        self._deck = Deck()
        self._sent: dict = {}  # what was last sent for each tile and page
        self._open: dict = {}  # (page, id) -> instance for each page on show
        self._suspended: dict = {}  # retain instances without refreshing keys or accepting presses
        self._made: dict = {}  # tile name -> its Key, made once
        self._handlers: dict = {}  # key id -> (on press, on hold), from what was drawn last
        self._due: dict = {}  # what to draw again -> when
        self._cache = ""
        self._home: Optional[list] = None  # home's rows as given to home(), resolved for the manifest
        self._running = False
        self._stopped = threading.Event()

    # Declaring

    def tile(self, cls: Any = None, *, name: str = "", more: bool = False,
             replaces: Optional["Place"] = None) -> Any:
        """Makes a Key class a tile: a key on home, where deckd's settings grid names it "<extension>:<name>". Its
        name is the class's, in lower case with dashes (FocusTimer is focus-timer), unless name says.
        @deckd.tile(more=True) lists it on MORE too, after MORE's own keys: a key that needs no spot on home.
        @deckd.tile(replaces=deckd.Plans) puts it in the spot of one of deckd's keys on the home deckd lays out, with
        no grid in your settings (deckd.Blank: the first empty spot)."""
        if replaces is not None and not (isinstance(replaces, Place) and replaces.on in ("home", "both")):
            raise TypeError("replaces is one of deckd's home keys, such as deckd.Plans, or deckd.Blank")

        def add(c: Any) -> Any:
            if not (isinstance(c, type) and issubclass(c, Key)):
                raise TypeError("@tile goes on a class made from deckd.Key")
            n = self._new_name(name or c.__name__, self.tiles)
            self.tiles[n] = c
            if more:
                self._more.append(n)
            if replaces is not None:
                self._replaces[n] = replaces.name
            return c
        return add(cls) if cls is not None else add

    def page(self, cls: Any = None, *, name: str = "", on_call: Optional[Literal["yield"]] = None) -> Any:
        """Register a Page. on_call="yield" asks the host to give the keys to an active call."""
        if on_call is not None and on_call != "yield":
            raise ValueError("on_call must be 'yield' or omitted")

        def add(c: Any) -> Any:
            if not (isinstance(c, type) and issubclass(c, Page)):
                raise TypeError("@page goes on a class made from deckd.Page")
            n = self._new_name(name or c.__name__, self.pages)
            c._deckd_layout = self._page_layout(c)
            self.pages[n] = c
            if on_call is not None:
                self._policies[n] = {"onCall": on_call}
            c._deckd_name = n
            return c
        return add(cls) if cls is not None else add

    def home(self, rows: Any) -> None:
        """Lays home out in code: three rows of five, as the deck shows them, of deckd's own keys (deckd.Chats,
        deckd.Mic...), this extension's tiles by their classes, deckd.Named("focus:timer") for any other key, and None
        for a key left empty. deckd's settings win when they lay home out too."""
        out = []
        for row in _rows("home", rows):
            for v in row:
                ok = v is None or (isinstance(v, Place) and v.on in ("home", "both")) or \
                    (isinstance(v, type) and v in self.tiles.values())
                if not ok:
                    raise TypeError(f"home: {v!r} is not one of deckd's home keys, a tile of this extension "
                                    "(@deckd.tile), deckd.Named(...) or None")
            out.append(row)
        self._home = out

    def _page_layout(self, c: Any) -> Optional[list]:
        """A page class's layout as deckd's names, checked: its own keys, Back, Title, Blank and None."""
        rows = vars(c).get("layout")
        if rows is None:
            return None
        keys = {m: self._new_name(m.__name__, {}) for m in vars(c).values() if isinstance(m, type) and issubclass(m, Key)}
        out = []
        for row in _rows(f"{c.__name__}.layout", rows):
            line = []
            for v in row:
                if v is None:
                    line.append("")
                elif isinstance(v, Place) and v.on in ("page", "both"):
                    line.append(v.name)
                elif isinstance(v, type) and v in keys:
                    line.append(keys[v])
                else:
                    raise TypeError(f"{c.__name__}.layout: {v!r} is not one of its keys, deckd.Back, deckd.Title, "
                                    "deckd.Blank or None")
            out.append(line)
        return out

    def _layouts(self) -> dict:
        """The layouts for deckd's manifest: home's, with this extension's tiles by their names in the grid, and its
        pages'."""
        out = {}
        if self._home:
            names = {c: n for n, c in self.tiles.items()}
            out["home"] = [["blank" if v is None else v.name if isinstance(v, Place) else f"{self.name}:{names[v]}"
                            for v in row] for row in self._home]
        for n, c in self.pages.items():
            if getattr(c, "_deckd_layout", None):
                out[n] = c._deckd_layout
        return out

    def on_start(self, fn: Callable) -> Callable:
        """Runs fn() once deckd has started the extension and its settings are known, before any key is drawn."""
        self._starts.append(fn)
        return fn

    def every(self, seconds: float) -> Callable:
        """@deckd.every(60) runs the function on a thread of its own every 60 seconds from when deckd starts the
        extension, then draws the keys again: for data from elsewhere, kept for the looks to return. It may be async
        def. One that fails is logged, and runs again at its next time."""
        if not isinstance(seconds, (int, float)) or seconds < 1:
            raise ValueError(f"every({seconds!r}): once a second at most")

        def add(fn: Callable) -> Callable:
            self._every.append((float(seconds), fn))
            return fn
        return add

    def _run_every(self, seconds: float, fn: Callable) -> None:
        while True:
            try:
                _settle(fn())
            except Exception:
                log(f"every {getattr(fn, '__name__', fn)} failed:\n{traceback.format_exc()}")
            self.refresh()
            if self._stopped.wait(seconds):
                return

    def _new_name(self, raw: str, taken: dict) -> str:
        n = re.sub(r"(?<=[a-z0-9])(?=[A-Z])", "-", raw).replace("_", "-").lower()
        if not _NAME.match(n):
            raise ValueError(f"{raw!r}: a name is letters, digits and dashes, 32 at most")
        if n in taken:
            raise ValueError(f"{n!r} is named twice")
        return n

    # Running

    def run(self, *, version: str = "", stdin: Any = None, stdout: Any = None) -> None:
        """Runs the extension until deckd stops it. Standard output is deckd's alone from here: print() writes to
        standard error, which deckd keeps in its log."""
        if stdin is None and "DECKD_PROTOCOL" not in os.environ:  # run by hand: say what it is, and how deckd runs it
            print(self._by_hand(), file=sys.stderr)
            return
        if stdout is None:
            stdout, sys.stdout = sys.stdout, sys.stderr
        self._out, self._version = stdout, version
        threading.Thread(target=self._timer, daemon=True).start()
        for line in stdin or sys.stdin:
            if line.strip():
                try:
                    msg = json.loads(line)
                except ValueError:
                    log("deckd sent a line that is not JSON")
                    continue
                self._handle(msg)
        self._end_pages()
        self._stopped.set()

    def _note_icon(self, key_id: str, icon: Any) -> None:
        """Logs an icon name that is not deckd's, once, with the nearest of deckd's: it may be one of yours."""
        if not icon or icon in ICONS or icon in self._icons_noted:
            return
        self._icons_noted.add(icon)
        import difflib
        near = difflib.get_close_matches(str(icon), ICONS, n=1, cutoff=0.6)
        hint = f" Did you mean {near[0]}?" if near else ""
        log(f"{key_id}: icon {icon!r} is not one of deckd's; it shows if it is one of yours in ~/.config/deckd/icons.{hint}")

    def _by_hand(self) -> str:
        script = os.path.abspath(sys.argv[0]) if sys.argv and sys.argv[0] else "your-file.py"
        name = _extension_name(os.path.splitext(os.path.basename(script))[0])
        tiles = ", ".join(f"{name}:{t}" for t in self.tiles) or "none"
        pages = ", ".join(self.pages) or "none"
        command = json.dumps({"command": [_stable_program(sys.executable, "python3"), script]})
        return (f"{os.path.basename(script)} is a deckd extension; deckd runs it. In ~/.config/deckd/config.json:\n"
                f'  "extensions": {{"{name}": {command}}}\n'
                f"Tiles: {tiles}. Pages: {pages}.")

    def refresh(self) -> None:
        """Draws every tile and every page on show again now: call it from a thread of your own when your data
        changes."""
        if self._running:
            with self._lock:
                self._draw_all()

    def _handle(self, msg: dict) -> None:
        method, params, mid = msg.get("method"), msg.get("params") or {}, msg.get("id")
        if method == "initialize":
            self.name = params.get("name", "")
            self.capabilities = frozenset(params.get("capabilities") or ())
            self.easel._capabilities = self.capabilities
            needs_lifecycle = any(hasattr(c, event) for c in self.pages.values()
                                  for event in ("on_suspend", "on_resume"))
            lifecycle = needs_lifecycle or bool(self._policies) or any(
                hasattr(c, event) for c in self.pages.values() for event in ("on_show", "on_hide"))
            for requested, feature in ((self._policies, "pagePolicies"), (needs_lifecycle, "pageLifecycle")):
                if requested and feature not in self.capabilities:
                    self._write({"jsonrpc": "2.0", "id": mid, "error": {
                        "code": -32602, "message": f"Update deckd to use {feature} with this extension."}})
                    return
            self.settings.clear()
            self.settings.update(params.get("settings") or {})
            self._cache = os.path.join(os.path.expanduser("~"), ".deckd", "extensions", self.name or "extension")
            _tidy_pictures(self._cache)
            self._tidied = time.time()
            self._reply(mid, _drop({"protocol": PROTOCOL, "version": self._version, "sdkVersion": SDK_VERSION,
                                    "tiles": list(self.tiles), "pagePolicies": self._policies,
                                    "pageLifecycle": "pageLifecycle" in self.capabilities and lifecycle,
                                    "more": self._more, "replaces": self._replaces,
                                    "pages": list(self.pages),
                                    "actions": [{"kind": "press", "effect": "go"}, {"kind": "hold", "effect": "do"},
                                                {"kind": "doubletap", "effect": "go"}],
                                    "subscribe": _SUBSCRIBE, "layouts": self._layouts()}))
        elif method == "initialized":
            with self._lock:
                for fn in self._starts:
                    try:
                        _settle(fn())
                    except Exception:
                        log(f"on_start {getattr(fn, '__name__', fn)} failed:\n{traceback.format_exc()}")
                self._running = True
                self._draw_all()
            for seconds, fn in self._every:
                threading.Thread(target=self._run_every, args=(seconds, fn), daemon=True).start()
        elif method == "state":
            with self._lock:
                self._deck = Deck(params)
                self._draw_all()
        elif method in ("page/open", "page/close", "page/suspend", "page/resume"):
            self._page_event(method, params)
        elif method == "action/run":
            threading.Thread(target=self._press, args=(mid, params), daemon=True).start()
        elif method == "shutdown":
            self._end_pages()
            self._reply(mid, None)

    def _end_pages(self) -> None:
        self._running = False
        for page, page_id in [*self._open, *self._suspended]:
            self._page_event("page/close", {"page": page, "id": page_id, "reason": "shutdown"})

    def _page_event(self, method: str, params: dict) -> None:
        name, page_id = where = (params.get("page", ""), params.get("id", ""))
        cls = self.pages.get(name)
        if cls is None:
            return
        showing = method in ("page/open", "page/resume")
        with self._lock:
            if showing:
                if where in self._open:
                    # A repeated open asks us to resend even an unchanged page.
                    self._draw_page(*where, force=True)
                    return
                pg = self._suspended.pop(where, None)
                event = "on_resume" if pg is not None else "on_show"
                if pg is None:
                    try:
                        pg = cls(**(json.loads(page_id) if page_id else {}))
                    except Exception:
                        self._page_failed(name, page_id, True)
                        return
            else:
                pg = self._open.pop(where, None)
                suspend = method == "page/suspend"
                if pg is None and not suspend:
                    pg = self._suspended.pop(where, None)
                if pg is None:
                    if not suspend:
                        self._forget_page(*where)
                    return
                if suspend:
                    self._suspended[where] = pg
                self._forget_page(*where, keep_keys=suspend)
                event = "on_suspend" if suspend else "on_hide"
        # Run callbacks outside the refresh lock. An async handler runs on
        # the shared event loop and can itself call refresh().
        handler = getattr(pg, event, None)
        if callable(handler):
            try:
                args = inspect.signature(handler).parameters
                if "reason" in args:
                    kw = {"reason": params.get("reason", "")}
                    if "deck" in args:
                        kw["deck"] = self._deck
                    _settle(handler(**kw))
                else:
                    _settle(_call(handler, self._deck))
            except Exception:
                log(f"{name}.{event} failed:\n{traceback.format_exc()}")
        if showing:
            with self._lock:
                self._open[where] = pg
                self._draw_page(*where, force=True)

    def _press(self, mid: Any, params: dict) -> None:
        kind, key_id = params.get("kind", ""), params.get("id", "")
        if params.get("dryRun"):
            self._reply(mid, {"ok": True, "word": "DRY RUN"})  # deckd's preview: nothing of yours runs
            return
        with self._lock:
            pair = self._handlers.get(key_id)
        which = {"press": 0, "hold": 1, "doubletap": 2}.get(kind)
        fn = pair[which] if pair and which is not None else None
        if fn is None:
            self._reply(mid, {"ok": False, "word": "GONE"})  # the key changed under the press
            return
        try:
            got = _settle(_call(fn, self._deck))  # with deck when the handler asks for it, as looks are
            self._reply(mid, _drop({"ok": True, "word": got if isinstance(got, str) else ""}, keep=("ok",)))
        except Exception:
            log(f"{key_id}: the press failed:\n{traceback.format_exc()}")
            self._reply(mid, {"ok": False, "word": "FAILED"})
        with self._lock:
            self._draw_all()  # what a press did may change what the keys show

    def _timer(self) -> None:
        while not self._stopped.wait(0.25):
            now = time.monotonic()
            with self._lock:
                if self._running:
                    for what, when in list(self._due.items()):
                        if when <= now:
                            if what[0] == "tile":
                                self._draw_tile(what[1])
                            elif (what[1], what[2]) in self._open:
                                self._draw_page(what[1], what[2])
                            else:
                                self._due.pop(what, None)

    # Drawing

    def _draw_all(self) -> None:
        for name in self.tiles:
            self._draw_tile(name)
        for page_name, page_id in list(self._open):
            self._draw_page(page_name, page_id)

    def _draw_tile(self, name: str) -> None:
        self._due.pop(("tile", name), None)
        try:
            key = self._made.get(name) or self._made.setdefault(name, self.tiles[name]())
            keys = [self._key_json(key, name, ("tile", name))]
        except Exception:
            log(f"tile {name} failed:\n{traceback.format_exc()}")
            keys = [{"face": {"kind": "label", "words": "TILE FAILED", "state": name.upper(), "lane": "notice"},
                     "id": f"{name}:failed"}]
        self._send_if_new(("tile", name), "tiles/set", {"tile": name, "keys": keys})

    def _draw_page(self, name: str, page_id: str, force: bool = False) -> None:
        cls = self.pages.get(name)
        if cls is None:
            return
        where = ("page", name, page_id)
        self._due.pop(where, None)
        try:
            pg = self._open[(name, page_id)]
            keys = []
            made = self._page_keys.setdefault((name, page_id), {})  # kept, as a tile is, till the page closes
            for member in vars(cls).values():
                if isinstance(member, type) and issubclass(member, Key):
                    k = made.get(member)
                    if k is None:
                        k = made[member] = member()
                    k.page = pg
                    keys.append((k, f"{name}/{self._new_name(member.__name__, {})}"))
            extra = _call(getattr(pg, "keys"), self._deck) if hasattr(pg, "keys") else []
            used = {key_id for _, key_id in keys}  # the page's own keys' ids, and each one given since
            for k in extra or []:
                if not isinstance(k, Key):
                    raise TypeError(f"{name}.keys() returned {type(k).__name__}: keys are made with deckd.Key(...)")
                k.page = pg
                # Named by its id, else its title, as TypeScript and Go name them: by place, "merges/0" became another
                # PR's key when the list changed, and a hold there ran that PR's handler (customization review, E1).
                # A name taken, by the page's own key or an earlier one, gets -2, -3: never another key's handlers.
                base = f"{name}/{str(_value(k, 'id', self._deck) or '') or _slug(_value(k, 'title', self._deck))}"
                key_id, n = base, 1
                while key_id in used:
                    n += 1
                    key_id = f"{base}-{n}"
                used.add(key_id)
                keys.append((k, key_id))
            params = _drop({"page": name, "id": page_id, "title": _text(pg, "title", self._deck) or name.upper(),
                            "state": _text(pg, "subtitle", self._deck),
                            "stay": bool(_value(pg, "stay", self._deck)) or None})
            params["keys"] = [self._key_json(k, key_id, where) for k, key_id in keys]
        except Exception:
            self._page_failed(name, page_id, force)
            return
        self._send_if_new(where, "page/set", params, force)

    def _page_failed(self, name: str, page_id: str, force: bool) -> None:
        log(f"page {name} failed:\n{traceback.format_exc()}")
        params = _drop({"page": name, "id": page_id, "title": "PAGE FAILED", "state": name.upper()})
        params["keys"] = []
        self._send_if_new(("page", name, page_id), "page/set", params, force)

    def _key_json(self, k: Key, key_id: str, where: tuple) -> dict:
        look = {n: _value(k, n, self._deck) for n in LOOKS}
        acts = {"opens": getattr(k, "opens", None), "link": _value(k, "link", self._deck),
                "copy": _value(k, "copy", self._deck), "chat": _value(k, "chat", self._deck)}
        if hasattr(k, "look"):
            for n, v in (_call(getattr(k, "look"), self._deck) or {}).items():
                _check_attr(type(k).__name__ + ".look()", n, LOOKS + ("opens", "link", "copy", "chat"))
                (acts if n in acts else look)[n] = v
        style, status = look["style"] or "button", look["status"] or "idle"
        if style not in STYLES:
            raise ValueError(f"{key_id}: style {style!r} is one of {', '.join(STYLES)}")
        if status not in STATUSES:
            raise ValueError(f"{key_id}: status {status!r} is one of {', '.join(STATUSES)}")
        hold_for = look["hold_for"] or 0
        if not 0 <= hold_for <= 5:
            raise ValueError(f"{key_id}: hold_for {hold_for}: 0 to 5 seconds")
        on_press, on_hold, on_double = _handler(k, "on_press"), _handler(k, "on_hold"), _handler(k, "on_double_tap")
        self._note_icon(key_id, look["icon"])
        face = _drop({"kind": STYLES[style], "icon": look["icon"] or "", "words": _str(look["title"]),
                      "state": _str(look["subtitle"]), "lane": STATUSES[status], "dim": bool(look["dim"]),
                      "spin": bool(look["spin"])})
        face.update(_gauge(look, key_id))
        anim = look["animation"]
        if anim is not None:
            if not isinstance(anim, Animation):
                raise TypeError(f"{key_id}: animation is made with deckd.Animation(frames, fps)")
            face["frames"] = [self._picture(f, inline=False) for f in anim.frames]
            face["fps"] = anim.fps
        elif look["image"] is not None:
            face["image"] = self._picture(look["image"], inline=True)
        key: dict = {"face": face, "id": str(look["id"] or key_id)}
        answer = look["answer"]  # what a press that worked shows where the icon was, in place of deckd's check
        if isinstance(answer, Animation):
            key["answer"] = {"frames": [self._picture(f, inline=False) for f in answer.frames], "fps": answer.fps}
        elif answer is not None:
            key["answer"] = {"image": self._picture(answer, inline=True)}
        opens = acts["opens"]
        if opens is not None:
            if isinstance(opens, type) and issubclass(opens, Page):
                opens = opens()
            if not isinstance(opens, Page) or not hasattr(type(opens), "_deckd_name"):
                raise TypeError(f"{key_id}: opens is a page made with @deckd.page, or one called with arguments")
            key["tap"] = _drop({"kind": "page", "page": type(opens)._deckd_name,
                                "id": json.dumps(opens._params, sort_keys=True) if opens._params else ""})
            face["mark"] = "page"
        elif acts["link"]:
            key["tap"] = {"kind": "open", "link": str(acts["link"])}
            face["mark"] = "out"
        elif acts["copy"]:
            key["tap"] = {"kind": "copy", "text": str(acts["copy"])}
        elif acts["chat"]:  # a Chat from deck.chats, or its id: deckd finds its tab
            chat = acts["chat"]
            key["tap"] = {"kind": "chat", "id": chat.id if isinstance(chat, Chat) else str(chat)}
            face["mark"] = "out"
        elif on_press is not None:
            key["tap"] = {"kind": "press", "id": key_id}
        if on_double is not None:  # two taps in a row: deckd waits a moment after a tap for a second
            key["doubleTap"] = {"kind": "doubletap", "id": key_id}
        if on_hold is not None:
            key["hold"] = {"kind": "hold", "id": key_id}
            if hold_for:
                key["holdMs"] = int(round(hold_for * 1000))
            if not face.get("state"):
                secs = hold_for or 1
                face["state"] = f"HOLD {secs:g} SECOND" + ("" if secs == 1 else "S")
        self._handlers[key_id] = (on_press, on_hold, on_double)
        if look["refresh"]:
            self._due[where] = min(self._due.get(where, float("inf")), time.monotonic() + float(look["refresh"]))
        return key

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
        """The address deckd reads a picture from: a full path, ~/ or https:// as it is, and any other path next to the
        extension's script; a pathlib.Path as its path; SVG markup, bytes and Pillow images as a data: address when
        small and inline, else as a file in this extension's own folder, named by what is in it. An animated Pillow
        image is kept as a GIF with all its frames, so it plays (a GIF has 256 colours; Animation keeps them all)."""
        if isinstance(p, os.PathLike):
            p = os.fspath(p)
        if isinstance(p, str):
            head = p.lstrip()[:512]
            if head.startswith("<svg") or head.startswith("<?xml") and "<svg" in head:
                p = p.strip().encode("utf-8")
            elif p and not p.startswith(("/", "~", "data:", "frames:")) and "://" not in p:
                return os.path.join(_HERE, p)
            else:
                return p
        if hasattr(p, "save") and hasattr(p, "size"):  # a Pillow image
            import io
            buf = io.BytesIO()
            if getattr(p, "is_animated", False) and getattr(p, "n_frames", 1) > 1:
                p.save(buf, format="GIF", save_all=True, loop=0)
            else:
                p.save(buf, format="PNG")
            p = buf.getvalue()
        if not isinstance(p, (bytes, bytearray)):
            raise TypeError(f"a picture is a path, an address, bytes or a Pillow image, not {type(p).__name__}")
        data = bytes(p)
        svg = data.lstrip()[:5] in (b"<svg ", b"<svg>", b"<?xml") or data.lstrip().startswith(b"<svg")
        kind = "svg" if svg else "gif" if data[:4] == b"GIF8" else "jpeg" if data[:2] == b"\xff\xd8" else "png"
        if inline and len(data) <= _INLINE:
            mime = "svg+xml" if svg else kind
            return f"data:image/{mime};base64," + base64.b64encode(data).decode()
        os.makedirs(self._cache, mode=0o700, exist_ok=True)
        path = os.path.join(self._cache, hashlib.sha256(data).hexdigest()[:24] + "." + kind)
        if not os.path.exists(path):
            if time.time() - getattr(self, "_tidied", 0.0) > 3600:  # a long run that keeps drawing new frames tidies too
                self._tidied = time.time()
                _tidy_pictures(self._cache)
            tmp = f"{path}.{os.getpid()}.part"
            with open(tmp, "wb") as f:
                f.write(data)
            os.replace(tmp, path)
        else:
            try:
                os.utime(path)  # in use: _tidy_pictures keeps it
            except OSError:
                pass
        return path

    def _forget_page(self, name: str, page_id: str, *, keep_keys: bool = False) -> None:
        """Lets go of a closed page's last JSON and its refresh, and, once no page of that name is open, of its keys'
        handlers: an entry for each page id ever opened stayed for the run (growth review of 2026-12-12, S6)."""
        where = ("page", name, page_id)
        self._sent.pop(where, None)
        self._due.pop(where, None)
        if not keep_keys:
            self._page_keys.pop((name, page_id), None)
        if not any(p == name for p, _ in self._open):
            prefix = name + "/"
            for key_id in [k for k in self._handlers if k.startswith(prefix)]:
                del self._handlers[key_id]


def _tidy_pictures(folder: str) -> None:
    """Deletes the picture files in this extension's folder not used for a week, and pieces of writes that never
    finished: frames whose content kept changing added a file each for good (growth review of 2026-12-12, S4). A file in
    use is touched each time a key shows it (_picture). Only files named as _picture names them are touched."""
    try:
        names = os.listdir(folder)
    except OSError:
        return
    now = time.time()
    for n in names:
        m = _PICTURE_FILE.match(n)
        if not m:
            continue
        p = os.path.join(folder, n)
        try:
            age = now - os.stat(p).st_mtime
            if age > _PICTURE_KEEP or (m.group(2) and age > 3600):
                os.remove(p)
        except OSError:
            pass


def _slug(title: Any) -> str:
    """A key's name from its title, as TypeScript makes it: lower case, a dash for each run of other characters."""
    return re.sub(r"[^a-z0-9]+", "-", str(title or "").lower()).strip("-") or "key"


def _handler(k: Key, name: str) -> Optional[Callable]:
    fn = getattr(k, name, None)
    return fn if callable(fn) else None


def _value(k: Any, name: str, deck: Deck) -> Any:
    """An attribute's value: as it is, or what its method works out (given deck when it takes it)."""
    v = getattr(k, name, None)
    if inspect.ismethod(v):
        return _call(v, deck)
    if callable(v) and name in LOOKS and name in vars(k) and not isinstance(v, (type, Animation)):
        return _call(v, deck)  # Key(title=lambda deck: ...): called as a method is, with deck when it takes it
    return v


def _text(k: Any, name: str, deck: Deck) -> str:
    return _str(_value(k, name, deck))


def _str(v: Any) -> str:
    return "" if v is None else str(v)


# Names deckd keeps for its own keys, which no extension may take (config.ReservedName).
_RESERVED = ("script", "link", "app", "page", "launcher", "folder", "deck")


def _extension_name(stem: str) -> str:
    """A name deckd takes for an extension, from a file's name: lower-case letters, digits and dashes, starting with a
    letter, at most 32, and not one deckd keeps for itself (deck.py is deck-ext)."""
    name = re.sub(r"[^a-z0-9-]+", "-", stem.lower()).strip("-")
    if not name[:1].isalpha():
        name = "ext-" + name if name else "mine"
    name = name[:32].rstrip("-")
    return name + "-ext" if name in _RESERVED else name


def _stable_program(path: str, name: str) -> str:
    """The program's lasting path: Homebrew's own link (/opt/homebrew/bin/python3) when it is the same file as path,
    which is often a versioned folder an upgrade removes; else path as it is."""
    try:
        real = os.path.realpath(path)
        for d in ("/opt/homebrew/bin", "/usr/local/bin", "/usr/bin", "/bin"):
            p = os.path.join(d, name)
            if os.path.isfile(p):
                return p if os.path.realpath(p) == real else path
    except OSError:
        pass
    return path


def _call(fn: Callable, deck: Deck) -> Any:
    """fn called with deck when it asks for it: a parameter named deck (with a default too, def title(self,
    deck=None)), or any other with no default. One with a default and another name keeps it: lambda n=n: ..."""
    try:
        params = inspect.signature(fn).parameters
    except (TypeError, ValueError):
        return fn()
    named = params.get("deck")
    if named is not None and named.kind != named.POSITIONAL_ONLY:
        return fn(deck=deck)
    if any(p.kind in (p.POSITIONAL_ONLY, p.POSITIONAL_OR_KEYWORD) and p.default is p.empty for p in params.values()):
        return fn(deck)
    return fn()


def _gauge(look: dict, key_id: str) -> dict:
    """A key's gauge as its face carries it: progress (a 0 that is a gauge's value is kept), reading, bars, the levels
    it turns at, its colours and a levels key's bars."""
    out: dict = {}
    p = look["progress"]
    if p == LOADING:
        out["progress"] = LOADING
    elif p is not None:
        out["progress"] = _share(p, f"{key_id}: progress")
    if look["reading"] is not None:
        out["reading"] = _str(look["reading"])
    bars = look["bars"]
    if bars is not None:
        bars = list(bars)
        if any(not isinstance(b, Bar) for b in bars):
            raise TypeError(f"{key_id}: bars are made with deckd.Bar(label, progress)")
        if len(bars) > 2:
            raise ValueError(f"{key_id}: bars: {len(bars)}, a meter has two at most")
        out["bars"] = [b._json() for b in bars]
    for name, field in (("warn_at", "warnAt"), ("alert_at", "alertAt")):
        if look[name] is not None:
            out[field] = _share(look[name], f"{key_id}: {name}")
    colors = look["colors"]
    if colors is not None:
        colors = [colors] if isinstance(colors, str) else list(colors)
        bad = [c for c in colors if not (isinstance(c, str) and _COLOR.fullmatch(c))]
        if bad:
            raise ValueError(f"{key_id}: colors: {bad[0]!r} is not a colour as #rrggbb")
        if len(colors) > 8:
            raise ValueError(f"{key_id}: colors: {len(colors)}, eight at most")
        out["colors"] = colors
    levels = look["levels"]
    if levels is not None:
        levels = [_share(v, f"{key_id}: levels", level=True) for v in levels]
        if len(levels) > 64:
            raise ValueError(f"{key_id}: levels: {len(levels)} bars, 64 at most")
        out["levels"] = levels
    out.update(_drop({"segments": bool(look["segments"]), "peaks": bool(look["peaks"])}))
    return out


def _drop(d: dict, keep: tuple = ()) -> dict:
    """d without its empty fields, which JSON leaves out."""
    return {k: v for k, v in d.items() if k in keep or v not in ("", None, False, 0, [], {})}


def _time(s: Any) -> Optional[datetime.datetime]:
    """An RFC 3339 time as deckd writes it, to the microsecond: Python 3.9 reads exactly six digits of a second, and
    no Z. None for anything else."""
    if not s:
        return None
    text = str(s).replace("Z", "+00:00")
    dot = text.find(".")
    if dot >= 0:  # deckd writes up to nine digits: pad or cut them to six
        end = dot + 1
        while end < len(text) and text[end].isdigit():
            end += 1
        text = text[:dot + 1] + (text[dot + 1:end] + "000000")[:6] + text[end:]
    try:
        return datetime.datetime.fromisoformat(text)
    except ValueError:
        return None


_default = Extension()
tile = _default.tile
page = _default.page
on_start = _default.on_start
every = _default.every
home = _default.home
run = _default.run
refresh = _default.refresh
settings = _default.settings
easel = _default.easel
