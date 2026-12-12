"""An equalizer across a page of keys, from a made-up signal: twenty bars of LED blocks, green at the bottom to red at
the top, with peaks that deckd holds and lets fall. A thread works out new levels twenty times a second and asks for
a new draw; deckd eases the bars between draws, so they move smoothly however often the numbers come.

On home, EQUALIZER is a small equalizer of its own; a tap opens the SOUND page, where the bars stand across the two
bottom rows, LEVEL is a meter of how loud it is overall, and a tap on PAUSE stops the signal.

In deckd's settings, and "eq:equalizer" in the grid:

    "extensions": {"eq": {"command": ["/usr/bin/python3", "/path/to/equalizer.py"]}}
"""

import math
import os
import sys
import threading
import time

sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), ".."))  # deckd.py; drop once installed
import deckd  # noqa: E402

BARS = 20
levels = [0.0] * BARS
paused = False


def signal(t):
    """A made-up signal at t seconds: a hump in the low middle, a beat, and a quicker shimmer."""
    out = []
    for i in range(BARS):
        x = i / BARS
        hump = 0.62 * math.exp(-((x - 0.3) ** 2) / 0.06)
        beat = 0.22 * math.sin(2 * math.pi * (1.1 * t + x * 0.4)) ** 2
        shimmer = 0.12 * math.sin(2 * math.pi * (3.7 * t + i * 0.37)) + 0.08 * math.sin(2 * math.pi * (5.3 * t + i * 0.71))
        out.append(max(0.04, min(1.0, 0.12 + hump + beat + shimmer)))
    return out


@deckd.on_start
def start():
    def run():
        began = time.time()
        while True:
            if not paused:
                levels[:] = signal(time.time() - began)
                deckd.refresh()  # every tile and page on show is drawn again with the new levels
            time.sleep(0.05)

    threading.Thread(target=run, daemon=True).start()


@deckd.page
class Sound(deckd.Page):
    title = "SOUND"

    class Level(deckd.Key):
        style = "meter"
        title = "LEVEL"
        warn_at, alert_at = 0.6, 0.75  # amber, then red, when it is loud overall

        def progress(self):
            return sum(levels) / BARS

    class Pause(deckd.Key):
        subtitle = "THE SIGNAL"

        def title(self):
            return "PLAY" if paused else "PAUSE"

        def on_press(self):
            global paused
            paused = not paused

    class Bars(deckd.Key):
        style = "levels"
        segments, peaks, colors = True, True, deckd.SPECTRUM

        def levels(self):
            return levels

    layout = [  # named over the two bottom rows, the bars stand across those ten keys
        [deckd.Back, deckd.Title, Level, Pause, deckd.Blank],
        [Bars, Bars, Bars, Bars, Bars],
        [Bars, Bars, Bars, Bars, Bars],
    ]


@deckd.tile  # on home, where the grid says "eq:equalizer"
class Equalizer(deckd.Key):
    style = "levels"
    colors = deckd.SPECTRUM
    opens = Sound

    def levels(self):
        return levels[::4]  # five of the twenty bars, small


deckd.run()
