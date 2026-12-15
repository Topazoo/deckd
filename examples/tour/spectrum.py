"""A 25-band meter driven by a simulated signal. No audio input is used."""
import math
import sys
import threading
import time
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "sdk" / "python"))
import deckd

BANDS = 25


def signal(t):
    """Return one level from 0 to 1 for each bar at time t in seconds."""
    left = .24 + .21 * math.sin(t * 3.4 - .68)
    right = .77 + .16 * math.cos(t * 4 + .3)
    sweep = .5 - .42 * math.cos(t * 2.8)
    envelope = .84 + .16 * math.cos(4 * t)
    values = []
    for n in range(BANDS):
        x = n / (BANDS - 1)
        a = .54 * math.exp(-((x - left) / .15) ** 2)
        b = .50 * math.exp(-((x - right) / .12) ** 2)
        c = .37 * math.exp(-((x - sweep) / .15) ** 2)
        tremor = .125 * math.sin(20*t + 8*n) + .08 * math.sin(15*t - 3*n) + .06 * math.cos(5*t + .8*n)
        level = (.27 + a + b + c + tremor + .10 * math.sin(9*t)) * envelope
        values.append(max(.08, min(1., level)))
    return values


@deckd.page(on_call="yield")
class Spectrum(deckd.Page):
    title = "Spectrum"
    subtitle = "25 bands"

    def on_show(self):
        # Refresh at 20 Hz only while the page is visible. The host animates between samples.
        self._levels = signal(0)
        self._stop = stop = threading.Event()
        began = time.monotonic()

        def animate():
            while not stop.wait(.05):
                self._levels = signal(time.monotonic() - began)
                deckd.refresh()

        threading.Thread(target=animate, daemon=True).start()

    def on_hide(self):
        self._stop.set()

    on_suspend = on_hide
    on_resume = on_show

    class Level(deckd.Key):
        title = "Level"
        style = "dial"
        colors = ["#119DFA", "#31FFDB", "#FFED76"]

        def progress(self):
            return sum(self.page._levels) / BANDS

    class Peak(deckd.Key):
        title = "Peak"
        style = "meter"
        colors = ["#33E0F7", "#B07AEF", "#FF6482"]

        def progress(self):
            return max(self.page._levels)

    class Live(deckd.Key):
        title = "Signal"
        icon = "microphone"
        progress = deckd.LOADING
        colors = ["#62E7FF"]

    class Bars(deckd.Key):
        style = "levels"
        colors = ["#5340EF", "#136DFF", "#00EDFF", "#4CFFCF", "#FFE764", "#FF426C"]
        segments = True
        peaks = True

        def levels(self):
            return self.page._levels

    layout = [
        [deckd.Back, deckd.Title, Level, Peak, Live],
        [Bars, Bars, Bars, Bars, Bars],
        [Bars, Bars, Bars, Bars, Bars],
    ]


@deckd.tile
class Open(deckd.Key):
    title = "Signal"
    icon = "microphone"
    opens = Spectrum


deckd.run()
