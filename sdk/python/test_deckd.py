"""Tests of deckd.py: an extension served over pipes, as deckd talks to it. Run: python3 -m unittest test_deckd."""

import base64
import io
import json
import os
import queue
import struct
import sys
import tempfile
import threading
import time
import unittest
import zlib

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

import deckd  # noqa: E402


class Deck:
    """deckd's end of the pipes: sends messages to the extension and reads what it sends back."""

    def __init__(self, ext: deckd.Extension) -> None:
        r_in, w_in = os.pipe()
        r_out, w_out = os.pipe()
        self.to_ext = os.fdopen(w_in, "w", buffering=1)
        from_ext = os.fdopen(r_out, "r")
        ext_in, ext_out = os.fdopen(r_in, "r"), os.fdopen(w_out, "w", buffering=1)
        self.got: "queue.Queue[dict]" = queue.Queue()
        self.thread = threading.Thread(target=ext.serve, kwargs={"version": "1.0", "stdin": ext_in, "stdout": ext_out},
                                       daemon=True)
        self.thread.start()
        threading.Thread(target=self._read, args=(from_ext,), daemon=True).start()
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

    def quiet(self, seconds: float = 0.3) -> list:
        """What the extension sends in the next moment."""
        out = []
        end = time.monotonic() + seconds
        while time.monotonic() < end:
            try:
                out.append(self.got.get(timeout=max(0.01, end - time.monotonic())))
            except queue.Empty:
                break
        return out

    def start(self, name: str = "sky", settings: object = None) -> dict:
        i = self.send("initialize", {"protocol": 1, "deckd": "test", "name": name, "settings": settings or {},
                                     "tiles": [{"tile": "now", "places": 1}]}, request=True)
        manifest = self.expect(str(i))["result"]
        self.send("initialized", {})
        return manifest

    def stop(self) -> None:
        i = self.send("shutdown", request=True)
        self.expect(str(i))
        self.to_ext.close()
        self.thread.join(timeout=5)


