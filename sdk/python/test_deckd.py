"""Tests of deckd.py: an extension served over pipes, as deckd talks to it. Run: python3 -m unittest test_deckd."""

import asyncio
import base64
import contextlib
import datetime
import io
import json
import os
import queue
import struct
import subprocess
import sys
import tempfile
import threading
import time
import unittest
import zlib
from unittest.mock import patch

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

import deckd  # noqa: E402


class Deck:
    """deckd's end of the pipes: sends messages to the extension and reads what it sends back."""

    def __init__(self, ext: deckd.Extension) -> None:
        r_in, w_in = os.pipe()
        r_out, w_out = os.pipe()
        self.to_ext = os.fdopen(w_in, "w", buffering=1)
        ext_in, ext_out = os.fdopen(r_in, "r"), os.fdopen(w_out, "w", buffering=1)
        self.ends = [ext_in, ext_out]  # the extension's ends, closed once it stops
        self.got: "queue.Queue[dict]" = queue.Queue()
        self.thread = threading.Thread(target=ext.run, kwargs={"version": "1.0", "stdin": ext_in, "stdout": ext_out},
                                       daemon=True)
        self.thread.start()
        self.from_ext = os.fdopen(r_out, "r")
        self.reader = threading.Thread(target=self._read, args=(self.from_ext,), daemon=True)
        self.reader.start()
        self.next_id = 0

    def _read(self, f: io.TextIOBase) -> None:
        for line in f:
            self.got.put(json.loads(line))

    def send(self, method: str, params: object = None, request: bool = False) -> int:
        msg: dict = {"jsonrpc": "2.0", "method": method}
        if params is not None:
            msg["params"] = params
        if request:
            self.next_id += 1
            msg["id"] = self.next_id
        self.to_ext.write(json.dumps(msg) + "\n")
        return self.next_id

    def expect(self, want: str, timeout: float = 5) -> dict:
        """The next message with method want, or the answer to request id want (a number as a string)."""
        end = time.monotonic() + timeout
        while time.monotonic() < end:
            try:
                m = self.got.get(timeout=max(0.01, end - time.monotonic()))
            except queue.Empty:
                break
            if m.get("method") == want or (want.isdigit() and m.get("id") == int(want)):
                return m
        raise AssertionError(f"no {want} within {timeout} s")

    def start(self, settings: object = None, capabilities: object = None) -> dict:
        i = self.send("initialize", {"protocol": 1, "deckd": "test", "name": "sky", "settings": settings or {},
                                     "capabilities": capabilities or [],
                                     "tiles": [{"tile": "count", "places": 1}]}, request=True)
        manifest = self.expect(str(i))["result"]
        self.send("initialized", {})
        return manifest

    def press(self, key_id: str, hold: bool = False, dry_run: bool = False) -> dict:
        i = self.send("action/run", {"kind": "hold" if hold else "press", "id": key_id, "dryRun": dry_run},
                      request=True)
        return self.expect(str(i))["result"]

    def stop(self) -> None:
        i = self.send("shutdown", request=True)
        self.expect(str(i))
        self.to_ext.close()
        self.thread.join(timeout=5)
        for f in self.ends:
            f.close()
        self.reader.join(timeout=5)
        self.from_ext.close()


HELLO = """
import deckd

seen = {"ticks": 0}


@deckd.tile
class Hello(deckd.Key):
    title = "HELLO"
    icon = "sparkle"

    def subtitle(self, deck):
        return f"{len(deck.waiting_chats)} CHATS WAIT"

    def on_press(self):
        return "HI " + deckd.settings.get("city", "").upper()


@deckd.every(60)
def count():
    seen["ticks"] += 1


@deckd.tile
class Ticks(deckd.Key):
    def title(self):
        return f"{seen['ticks']} TICKS"


@deckd.page
class Week(deckd.Page):
    def title(self):
        return self.city.upper()

    def keys(self, deck):
        return [deckd.Key(title=day, on_press=lambda day=day: f"{day} IN {self.city.upper()}") for day in ("MONDAY", "TUESDAY")]


deckd.run()
"""


def counter_extension(ext: deckd.Extension, box: dict) -> None:
    """The counter, declared on ext: a tile that opens a page with ADD ONE and RESET."""

    @ext.page
    class Counter(deckd.Page):
        title = "COUNTER"

        def subtitle(self, deck):
            return f"{len(deck.waiting_chats)} CHATS WAIT"

        class AddOne(deckd.Key):
            title = "ADD ONE"
            icon = "plus-circle"

            def on_press(self):
                box["n"] += 1
                return "ADDED"

        class Reset(deckd.Key):
            title = "RESET"
            icon = "clock-counter-clockwise"

            def on_hold(self):
                box["n"] = 0

    @ext.tile
    class Count(deckd.Key):
        style = "number"
        subtitle = "COUNTED"
        opens = Counter

        def title(self):
            return str(box["n"])


