"""A focus timer on a key, drawn in plain Python with deckd.py: a ring that empties as the minutes pass, and a
pulsing ring when the time is up, which deckd plays as an animation.

Tap the key to start; hold it to stop. In deckd's settings, and "focus:timer" in the grid:

    "extensions": {"focus": {"command": ["/usr/bin/python3", "/path/to/focus.py"], "settings": {"minutes": 25}}}
"""

import math
import os
import sys
import time

sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), ".."))  # deckd.py; drop once installed
import deckd  # noqa: E402

BLUE, GREEN, GREY = (90, 170, 255), (90, 210, 130), (70, 78, 92)
minutes = 25
ends = None  # when the timer ends, as time.time(); None when it is not running
pulse = []  # the frames shown when the time is up


def ring(full, colour, width=10):
    """A ring 96 pixels across, `full` of it (0 to 1) in colour from the top, clockwise; the rest grey."""
    size, outer = 96, 44
    px = bytearray(size * size * 4)
    for y in range(size):
        for x in range(size):
            dx, dy = x + 0.5 - size / 2, y + 0.5 - size / 2
            if outer - width <= math.hypot(dx, dy) <= outer:
                turn = (math.atan2(dx, -dy) / (2 * math.pi)) % 1
                i = (y * size + x) * 4
                px[i:i + 4] = bytes((*(colour if turn <= full else GREY), 255))
    return deckd.png(size, size, bytes(px))


@deckd.on_start
def begin():
    global minutes, pulse
    minutes = deckd.settings.get("minutes", 25)
    pulse = [ring(1, GREEN, width=6 + 4 * abs(math.sin(i * math.pi / 12))) for i in range(12)]


@deckd.tile(name="timer", every=1)
def timer():
    if ends is None:
        return deckd.Key("FOCUS", icon="hourglass-medium", state=f"TAP FOR {minutes} MIN", tap=deckd.Run(start),
                         id="timer")
    left = ends - time.time()
    if left <= 0:
        return deckd.Key("DONE", frames=pulse, fps=12, lane="ok", state="HOLD TO CLEAR", hold=deckd.Run(stop),
                         id="timer:done")
    m, s = divmod(math.ceil(left), 60)
    return deckd.Key(f"{m}:{s:02d}", image=ring(left / (minutes * 60), BLUE), lane="work", state="HOLD TO STOP",
                     hold=deckd.Run(stop), id="timer:running")


@deckd.action
def start(press):
    global ends
    if press.dry_run:
        return "DRY RUN"
    ends = time.time() + minutes * 60
    return "STARTED"


@deckd.action(effect="do")  # it throws the time away, so only a completed hold runs it
def stop(press):
    global ends
    if press.dry_run:
        return "DRY RUN"
    ends = None
    return "STOPPED"


deckd.serve(version="1.0.0")