class ExtensionTest(unittest.TestCase):
    def setUp(self) -> None:
        self.home = tempfile.TemporaryDirectory()
        self.old_home = os.environ.get("HOME")
        os.environ["HOME"] = self.home.name

    def tearDown(self) -> None:
        if self.old_home is not None:
            os.environ["HOME"] = self.old_home
        self.home.cleanup()

    def test_manifest_names_what_it_adds(self) -> None:
        ext = deckd.Extension()

        @ext.tile
        def now(state):
            return deckd.Key("SKY")

        @ext.page
        def week(state, id):
            return deckd.Page("WEEK")

        @ext.action(effect="do")
        def clear_all(press):
            return None

        started = []

        @ext.on_start
        def begin():
            started.append(dict(ext.settings))

        deck = Deck(ext)
        m = deck.start(settings={"city": "north"})
        deck.expect("tiles/set")
        self.assertEqual(started, [{"city": "north"}], "on_start runs once, with the settings, before the first keys")
        self.assertEqual(m, {"protocol": 1, "version": "1.0", "tiles": ["now"], "pages": ["week"],
                             "actions": [{"kind": "clear-all", "effect": "do"}], "subscribe": ["chats", "pullRequests"]})
        self.assertEqual(ext.settings, {"city": "north"})
        self.assertEqual(ext.name, "sky")
        deck.stop()

    def test_tiles_are_sent_when_they_change(self) -> None:
        ext = deckd.Extension()

        @ext.tile
        def now(state):
            return deckd.Key("SKY", state=f"{len(state.chats)} CHATS", lane="turn" if state.chats else "quiet",
                             tap=deckd.GoTo(week, "north"), id="now")

        @ext.page
        def week(state, id):
            return deckd.Page("WEEK", id.upper())

        deck = Deck(ext)
        deck.start()
        first = deck.expect("tiles/set")["params"]
        self.assertEqual(first, {"tile": "now", "keys": [{"face": {"words": "SKY", "state": "0 CHATS"},
                                 "tap": {"kind": "page", "page": "week", "id": "north", "label": "week"}, "id": "now"}]})
        deck.send("state", {"page": "home", "chats": []})
        self.assertEqual([m for m in deck.quiet() if m.get("method") == "tiles/set"], [], "an unchanged tile was sent")
        deck.send("state", {"page": "home", "chats": [{"name": "a", "state": "ANSWER?", "lane": "decide",
                                                         "since": "2026-03-04T10:30:00.123456789Z"}]})
        face = deck.expect("tiles/set")["params"]["keys"][0]["face"]
        self.assertEqual((face["state"], face["lane"]), ("1 CHATS", "turn"))
        deck.stop()

    def test_a_page_is_sent_when_it_opens(self) -> None:
        ext = deckd.Extension()

        @ext.page
        def week(state, id):
            return deckd.Page("WEEK", f"FOR {id.upper()}", [
                deckd.Key("CLEAR", state="HOLD 1 SECOND", hold=deckd.Run(clear, id="7"), hold_for=1.5, id="clear"),
                deckd.Key("COPY", tap=deckd.Copy("text"), id="copy"),
                deckd.Key("SITE", tap=deckd.Open("https://example.com"), mark="out", id="site"),
            ])

        @ext.action(effect="do")
        def clear(press):
            return deckd.Done("CLEARED")

        deck = Deck(ext)
        deck.start()
        deck.send("page/open", {"page": "week", "id": "north"})
        p = deck.expect("page/set")["params"]
        self.assertEqual((p["page"], p["id"], p["title"], p["state"]), ("week", "north", "WEEK", "FOR NORTH"))
        self.assertEqual(p["keys"][0], {"face": {"words": "CLEAR", "state": "HOLD 1 SECOND"},
                                        "hold": {"kind": "clear", "id": "7"}, "holdMs": 1500, "id": "clear"})
        self.assertEqual(p["keys"][1]["tap"], {"kind": "copy", "text": "text"})
        self.assertEqual(p["keys"][2]["tap"], {"kind": "open", "link": "https://example.com"})
        self.assertEqual(p["keys"][2]["face"]["mark"], "out")
        deck.stop()

    def test_actions_answer(self) -> None:
        ext = deckd.Extension()
        ran = []

        @ext.action
        def ping(press):
            return "PONG"

        @ext.action(effect="do")
        def clear(press):
            if press.dry_run:
                return deckd.Done("DRY RUN")
            ran.append(press.id)
            return deckd.Done("CLEARED", lines=["CLEARED", press.id])

        @ext.action
        def broken(press):
            raise RuntimeError("a bug")

        @ext.action
        def refuse(press):
            return deckd.Done("NOPE", ok=False)

        deck = Deck(ext)
        deck.start()
        for params, want in [
            ({"kind": "ping"}, {"ok": True, "word": "PONG"}),
            ({"kind": "clear", "id": "7", "dryRun": True}, {"ok": True, "word": "DRY RUN"}),
            ({"kind": "clear", "id": "7"}, {"ok": True, "word": "CLEARED", "lines": ["CLEARED", "7"]}),
            ({"kind": "broken"}, {"ok": False, "word": "FAILED"}),
            ({"kind": "refuse"}, {"ok": False, "word": "NOPE"}),
            ({"kind": "nobody"}, {"ok": False, "word": "UNKNOWN"}),
        ]:
            i = deck.send("action/run", params, request=True)
            self.assertEqual(deck.expect(str(i))["result"], want, params)
        self.assertEqual(ran, ["7"])
        deck.stop()

    def test_a_tile_that_fails_says_so_on_its_key(self) -> None:
        ext = deckd.Extension()

        @ext.tile
        def now(state):
            return deckd.Key("SKY", lane="purple")

        deck = Deck(ext)
        deck.start()
        face = deck.expect("tiles/set")["params"]["keys"][0]["face"]
        self.assertEqual((face["words"], face["state"], face["lane"]), ("TILE FAILED", "NOW", "notice"))
        deck.stop()

    def test_a_tile_runs_again_every_so_often_and_on_refresh(self) -> None:
        ext = deckd.Extension()
        count = [0]

        @ext.tile(every=0.3)
        def now():
            count[0] += 1
            return deckd.Key(str(count[0]), kind="count", state="TICKS")

        deck = Deck(ext)
        deck.start()
        self.assertEqual(deck.expect("tiles/set")["params"]["keys"][0]["face"]["words"], "1")
        self.assertEqual(deck.expect("tiles/set", timeout=2)["params"]["keys"][0]["face"]["words"], "2")
        ext.refresh()
        self.assertEqual(deck.expect("tiles/set")["params"]["keys"][0]["face"]["words"], "3")
        deck.stop()

    def test_pictures(self) -> None:
        ext = deckd.Extension()
        small = deckd.png(2, 2, bytes([255, 0, 0, 255] * 4))
        frames = [deckd.png(4, 4, bytes([0, 0, v, 255] * 16)) for v in (60, 120, 180)]

        @ext.tile
        def now():
            return [deckd.Key("SUN", image=small), deckd.Key("SPIN", frames=frames, fps=12),
                    deckd.Key("FILE", image="~/deck/sun.gif"), deckd.Key(kind="picture", image="https://example.com/a.png")]

        deck = Deck(ext)
        deck.start()
        faces = [k["face"] for k in deck.expect("tiles/set")["params"]["keys"]]
        self.assertEqual(faces[0]["image"], "data:image/png;base64," + base64.b64encode(small).decode())
        self.assertEqual(faces[1]["fps"], 12)
        self.assertEqual(len(faces[1]["frames"]), 3)
        for path, data in zip(faces[1]["frames"], frames):
            self.assertTrue(path.startswith(os.path.join(self.home.name, ".deckd", "extensions", "sky")), path)
            with open(path, "rb") as f:
                self.assertEqual(f.read(), data)
        self.assertEqual(faces[2]["image"], "~/deck/sun.gif")
        self.assertEqual((faces[3]["kind"], faces[3]["image"]), ("picture", "https://example.com/a.png"))
        deck.stop()