class ExtensionTest(unittest.TestCase):
    def setUp(self) -> None:
        self.home = tempfile.TemporaryDirectory()
        self.old_home = os.environ.get("HOME")
        os.environ["HOME"] = self.home.name

    def tearDown(self) -> None:
        if self.old_home is not None:
            os.environ["HOME"] = self.old_home
        self.home.cleanup()

    def test_a_counter_declared_as_classes(self) -> None:
        ext, box = deckd.Extension(), {"n": 5}
        counter_extension(ext, box)
        started = []
        ext.on_start(lambda: started.append(dict(ext.settings)))
        deck = Deck(ext)
        m = deck.start(settings={"start": 5})
        self.assertEqual(m, {"protocol": 1, "version": "1.0", "sdkVersion": "0.3.0", "tiles": ["count"], "pages": ["counter"],
                             "actions": [{"kind": "press", "effect": "go"}, {"kind": "hold", "effect": "do"},
                                         {"kind": "doubletap", "effect": "go"}],
                             "subscribe": ["chats", "pullRequests", "commands", "usage", "aws", "call", "granola",
                                           "slack", "badges", "tabs", "meetings", "mac"]})
        tile = deck.expect("tiles/set")["params"]
        self.assertEqual(started, [{"start": 5}])
        self.assertEqual(tile, {"tile": "count", "keys": [{
            "face": {"kind": "count", "words": "5", "state": "COUNTED", "mark": "page"},
            "tap": {"kind": "page", "page": "counter"}, "id": "count"}]})

        deck.send("state", {"page": "home", "chats": [{"name": "a", "lane": "decide"}, {"name": "b", "lane": "work"}]})
        deck.send("page/open", {"page": "counter"})
        page = deck.expect("page/set")["params"]
        self.assertEqual((page["page"], page["title"], page["state"]), ("counter", "COUNTER", "1 CHATS WAIT"))
        self.assertEqual(page["keys"], [
            {"face": {"icon": "plus-circle", "words": "ADD ONE"}, "tap": {"kind": "press", "id": "counter/add-one"},
             "id": "counter/add-one"},
            {"face": {"icon": "clock-counter-clockwise", "words": "RESET", "state": "HOLD 1 SECOND"},
             "hold": {"kind": "hold", "id": "counter/reset"}, "id": "counter/reset"},
        ])

        self.assertEqual(deck.press("counter/add-one"), {"ok": True, "word": "ADDED"})
        self.assertEqual(deck.expect("tiles/set")["params"]["keys"][0]["face"]["words"], "6")
        self.assertEqual(deck.press("counter/reset", hold=True), {"ok": True})
        self.assertEqual(box["n"], 0)
        self.assertEqual(deck.press("counter/add-one", dry_run=True), {"ok": True, "word": "DRY RUN"})
        self.assertEqual(box["n"], 0, "a dry run reached the code")
        self.assertEqual(deck.press("nobody"), {"ok": False, "word": "GONE"})
        deck.stop()

    def test_a_page_for_one_thing_and_keys_made_in_code(self) -> None:
        ext = deckd.Extension()

        @ext.page
        class Week(deckd.Page):
            title = "WEEK"

            def subtitle(self):
                return f"FOR {self.city.upper()}"

            def keys(self, deck):
                return [deckd.Key(title=day, subtitle=self.city.upper(), on_press=lambda d=day: d)
                        for day in ("MONDAY", "TUESDAY")]

        @ext.tile
        class North(deckd.Key):
            title = "NORTH"
            opens = Week(city="north")

        deck = Deck(ext)
        deck.start()
        tap = deck.expect("tiles/set")["params"]["keys"][0]["tap"]
        self.assertEqual(tap, {"kind": "page", "page": "week", "id": '{"city": "north"}'})
        deck.send("page/open", {"page": "week", "id": tap["id"]})
        page = deck.expect("page/set")["params"]
        self.assertEqual((page["title"], page["state"]), ("WEEK", "FOR NORTH"))
        self.assertEqual([(k["face"]["words"], k["face"]["state"], k["id"]) for k in page["keys"]],
                         [("MONDAY", "NORTH", "week/monday"), ("TUESDAY", "NORTH", "week/tuesday")])
        self.assertEqual(deck.press("week/tuesday"), {"ok": True, "word": "TUESDAY"})
        deck.stop()

    def test_presses_that_fail_and_keys_that_cannot_draw(self) -> None:
        ext = deckd.Extension()

        @ext.tile
        class Broken(deckd.Key):
            title = "BROKEN"

            def on_press(self):
                raise RuntimeError("a bug")

        @ext.tile
        class Purple(deckd.Key):
            title = "SKY"
            status = "purple"

        deck = Deck(ext)
        deck.start()
        faces = {}
        for _ in range(2):
            p = deck.expect("tiles/set")["params"]
            faces[p["tile"]] = p["keys"][0]["face"]
        self.assertEqual(faces["purple"], {"kind": "label", "words": "TILE FAILED", "state": "PURPLE", "lane": "notice"})
        self.assertEqual(deck.press("broken"), {"ok": False, "word": "FAILED"})
        deck.stop()

    def test_async_presses_holds_and_starts_run(self) -> None:
        ext = deckd.Extension()
        box = {"n": 0, "started": False}

        @ext.on_start
        async def warm_up():
            box["started"] = True

        @ext.tile
        class Fetch(deckd.Key):
            title = "FETCH"

            async def on_press(self):
                box["n"] += 1
                return "FETCHED"

            async def on_hold(self):
                box["n"] = 0

        deck = Deck(ext)
        deck.start()
        deck.expect("tiles/set")
        self.assertTrue(box["started"])
        self.assertEqual(deck.press("fetch"), {"ok": True, "word": "FETCHED"})
        self.assertEqual(box["n"], 1)
        self.assertEqual(deck.press("fetch", hold=True), {"ok": True})
        self.assertEqual(box["n"], 0)
        deck.stop()

    def test_an_async_look_fails_as_the_code_loads(self) -> None:
        with self.assertRaisesRegex(TypeError, r"Slow\.title: a look is read on every draw and cannot be async def"):
            class Slow(deckd.Key):
                async def title(self):
                    return "LATER"

        async def later():
            return "LATER"

        with self.assertRaisesRegex(TypeError, r"subtitle: a look is read on every draw"):
            deckd.Key(title="NOW", subtitle=later)
        with self.assertRaisesRegex(TypeError, r"Weather\.title: a look is read on every draw"):
            class Weather(deckd.Page):
                async def title(self):
                    return "LATER"

    def test_look_refresh_and_pictures(self) -> None:
        ext = deckd.Extension()
        ticks = [0]
        small = deckd.png(2, 2, bytes([255, 0, 0, 255] * 4))
        frames = [deckd.png(4, 4, bytes([0, 0, v, 255] * 16)) for v in (60, 120, 180)]

        @ext.tile
        class Clock(deckd.Key):
            refresh = 0.3

            def look(self):
                ticks[0] += 1
                return {"title": str(ticks[0]), "image": small, "status": "busy"}

        @ext.tile
        class Spinner(deckd.Key):
            style = "picture"
            animation = deckd.Animation(frames, fps=12)

        @ext.tile
        class Sun(deckd.Key):
            title = "SUN"
            image = "~/deck/sun.gif"
            link = "https://example.com/sun"

        deck = Deck(ext)
        deck.start()
        got = {}
        for _ in range(3):
            p = deck.expect("tiles/set")["params"]
            got[p["tile"]] = p["keys"][0]
        self.assertEqual(got["clock"]["face"], {"words": "1", "lane": "work",
                                                "image": "data:image/png;base64," + base64.b64encode(small).decode()})
        self.assertEqual(got["spinner"]["face"]["kind"], "picture")
        self.assertEqual(got["spinner"]["face"]["fps"], 12)
        for path, data in zip(got["spinner"]["face"]["frames"], frames):
            self.assertTrue(path.startswith(os.path.join(self.home.name, ".deckd", "extensions", "sky")), path)
            with open(path, "rb") as f:
                self.assertEqual(f.read(), data)
        self.assertEqual(got["sun"]["face"]["image"], "~/deck/sun.gif")
        self.assertEqual((got["sun"]["tap"], got["sun"]["face"]["mark"]),
                         ({"kind": "open", "link": "https://example.com/sun"}, "out"))
        self.assertEqual(deck.expect("tiles/set", timeout=2)["params"]["keys"][0]["face"]["words"], "2", "refresh")
        deck.stop()


    def test_a_logo_key(self) -> None:
        ext = deckd.Extension()

        @ext.tile
        class Brand(deckd.Key):
            style = "logo"
            title = "LEDGERLY"
            image = "~/art/logo.png"

        deck = Deck(ext)
        deck.start()
        face = deck.expect("tiles/set")["params"]["keys"][0]["face"]
        deck.stop()
        self.assertEqual((face["kind"], face["words"], face["image"]), ("logo", "LEDGERLY", "~/art/logo.png"))

    def test_picture_paths_svg_and_sizes(self) -> None:
        import pathlib
        ext = deckd.Extension()
        svg = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><circle cx="12" cy="12" r="9" fill="#f5b94a"/></svg>'
        looks = {"near": "logo.png", "path": pathlib.Path("/opt/art/logo.png"), "home": "~/art/logo.png",
                 "web": "https://example.com/logo.png", "svg": svg}
        for name, image in looks.items():
            ext.tile(type(name.title(), (deckd.Key,), {"title": name.upper(), "image": image}))
        deck = Deck(ext)
        deck.start()
        got = {}
        for _ in looks:
            p = deck.expect("tiles/set")["params"]
            got[p["tile"]] = p["keys"][0]["face"]["image"]
        deck.stop()
        self.assertEqual(got["near"], os.path.join(deckd._HERE, "logo.png"), "a relative path is next to the script")
        self.assertEqual(got["path"], "/opt/art/logo.png")
        self.assertEqual(got["home"], "~/art/logo.png")
        self.assertEqual(got["web"], "https://example.com/logo.png")
        self.assertEqual(got["svg"], "data:image/svg+xml;base64," + base64.b64encode(svg.encode()).decode())
        self.assertEqual((deckd.KEY, deckd.block(3, 3), deckd.block(5, 2)), (144, (468, 468), (792, 306)))

    def test_an_animated_pillow_image_plays(self) -> None:
        try:
            from PIL import Image, ImageSequence
        except ImportError:
            self.skipTest("no Pillow in this Python")
        frames = [Image.new("RGB", (16, 16), c) for c in ((255, 0, 0), (0, 255, 0), (0, 0, 255))]
        buf = io.BytesIO()
        frames[0].save(buf, format="GIF", save_all=True, append_images=frames[1:], duration=100, loop=0)
        buf.seek(0)
        animated = Image.open(buf)
        ext = deckd.Extension()

        @ext.tile
        class Busy(deckd.Key):
            title = "BUSY"
            image = animated

        deck = Deck(ext)
        deck.start()
        addr = deck.expect("tiles/set")["params"]["keys"][0]["face"]["image"]
        deck.stop()
        if addr.startswith("data:"):
            data = base64.b64decode(addr.split(",", 1)[1])
        else:
            with open(addr, "rb") as f:
                data = f.read()
        self.assertEqual(data[:4], b"GIF8", "an animated image goes as a GIF")
        self.assertEqual(sum(1 for _ in ImageSequence.Iterator(Image.open(io.BytesIO(data)))), 3, "with all its frames")

    def test_a_key_brings_a_chat_forward(self) -> None:
        ext = deckd.Extension()

        @ext.tile
        class First(deckd.Key):
            title = "FIRST"

            def chat(self, deck):
                return deck.chats[0] if deck.chats else None

        @ext.tile
        class ById(deckd.Key):
            title = "BY ID"
            chat = "abc"

        deck = Deck(ext)
        deck.start()
        got = {}
        for _ in range(2):
            m = deck.expect("tiles/set")["params"]
            got[m["tile"]] = m["keys"][0]
        deck.send("state", {"page": "home", "chats": [{"id": "s1", "name": "api", "lane": "turn"}]})
        m = deck.expect("tiles/set")["params"]  # only the key that changed comes again
        got[m["tile"]] = m["keys"][0]
        deck.stop()
        self.assertEqual(got["first"]["tap"], {"kind": "chat", "id": "s1"})
        self.assertEqual(got["first"]["face"]["mark"], "out")
        self.assertEqual(got["by-id"]["tap"], {"kind": "chat", "id": "abc"})
        with self.assertRaises(TypeError):
            class Both(deckd.Key):
                chat = "abc"
                link = "https://example.com"

    def test_dock_badges(self) -> None:
        d = deckd.Deck({"badges": {"Mail": {"running": True, "label": "4"}, "Messages": {"running": True, "label": "•"}}})
        self.assertEqual((d.badges["Mail"].count, d.badges["Mail"].running, d.badges["Mail"].label), (4, True, "4"))
        self.assertEqual(d.badges["Messages"].count, 0)
        self.assertEqual(deckd.Deck({}).badges, {})

    def test_a_tile_on_more(self) -> None:
        ext = deckd.Extension()

        @ext.tile(more=True)
        class Radar(deckd.Key):
            title = "RADAR"

        @ext.tile
        class Now(deckd.Key):
            title = "NOW"

        deck = Deck(ext)
        manifest = deck.start()
        deck.stop()
        self.assertEqual(manifest["more"], ["radar"])
        self.assertEqual(manifest["tiles"], ["radar", "now"])

    def test_page_policy_and_lifecycle_on_a_call(self) -> None:
        ext = deckd.Extension()
        history = []

        @ext.page(on_call="yield")
        class Detail(deckd.Page):
            stay = True

            def on_show(self, deck):
                self._visits = 1
                history.append(("show", self.item))

            async def on_suspend(self, reason):
                history.append(("suspend", self.item, reason))
                ext.refresh()  # async callbacks must never deadlock the reader

            def on_resume(self, deck, reason):
                self._visits += 1
                history.append(("resume", self.item, reason))

            def on_hide(self):
                history.append(("hide", self.item))

            class Seen(deckd.Key):
                refresh = 60

                def title(self):
                    return str(self.page._visits)

                def on_press(self):
                    return "ALIVE"

        deck = Deck(ext)
        self.addCleanup(deck.stop)
        manifest = deck.start(capabilities=["pagePolicies", "pageLifecycle", "easelV1"])
        self.assertEqual(manifest["pagePolicies"], {"detail": {"onCall": "yield"}})
        self.assertTrue(manifest["pageLifecycle"])
        self.assertEqual(manifest["sdkVersion"], deckd.SDK_VERSION)
        ref = {"page": "detail", "id": json.dumps({"item": "one"})}
        call = {**ref, "reason": "call"}
        deck.send("page/open", ref)
        p = deck.expect("page/set")["params"]
        self.assertEqual(p["keys"][0]["face"]["words"], "1")
        self.assertTrue(p["stay"])
        deck.send("page/suspend", call)
        deck.send("state", {"call": {"inCall": True}})
        self.assertEqual(deck.press("detail/seen"), {"ok": False, "word": "GONE"})
        self.assertFalse(ext._open)
        self.assertFalse(ext._due)
        self.assertEqual(len(ext._suspended), 1)
        deck.send("state", {"call": {"inCall": False}})
        deck.send("page/resume", call)
        self.assertEqual(deck.expect("page/set")["params"]["keys"][0]["face"]["words"], "2")
        self.assertEqual(deck.press("detail/seen")["word"], "ALIVE")
        deck.send("page/suspend", call)
        deck.send("page/close", ref)
        deck.send("page/close", ref)
        deck.press("none")
        self.assertEqual(history, [("show", "one"), ("suspend", "one", "call"), ("resume", "one", "call"),
                                   ("suspend", "one", "call"), ("hide", "one")])
        self.assertFalse(ext._suspended)
        self.assertFalse(ext._page_keys)

    def test_page_policies_never_silently_degrade(self) -> None:
        for feature in ("pagePolicies", "pageLifecycle"):
            ext = deckd.Extension()
            if feature == "pagePolicies":
                @ext.page(on_call="yield")
                class Alert(deckd.Page):
                    title = "Alert"
            else:
                @ext.page
                class Listen(deckd.Page):
                    def on_resume(self):
                        pass

            out = io.StringIO()
            ext.run(stdin=io.StringIO('{"method":"initialize","id":8,"params":{"protocol":1}}\n'), stdout=out)
            reply = json.loads(out.getvalue())
            self.assertEqual(reply["id"], 8)
            self.assertEqual(reply["error"]["code"], -32602)
            self.assertIn(feature, reply["error"]["message"])
        with self.assertRaises(ValueError):
            ext.page(on_call="force")

    def test_old_host_can_still_show_and_hide_a_page(self) -> None:
        ext = deckd.Extension()
        events = []

        @ext.page
        class History(deckd.Page):
            def on_show(self):
                events.append("open")

            def on_hide(self, reason):
                events.append(reason)

        deck = Deck(ext)
        manifest = deck.start()
        self.assertNotIn("pageLifecycle", manifest)
        self.assertNotIn("pagePolicies", manifest)
        with self.assertRaisesRegex(deckd.EaselError, "easelV1"):
            ext.easel.status()
        deck.send("page/open", {"page": "history"})
        deck.expect("page/set")
        deck.send("page/open", {"page": "history"})
        deck.expect("page/set")
        deck.stop()
        self.assertEqual(events, ["open", "shutdown"])

    def test_lifecycle_harness_and_no_live_writes(self) -> None:
        import deckd_testing

        ext = deckd.Extension()
        events = []

        @ext.page(on_call="yield")
        class Monitor(deckd.Page):
            def on_show(self):
                events.append(self.type)

            def on_suspend(self):
                events.append("saved")

            def on_resume(self):
                events.append("restored")

            def on_hide(self):
                events.append("closed")

        harness = deckd_testing.Harness(ext, "test")
        harness.page("monitor", type="demo")
        harness.suspend("monitor", type="demo")
        harness.resume("monitor", type="demo")
        harness.close("monitor", type="demo")
        self.assertEqual(events, ["demo", "saved", "restored", "closed"])
        with self.assertRaisesRegex(deckd.EaselError, "easelV1"):
            ext.easel.draw({"id": "test", "title": "Offline"})


    def test_a_page_that_stays(self) -> None:
        ext = deckd.Extension()

        @ext.page
        class Board(deckd.Page):
            title = "BOARD"
            stay = True

            class Up(deckd.Key):
                title = "UP"

        @ext.page
        class Tools(deckd.Page):
            class Go(deckd.Key):
                title = "GO"

        deck = Deck(ext)
        deck.start()
        deck.send("page/open", {"page": "board"})
        self.assertIs(deck.expect("page/set")["params"].get("stay"), True)
        deck.send("page/open", {"page": "tools"})
        self.assertNotIn("stay", deck.expect("page/set")["params"])
        deck.stop()

        ext2 = deckd.Extension()

        @ext2.page
        class Clock(deckd.Page):
            def stay(self, deck):  # read as the other looks are, not taken as true for being a method
                return False

            class Now(deckd.Key):
                title = "NOW"

        deck2 = Deck(ext2)
        deck2.start()
        deck2.send("page/open", {"page": "clock"})
        self.assertNotIn("stay", deck2.expect("page/set")["params"])
        deck2.stop()

    def test_keys_made_in_code_are_named_by_their_title(self) -> None:
        prs = ["#11", "#12"]
        ext = deckd.Extension()

        @ext.page
        class Merges(deckd.Page):
            def keys(self, deck):
                return [deckd.Key(title=f"MERGE {n}", on_hold=lambda n=n: n) for n in prs] + [deckd.Key(title="MERGE #12")]

        deck = Deck(ext)
        deck.start()
        deck.send("page/open", {"page": "merges"})
        ids = [k["id"] for k in deck.expect("page/set")["params"]["keys"]]
        self.assertEqual(ids, ["merges/merge-11", "merges/merge-12", "merges/merge-12-2"])
        prs.pop(0)  # #11 leaves: #12 keeps its id, so a hold meant for #11 never runs #12's handler
        deck.send("page/open", {"page": "merges"})
        ids = [k["id"] for k in deck.expect("page/set")["params"]["keys"]]
        deck.stop()
        self.assertEqual(ids[0], "merges/merge-12")

    def test_developer_sugar(self) -> None:
        ext = deckd.Extension()
        box = {"client_loop": None, "ticks": 0}

        class Client:
            def __init__(self):
                self.loop = asyncio.get_running_loop()

            async def ask(self):
                assert asyncio.get_running_loop() is self.loop, "the client's own loop"
                return "ASKED"

        @ext.on_start
        async def start():
            box["client"] = Client()

        @ext.every(1)
        def tick():
            box["ticks"] += 1

        @ext.tile
        class Ask(deckd.Key):
            title = "ASK"

            async def on_press(self):
                return await box["client"].ask()

        @ext.tile
        class Lambda(deckd.Key):
            title = "X"

            def look(self):
                return {}

        def sees(deck):
            return f"{len(deck.chats)} CHATS"

        ext.page(type("Lamb", (deckd.Page,), {"keys": lambda self, deck: [deckd.Key(title=lambda deck: f"{len(deck.chats)} CHATS"),
                                                                          deckd.Key(title="WHO", on_press=sees)]}))
        deck = Deck(ext)
        deck.start()
        for _ in range(2):
            deck.expect("tiles/set")
        self.assertEqual(deck.press("ask"), {"ok": True, "word": "ASKED"}, "one loop for start and press")
        deck.send("page/open", {"page": "lamb"})
        keys = deck.expect("page/set")["params"]["keys"]
        self.assertEqual(keys[0]["face"]["words"], "0 CHATS", "a lambda look is called")
        self.assertEqual(deck.press(keys[1]["id"]), {"ok": True, "word": "0 CHATS"}, "a handler that asks for deck")
        deadline = time.time() + 3
        while box["ticks"] < 2 and time.time() < deadline:
            time.sleep(0.05)
        deck.stop()
        self.assertGreaterEqual(box["ticks"], 2, "every ran")

        with self.assertRaises(AttributeError) as e:
            class Helper(deckd.Key):
                title = "H"

                def fetch(self):
                    return 1
        self.assertIn("start with an underscore: _fetch", str(e.exception))
        with self.assertRaises(AttributeError) as e:
            class Typo(deckd.Key):
                titel = "T"
        self.assertIn("Did you mean title?", str(e.exception))
        chat = deckd.Chat({"name": "api", "lane": "turn"})
        self.assertEqual((chat.status, chat.lane), ("your-turn", "turn"))

    def test_icons_are_deckds_and_a_near_miss_is_named(self) -> None:
        here = os.path.dirname(os.path.abspath(__file__))
        names = sorted(n[:-4] for n in os.listdir(os.path.join(here, "..", "..", "internal", "render", "icons")) if n.endswith(".svg"))
        self.assertEqual(list(deckd.ICONS), names, "deckd.ICONS is internal/render/icons")
        ext = deckd.Extension()

        @ext.tile
        class Typo(deckd.Key):
            title = "T"
            icon = "sparkel"

        err = io.StringIO()
        with contextlib.redirect_stderr(err):
            deck = Deck(ext)
            deck.start()
            face = deck.expect("tiles/set")["params"]["keys"][0]["face"]
            deck.stop()
        self.assertEqual(face["icon"], "sparkel", "sent, as it may be one of yours")
        self.assertIn("icon 'sparkel' is not one of deckd's", err.getvalue())
        self.assertIn("Did you mean sparkle?", err.getvalue())

    def test_a_page_keys_own_state_is_kept(self) -> None:
        ext = deckd.Extension()

        @ext.page
        class Tally(deckd.Page):
            class Add(deckd.Key):
                title = "ADD"
                _n = 0

                def on_press(self):
                    self._n += 1
                    return f"ADDED {self._n}"

        deck = Deck(ext)
        deck.start()
        deck.send("page/open", {"page": "tally"})
        deck.expect("page/set")
        self.assertEqual(deck.press("tally/add"), {"ok": True, "word": "ADDED 1"})
        self.assertEqual(deck.press("tally/add"), {"ok": True, "word": "ADDED 2"}, "the key's own count is kept")
        deck.stop()

    def test_a_tile_in_the_spot_of_a_home_key(self) -> None:
        ext = deckd.Extension()

        @ext.tile(replaces=deckd.Plans)
        class Radar(deckd.Key):
            title = "RADAR"

        @ext.tile(replaces=deckd.Blank)
        class Now(deckd.Key):
            title = "NOW"

        deck = Deck(ext)
        manifest = deck.start()
        deck.stop()
        self.assertEqual(manifest["replaces"], {"radar": "plans", "now": "blank"})
        with self.assertRaises(TypeError):
            ext.tile(replaces=deckd.Back)

    def test_the_testing_harness(self) -> None:
        import deckd_testing
        with tempfile.TemporaryDirectory() as d:
            path = os.path.join(d, "hello.py")
            with open(path, "w", encoding="utf-8") as f:
                f.write(HELLO)
            ext = deckd_testing.load(path, settings={"city": "north"})
            self.assertEqual(deckd.tile, deckd._default.tile, "deckd's own functions are back after the load")
            self.assertEqual(ext.manifest["tiles"], ["hello", "ticks"])
            key = ext.tile("hello", deck={"chats": [{"id": "a", "name": "api", "lane": "turn"}]})
            self.assertEqual((key.title, key.subtitle, key.icon, key.status), ("HELLO", "1 CHATS WAIT", "sparkle", "idle"))
            self.assertEqual(ext.press(key), "HI NORTH")
            self.assertEqual(ext.tile("ticks").title, "0 TICKS")
            ext.tick()
            self.assertEqual(ext.tile("ticks").title, "1 TICKS", "every() runs on tick()")
            week = ext.page("week", city="east")
            self.assertEqual((week.title, [k.title for k in week.keys]), ("EAST", ["MONDAY", "TUESDAY"]))
            self.assertEqual(ext.press(week.key("TUESDAY")), "TUESDAY IN EAST")
            with self.assertRaises(ValueError):
                ext.press(ext.tile("ticks"))  # no tap
            with self.assertRaises(KeyError):
                ext.tile("nope")
            again = deckd_testing.load(path)
            self.assertEqual(again.press(again.tile("hello")), "HI ", "each load starts clean, with its own settings")

    def test_a_look_with_a_deck_default_gets_the_deck(self) -> None:
        deck = deckd.Deck({"chats": [{"id": "a", "name": "api", "lane": "turn"}]})

        class Look:
            def title(self, deck=None):
                return f"{len(deck.chats)} CHATS" if deck else "NO DECK"

        self.assertEqual(deckd._call(Look().title, deck), "1 CHATS")
        self.assertEqual(deckd._call(lambda n="kept": n, deck), "kept", "a default under another name keeps it")
        self.assertEqual(deckd._call(lambda d: d is deck, deck), True)
        self.assertEqual(deckd._call(lambda: "none", deck), "none")
        names = {}
        exec("from deckd import *", names)
        self.assertTrue({"every", "ICONS", "home", "Named"} <= set(names), "star import gives the new names")

    def test_a_page_key_and_a_listed_key_never_share_an_id(self) -> None:
        ext = deckd.Extension()

        @ext.page
        class Projects(deckd.Page):
            class Deploy(deckd.Key):
                title = "DEPLOY"

                def on_press(self):
                    return "DEPLOYING"

            def keys(self, deck):
                return [deckd.Key(title=t, on_press=lambda t=t: f"OPENED {t}") for t in ("deploy", "deploy 2", "deploy")]

        deck = Deck(ext)
        deck.start()
        deck.send("page/open", {"page": "projects"})
        keys = deck.expect("page/set")["params"]["keys"]
        ids = [k["id"] for k in keys]
        self.assertEqual(len(ids), len(set(ids)), f"ids {ids}")
        self.assertEqual(deck.press("projects/deploy"), {"ok": True, "word": "DEPLOYING"}, "the page's own key")
        deck.stop()

    def test_a_double_tap(self) -> None:
        ext = deckd.Extension()
        box = {"taps": 0, "doubles": 0}

        @ext.tile
        class Count(deckd.Key):
            title = "COUNT"

            def on_press(self):
                box["taps"] += 1
                return "ONCE"

            def on_double_tap(self):
                box["doubles"] += 1
                return "TWICE"

        @ext.tile
        class Plain(deckd.Key):
            title = "PLAIN"

            def on_press(self):
                return None

        deck = Deck(ext)
        deck.start()
        got = {}
        for _ in range(2):
            p = deck.expect("tiles/set")["params"]
            got[p["tile"]] = p["keys"][0]
        self.assertEqual(got["count"]["doubleTap"], {"kind": "doubletap", "id": "count"})
        self.assertEqual(got["count"]["tap"], {"kind": "press", "id": "count"})
        self.assertNotIn("doubleTap", got["plain"])
        i = deck.send("action/run", {"kind": "doubletap", "id": "count"}, request=True)
        self.assertEqual(deck.expect(str(i))["result"], {"ok": True, "word": "TWICE"})
        self.assertEqual(deck.press("count"), {"ok": True, "word": "ONCE"})
        self.assertEqual(box, {"taps": 1, "doubles": 1})
        deck.stop()

    def test_a_keys_own_answer(self) -> None:
        ext = deckd.Extension()
        frames = [deckd.png(4, 4, bytes([0, v, 0, 255] * 16)) for v in (80, 160)]
        small = deckd.png(2, 2, bytes([255, 255, 0, 255] * 4))

        @ext.tile
        class Burst(deckd.Key):
            title = "ADD ONE"
            icon = "plus-circle"
            answer = deckd.Animation(frames, fps=30)

            def on_press(self):
                return "ADDED"

        @ext.tile
        class Star(deckd.Key):
            title = "STAR"
            icon = "sparkle"
            answer = small

            def on_press(self):
                return None

        deck = Deck(ext)
        deck.start()
        got = {}
        for _ in range(2):
            p = deck.expect("tiles/set")["params"]
            got[p["tile"]] = p["keys"][0]
        a = got["burst"]["answer"]
        self.assertEqual(a["fps"], 30)
        self.assertEqual(len(a["frames"]), 2)
        for path, data in zip(a["frames"], frames):
            with open(path, "rb") as f:
                self.assertEqual(f.read(), data)
        self.assertEqual(got["star"]["answer"], {"image": "data:image/png;base64," + base64.b64encode(small).decode()})
        self.assertEqual(deck.press("burst"), {"ok": True, "word": "ADDED"})
        deck.stop()


    def test_old_picture_files_are_tidied_and_closed_pages_forgotten(self) -> None:
        folder = os.path.join(self.home.name, ".deckd", "extensions", "sky")
        os.makedirs(folder)
        day = 24 * 3600
        files = {"aaaaaaaaaaaaaaaaaaaaaaaa.png": day + 60, "bbbbbbbbbbbbbbbbbbbbbbbb.gif": 60,
                 "dddddddddddddddddddddddd.svg": day - 3600, "cccccccccccccccccccccccc.png.123.part": 7200,
                 "notes.txt": day + 60}
        for name, age in files.items():
            path = os.path.join(folder, name)
            with open(path, "wb") as f:
                f.write(b"x")
            os.utime(path, (time.time() - age, time.time() - age))
        ext, box = deckd.Extension(), {"n": 1}
        counter_extension(ext, box)
        deck = Deck(ext)
        deck.start()
        deck.expect("tiles/set")
        self.assertEqual(sorted(os.listdir(folder)), ["bbbbbbbbbbbbbbbbbbbbbbbb.gif", "dddddddddddddddddddddddd.svg", "notes.txt"])
        deck.send("page/open", {"page": "counter"})
        deck.expect("page/set")
        self.assertIn("counter/add-one", ext._handlers)
        deck.send("page/close", {"page": "counter"})
        deck.press("nobody")  # a round trip: deckd.py handles each line in order, so the close is handled by now
        self.assertNotIn(("page", "counter", ""), ext._sent)
        self.assertFalse([k for k in ext._handlers if k.startswith("counter/")])
        deck.stop()
    def test_gauges(self) -> None:
        ext, box = deckd.Extension(), {"done": 0}

        @ext.tile
        class Build(deckd.Key):
            style = "meter"
            title = "BUILD"
            warn_at = 0.8

            def progress(self):
                return box["done"] / 10

        @ext.tile
        class Index(deckd.Key):
            style = "dial"
            title = "INDEX"
            progress = deckd.LOADING

        @ext.tile
        class Checks(deckd.Key):
            style = "meter"
            title = "CHECKS"
            bars = [deckd.Bar("TESTS", 0.7, reading="35/50"), deckd.Bar("LINT", 1, status="done")]

        @ext.tile
        class Eq(deckd.Key):
            style = "levels"
            segments, peaks, colors = True, True, deckd.SPECTRUM
            levels = [0.2, 1.4, float("nan")]

        @ext.tile
        class Bad(deckd.Key):
            style = "meter"
            colors = ["teal"]

        @ext.tile
        class Percent(deckd.Key):
            style = "meter"
            progress = 42  # a percent where a share goes: refused with a hint

        deck = Deck(ext)
        deck.start()
        faces = {}
        for _ in range(6):
            p = deck.expect("tiles/set")["params"]
            faces[p["tile"]] = p["keys"][0]["face"]
        self.assertEqual(faces["build"], {"kind": "meter", "words": "BUILD", "progress": 0.0, "warnAt": 0.8})
        self.assertEqual(faces["index"], {"kind": "dial", "words": "INDEX", "progress": "loading"})
        self.assertEqual(faces["checks"]["bars"], [{"label": "TESTS", "progress": 0.7, "reading": "35/50"},
                                                   {"label": "LINT", "progress": 1.0, "lane": "ok"}])
        self.assertEqual(faces["eq"], {"kind": "levels", "colors": deckd.SPECTRUM, "levels": [0.2, 1.0, 0.0],
                                       "segments": True, "peaks": True})
        self.assertEqual((faces["bad"]["words"], faces["bad"]["lane"]), ("TILE FAILED", "notice"))
        self.assertEqual(faces["percent"]["words"], "TILE FAILED")
        box["done"] = 4
        ext.refresh()
        self.assertEqual(deck.expect("tiles/set")["params"]["keys"][0]["face"]["progress"], 0.4)
        deck.stop()
        with self.assertRaises(ValueError):
            deckd.Bar("ROW", 0.5, status="purple")
        with self.assertRaises(TypeError):
            deckd.Bar("ROW", "half")
        with self.assertRaises(ValueError) as e:
            deckd.Bar("ROW", 42)
        self.assertIn("42% is 0.42", str(e.exception))
        self.assertEqual(deckd.Bar("ROW", 1.03).progress, 1.0)  # a little over 1 is 1

        class Trailing(deckd.Key):
            style = "meter"
            colors = ["#00ff00\n"]  # a colour with a line after it is not a colour

        with self.assertRaises(ValueError):
            deckd.Extension()._key_json(Trailing(), "trailing", ("tile", "trailing"))


