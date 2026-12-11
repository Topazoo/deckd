"""A focus timer on a key, drawn in plain Python with deckd.py: a ring that empties as the minutes pass, and a
pulsing ring when the time is up, which deckd plays as an animation. Tap the key to start; hold it to stop.

In deckd's settings, and "focus:timer" in the grid:

    "extensions": {"focus": {"command": ["/usr/bin/python3", "/path/to/focus.py"], "settings": {"minutes": 25}}}
"""

import math
import os
import sys
import time

sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), ".."))  # deckd.py; drop once installed
import deckd  # noqa: E402

BLUE, GREEN, GREY = (90, 170, 255), (90, 210, 130), (70, 78, 92)
ends = None  # when the timer ends, as time.time(); None while it is not running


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


PULSE = [ring(1, GREEN, width=6 + 4 * abs(math.sin(i * math.pi / 12))) for i in range(12)]


@deckd.tile  # on home, where the grid says "focus:timer"
class Timer(deckd.Key):
    refresh = 1  # drawn again every second

    def look(self):  # what it shows, worked out together: it all changes with the time
        minutes = deckd.settings.get("minutes", 25)
        if ends is None:
            return {"title": "FOCUS", "icon": "hourglass-medium", "subtitle": f"TAP FOR {minutes} MIN"}
        left = ends - time.time()
        if left > 0:
            m, s = divmod(math.ceil(left), 60)
            return {"title": f"{m}:{s:02d}", "image": ring(left / (minutes * 60), BLUE), "status": "busy",
                    "subtitle": "HOLD TO STOP"}
        return {"title": "DONE", "animation": deckd.Animation(PULSE, fps=12), "status": "done",
                "subtitle": "HOLD TO CLEAR"}

    def on_press(self):
        global ends
        if ends is None:
            ends = time.time() + deckd.settings.get("minutes", 25) * 60
            return "STARTED"

    def on_hold(self):  # it throws the time away, so only a one-second hold runs it
        global ends
        ends = None
        return "STOPPED"


deckd.run(version="1.0.0")