class PieceTest(unittest.TestCase):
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

    def test_a_key_says_what_it_cannot_be(self) -> None:
        for bad in [dict(lane="purple"), dict(kind="meter"), dict(mark="star"), dict(hold_for=6), dict(fps=90)]:
            with self.assertRaises(ValueError, msg=bad):
                deckd.Key("X", **bad)

    def test_names(self) -> None:
        ext = deckd.Extension()
        ext.tile(lambda: None, name="Big_Sky")
        self.assertIn("big-sky", ext.tiles)
        for bad in ["", "a:b", "x" * 33]:
            with self.assertRaises(ValueError, msg=bad):
                ext.tile(lambda: None, name=bad)
        with self.assertRaises(ValueError):
            ext.tile(lambda: None, name="big-sky")

    def test_state_reads_deckds_json(self) -> None:
        s = deckd.State({"page": "sky:week", "id": "north", "chats": [{"name": "a", "lane": "decide",
                         "since": "2026-03-04T10:30:00.5Z"}], "pullRequests": [{"repo": "acme/a", "number": 3, "open": True}]})
        self.assertEqual((s.page, s.id, s.chats[0].lane, s.pull_requests[0].number), ("sky:week", "north", "decide", 3))
        self.assertEqual(s.chats[0].since.microsecond, 500000)
        self.assertEqual(deckd.State().page, "home")


class StdoutTest(unittest.TestCase):
    def test_print_goes_to_the_log_not_to_deckd(self) -> None:
        """A program that prints while it serves, run as deckd runs it: deckd sees only JSON."""
        import subprocess
        here = os.path.dirname(os.path.abspath(__file__))
        prog = (f"import sys; sys.path.insert(0, {here!r}); import deckd\n"
                "@deckd.tile\ndef now():\n    print('a stray print')\n    return deckd.Key('SKY')\n"
                "print('before serve goes to stdout, as it would')\n"
                "deckd.serve()\n")
        msgs = [{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": {"protocol": 1, "name": "sky"}},
                {"jsonrpc": "2.0", "method": "initialized", "params": {}},
                {"jsonrpc": "2.0", "id": 2, "method": "shutdown"}]
        done = subprocess.run([sys.executable, "-I", "-c", prog], input="\n".join(json.dumps(m) for m in msgs) + "\n",
                              capture_output=True, text=True, timeout=30)
        lines = done.stdout.splitlines()
        self.assertEqual(lines[0], "before serve goes to stdout, as it would")
        for line in lines[1:]:
            json.loads(line)  # every line after serve() starts is a message
        self.assertIn("a stray print", done.stderr)


if __name__ == "__main__":
    unittest.main()