class DeclaringTest(unittest.TestCase):
    def test_a_misspelt_attribute_says_what_a_key_has(self) -> None:
        with self.assertRaises(AttributeError) as e:
            class Sky(deckd.Key):
                subtitel = "CLEAR"
        self.assertIn("subtitle", str(e.exception))
        with self.assertRaises(AttributeError):
            class Week(deckd.Page):
                colour = "blue"
        with self.assertRaises(TypeError):
            class Both(deckd.Key):
                link = "https://example.com"

                def on_press(self):
                    pass
        with self.assertRaises(TypeError):
            deckd.Key(title="X", link="https://example.com", copy="text")

    def test_an_animation_plays_at_1_to_120(self) -> None:
        self.assertEqual(deckd.Animation([b"x"], fps=120).fps, 120)
        for bad in (0, 121):
            with self.assertRaises(ValueError):
                deckd.Animation([b"x"], fps=bad)

    def test_names(self) -> None:
        ext = deckd.Extension()

        @ext.tile
        class FocusTimer(deckd.Key):
            title = "X"
        self.assertIn("focus-timer", ext.tiles)
        with self.assertRaises(ValueError):
            ext.tile(FocusTimer)
        with self.assertRaises(TypeError):
            ext.tile(type("NotAKey", (), {}))

    def test_png_holds_the_pixels(self) -> None:
        data = deckd.png(2, 1, [(255, 0, 0, 255), (0, 0, 255, 128)])
        self.assertEqual(data[:8], b"\x89PNG\r\n\x1a\n")
        w, h, depth, colour = struct.unpack(">IIBB", data[16:26])
        self.assertEqual((w, h, depth, colour), (2, 1, 8, 6))
        idat = data.index(b"IDAT")
        size = struct.unpack(">I", data[idat - 4:idat])[0]
        self.assertEqual(zlib.decompress(data[idat + 4:idat + 4 + size]), bytes([0, 255, 0, 0, 255, 0, 0, 255, 128]))
        with self.assertRaises(ValueError):
            deckd.png(2, 2, bytes(4))

    def test_what_deckd_sees(self) -> None:
        d = deckd.Deck({"page": "sky:week", "chats": [{"name": "a", "lane": "decide", "since": "2026-03-04T10:30:00.5Z"},
                                                       {"name": "b", "lane": "work"}],
                        "pullRequests": [{"repo": "acme/a", "number": 3, "open": True}]})
        self.assertEqual((d.page, len(d.chats), len(d.waiting_chats), d.pull_requests[0].number), ("sky:week", 2, 1, 3))
        self.assertEqual(d.chats[0].since.microsecond, 500000)
        self.assertEqual(deckd.Deck().page, "home")

    def test_everything_deckd_reads(self) -> None:
        d = deckd.Deck({
            "chats": [{"id": "s1", "name": "a"}],
            "commands": [{"id": "c1", "chat": "s1", "kind": "merge", "verb": "MERGE", "text": "gh pr merge 3",
                          "why": "NEEDS A REVIEW"}],
            "usage": {"fiveHour": 31, "fiveHourResets": "2026-03-04T11:30:00Z", "week": None},
            "aws": {"signedIn": True, "until": "2026-03-04T18:00:00.123456789-08:00"},
            "call": {"app": "meet", "inCall": True, "mic": "off", "camera": "on", "hand": "down", "canLeave": True},
            "granola": {"installed": True, "canTell": True, "recording": True},
            "slack": {"running": True, "badge": "3"},
            "tabs": [{"browser": "Dia", "id": "Dia/w1/t9", "title": "Meet", "front": True}],
            "meetings": [{"title": "Standup", "start": "2026-03-04T11:00:00Z", "end": "2026-03-04T11:15:00Z"}],
            "mac": {"micKnown": True, "micMuted": True},
        })
        self.assertEqual(d.chats[0].id, "s1")
        c = d.commands[0]
        self.assertEqual((c.id, c.chat, c.verb, c.ready, c.why), ("c1", "s1", "MERGE", False, "NEEDS A REVIEW"))
        self.assertEqual((d.usage.five_hour, d.usage.week, d.usage.five_hour_resets.hour), (31, None, 11))
        self.assertTrue(d.aws.signed_in)
        self.assertEqual((d.aws.until.microsecond, d.aws.until.utcoffset()), (123456, datetime.timedelta(hours=-8)))
        self.assertEqual((d.call.app, d.call.in_call, d.call.mic, d.call.camera, d.call.can_leave), ("meet", True, "off", "on", True))
        self.assertTrue(d.granola.recording and d.granola.can_tell)
        self.assertEqual((d.slack.badge, d.tabs[0].id, d.meetings[0].title), ("3", "Dia/w1/t9", "Standup"))
        self.assertTrue(d.mac.mic_muted)
        self.assertIsNone(d.mac.awake_until)
        # Nothing subscribed to, or nothing read: empty lists, and values that say nothing is there.
        e = deckd.Deck({})
        self.assertEqual((e.commands, e.tabs, e.meetings, e.usage.week, e.call.in_call, e.aws.signed_in), ([], [], [], None, False, False))

    def test_times(self) -> None:
        self.assertEqual(deckd._time("2026-03-04T10:30:00Z").tzinfo, datetime.timezone.utc)
        self.assertEqual(deckd._time("2026-03-04T10:30:00.1Z").microsecond, 100000)
        self.assertEqual(deckd._time("2026-03-04T10:30:00.987654321+05:30").microsecond, 987654)
        for bad in ("", None, "soon", "2026-13-04T10:30:00Z"):
            self.assertIsNone(deckd._time(bad))


class LayoutTest(unittest.TestCase):
    def test_a_page_and_home_laid_out_in_code(self) -> None:
        ext = deckd.Extension()

        @ext.page
        class Counter(deckd.Page):
            title = "COUNTER"

            class AddOne(deckd.Key):
                title = "ADD ONE"

            class Reset(deckd.Key):
                title = "RESET"

            layout = [
                [deckd.Back, deckd.Title, AddOne, None, None],
                [None, None, None, None, None],
                [None, None, None, deckd.Blank, Reset],
            ]

        @ext.tile
        class Count(deckd.Key):
            title = "5"

        ext.home([
            [deckd.Chats, deckd.Chats, deckd.Chats, deckd.AllChats, deckd.NewChat],
            [deckd.AWS, deckd.Commands, Count, deckd.PRs, deckd.Usage],
            [deckd.Slack, deckd.Browsers, deckd.Mic, deckd.Named("focus:timer"), None],
        ])
        deck = Deck(ext)
        m = deck.start()
        self.assertEqual(m["layouts"], {
            "home": [["chats", "chats", "chats", "allchats", "newchat"], ["aws", "commands", "sky:count", "prs", "usage"],
                     ["slack", "browser", "mic", "focus:timer", "blank"]],
            "counter": [["back", "title", "add-one", "", ""], ["", "", "", "", ""], ["", "", "", "blank", "reset"]],
        })
        deck.stop()

    def test_a_layout_that_cannot_be_fails_as_the_code_loads(self) -> None:
        ext = deckd.Extension()
        empty = [None, None, None, None, None]
        with self.assertRaises(ValueError):  # not three rows of five

            @ext.page
            class Short(deckd.Page):
                layout = [[deckd.Back, deckd.Title]]
        with self.assertRaises(TypeError):  # deckd's own keys are names, not strings

            @ext.page
            class Strings(deckd.Page):
                layout = [["back", None, None, None, None], empty, empty]
        with self.assertRaises(TypeError):  # a home key on a page

            @ext.page
            class HomeKey(deckd.Page):
                layout = [[deckd.Back, deckd.Chats, None, None, None], empty, empty]

        class Other(deckd.Page):
            class Elsewhere(deckd.Key):
                title = "ELSEWHERE"

        with self.assertRaises(TypeError):  # another page's key

            @ext.page
            class Borrows(deckd.Page):
                layout = [[deckd.Back, Other.Elsewhere, None, None, None], empty, empty]

        class Loose(deckd.Key):
            title = "LOOSE"

        with self.assertRaises(TypeError):  # not a tile of this extension
            ext.home([[Loose, None, None, None, None], empty, empty])
        with self.assertRaises(TypeError):  # a page's key on home
            ext.home([[deckd.Back, None, None, None, None], empty, empty])
        with self.assertRaises(ValueError):
            ext.home([[deckd.Chats]])
        with self.assertRaises(ValueError):
            deckd.Named("")
        self.assertEqual(ext.pages, {})


class EaselTest(unittest.TestCase):
    def test_all_shapes_and_independent_board_snapshots(self) -> None:
        node = {"id": "delay", "label": "p95", "value": "38 ms",
                "child": {"title": "Trace", "kind": "list", "nodes": [{"label": "API"}]}}
        drawing = (deckd.sketch().line(1, 1, 5, 5).arrow(2, 2, 5, 5, "violet", 2)
                   .rect(10, 5, 30, 24).box(8, 2, 13, 20).circle(20, 8, 5).dot(40, 20, 3)
                   .path([3, 8, 9, 7]).polygon([14, 33, 16, 30, 19, 34], "#FF5544")
                   .curve(1, 3, 2, 9, 5, 6, 8, 2, "#33EE99", 4).arc(90, 30, 8, 180, 300)
                   .text(50, 31, "p95").glyph(30, 10, "server").badge(10, 30, "API")
                   .station(70, 30).value(90, 30, "delay", "mint").hotspot(4, 1, node))
        node["child"]["nodes"].clear()
        image = drawing.build()
        self.assertEqual([m["op"] for m in image["ink"]], [
            "line", "arrow", "rect", "box", "circle", "dot", "path", "polygon", "curve", "arc",
            "text", "glyph", "badge", "station", "value"])
        self.assertEqual(image["ink"][8], {"op": "curve", "points": [1, 3, 2, 9, 5, 6, 8, 2],
                                           "color": "#33EE99", "width": 4})
        self.assertEqual(image["ink"][-1]["text"], image["nodes"][0]["id"])
        self.assertEqual(image["nodes"][0]["child"]["nodes"], [{"label": "API"}])
        image["nodes"][0]["child"]["nodes"].clear()
        image["ink"][0]["points"].clear()
        self.assertEqual(drawing.build()["ink"][0]["points"], [1, 1, 5, 5])
        self.assertTrue(drawing.build()["nodes"][0]["child"]["nodes"])
        for x, y in [(4, 1), (5, 1), (1, 2), (-1, 0), (0.5, 1), (False, 0)]:
            with self.assertRaises(ValueError):
                drawing.hotspot(x, y, node)
        with self.assertRaises(TypeError):
            drawing.line(0.1, 2, 9, 7)
        with self.assertRaises(ValueError):
            drawing.circle(1, 2, 3, width=7)

    def test_cli_rpc_and_render(self) -> None:
        # A separate process checks the transport path, including spaces in the executable's filename.
        png = deckd.png(1, 1, bytes([0, 0, 0, 255]))
        with tempfile.TemporaryDirectory(prefix="deckd local ") as tmp:
            cli = os.path.join(tmp, "deckd")
            with open(cli, "w") as f:
                f.write(f"#!{sys.executable}\n" + """
import sys, json, os
assert sys.argv[1:] in (["easel", "rpc"], ["easel", "render"])
data = json.load(sys.stdin)
assert os.environ["DECKD_EXTENSION_NAME"] == "panel"
with open(os.path.join(os.path.dirname(sys.argv[0]), "calls"), "a") as out:
    print(json.dumps(data), file=out)
if sys.argv[2] == "render":
    sys.stdout.buffer.write(""" + repr(png) + """)
elif data.get("id") == "old":
    print(json.dumps({"ok": False, "error": "revision changed"}))
    sys.exit(1)
else:
    print(json.dumps({"ok": True, "connected": True, "ready": True, "visible": False, "revision": 8,
                      "queued": True, "disposition": "library_only", "reason": "meeting has priority"}))
""")
            os.chmod(cli, 0o700)
            board = {"id": "trigger", "kind": "sketch", "title": "Shipping",
                     "ink": [{"op": "value", "points": [10, 10], "text": "rate"}],
                     "nodes": [{"id": "rate", "x": 0, "y": 0, "label": "Rate", "value": "5/s"}]}
            sample = {"at": "2026-01-01T08:00:00Z", "unit": "ms", "values": [8, 11, 9]}
            update = {"path": ["a", "b"], "revision": 8, "sample": sample, "state": "active"}
            trace = {"path": [], "revision": 9, "trace": ["in", "out"]}
            with patch.dict(os.environ, DECKD_BIN=cli, DECKD_EXTENSION_NAME="panel"):
                e = deckd.Easel()
                self.assertTrue(e.status()["ready"])
                self.assertEqual(e.status("trigger")["revision"], 8)
                self.assertEqual(e.draw(board)["disposition"], "library_only")
                self.assertFalse(e.patch("trigger", update)["visible"])
                e.patch("trigger", trace)
                e.follow("trigger", 0)
                e.clear("trigger")
                self.assertEqual(e.render(board), png)
                with self.assertRaisesRegex(deckd.EaselError, "revision changed") as ctx:
                    e.patch("old", update)
                self.assertFalse(ctx.exception.response["ok"])
            with open(os.path.join(tmp, "calls")) as f:
                self.assertEqual([json.loads(line) for line in f], [
                    {"op": "status"}, {"op": "status", "id": "trigger"}, {"op": "draw", "board": board},
                    {"op": "patch", "id": "trigger", "patch": update},
                    {"op": "patch", "id": "trigger", "patch": trace},
                    {"op": "follow", "id": "trigger", "after": 0, "seconds": 8},
                    {"op": "clear", "id": "trigger"}, board, {"op": "patch", "id": "old", "patch": update}])

    def test_transport_errors_and_input_limits(self) -> None:
        e = deckd.Easel("/nonexistent/deckd")
        with self.assertRaisesRegex(deckd.EaselError, "DECKD_BIN"):
            e.status()
        with patch.object(subprocess, "run") as run:
            for board in ({"source": "Claude"}, {"title": "X" * 33000}, {"value": float("nan")}):
                with self.assertRaises(ValueError):
                    e.draw(board)
            for after, wait in [(-1, 1), (0, 16), (True, 8), (0, 0)]:
                with self.assertRaises(ValueError):
                    e.follow("test", after, wait)
            run.assert_not_called()
            run.return_value = subprocess.CompletedProcess([], 0, b"[]", b"")
            with self.assertRaisesRegex(deckd.EaselError, "Malformed"):
                e.status()
            with self.assertRaisesRegex(deckd.EaselError, "PNG"):
                e.render({"id": "test", "title": "Offline"})
            run.side_effect = subprocess.TimeoutExpired([], 1)
            with self.assertRaisesRegex(deckd.EaselError, "timed out"):
                e.follow("test", 3, 15)
            self.assertEqual(run.call_args.kwargs["timeout"], 20)



class StdoutTest(unittest.TestCase):
    def test_run_by_hand_says_what_it_is(self) -> None:
        prog = ("import sys; sys.path.insert(0, %r)\nimport deckd\n@deckd.tile\nclass Now(deckd.Key):\n    title = 'NOW'\n"
                "deckd.run()\n" % os.path.dirname(os.path.abspath(deckd.__file__)))
        env = {k: v for k, v in os.environ.items() if k != "DECKD_PROTOCOL"}
        done = subprocess.run([sys.executable, "-I", "-c", prog], capture_output=True, text=True, timeout=30, env=env,
                              stdin=subprocess.DEVNULL)
        self.assertEqual(done.returncode, 0)
        self.assertIn("is a deckd extension; deckd runs it", done.stderr)
        line = next(x for x in done.stderr.splitlines() if '"extensions":' in x)
        command = next(iter(json.loads(line.split('"extensions": ', 1)[1]).values()))["command"]
        self.assertEqual(os.path.realpath(command[0]), os.path.realpath(sys.executable), "the same program, by a lasting path")
        self.assertNotIn("/Cellar/", command[0])
        self.assertIn("Tiles: c:now.", done.stderr)
        for stem, want in {"deck": "deck-ext", "Link": "link-ext", "9lives": "ext-9lives", "my deck!": "my-deck",
                           "x" * 40: "x" * 32, "": "mine"}.items():
            self.assertEqual(deckd._extension_name(stem), want, stem)

    def test_print_goes_to_the_log_not_to_deckd(self) -> None:
        """A program that prints while it runs, run as deckd runs it: deckd sees only JSON."""
        here = os.path.dirname(os.path.abspath(__file__))
        prog = (f"import sys; sys.path.insert(0, {here!r}); import deckd\n"
                "@deckd.tile\nclass Now(deckd.Key):\n    def title(self):\n        print('a stray print')\n"
                "        return 'SKY'\n"
                "print('before run goes to stdout, as it would')\n"
                "deckd.run()\n")
        msgs = [{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": {"protocol": 1, "name": "sky"}},
                {"jsonrpc": "2.0", "method": "initialized", "params": {}},
                {"jsonrpc": "2.0", "id": 2, "method": "shutdown"}]
        done = subprocess.run([sys.executable, "-I", "-c", prog], input="\n".join(json.dumps(m) for m in msgs) + "\n",
                              capture_output=True, text=True, timeout=30, env={**os.environ, "DECKD_PROTOCOL": "1"})
        lines = done.stdout.splitlines()
        self.assertEqual(lines[0], "before run goes to stdout, as it would")
        for line in lines[1:]:
            json.loads(line)
        self.assertIn("a stray print", done.stderr)


if __name__ == "__main__":
    unittest.main()
