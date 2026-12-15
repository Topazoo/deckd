"""A local focus timer. Tap a preset, then Start. Pause to change it. Hold Reset."""
import sys
from math import ceil
from pathlib import Path
from time import monotonic

sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "sdk" / "python"))
import deckd
from deckd import Back, Title

minutes, remaining, until = 10, 600, None


def left():
    return max(0, ceil(until - monotonic())) if until else remaining


def preset(n):
    class Preset(deckd.Key):
        title = str(n)
        style = "number"

        def subtitle(self):
            return "Selected" if minutes == n else "min"

        def status(self):
            return "your-turn" if minutes == n else "idle"

        def on_press(self):
            global minutes, remaining, until
            if until and left():
                return "PAUSE FIRST"
            minutes, remaining, until = n, n * 60, None
            return "SET"

    Preset.__name__ = f"M{n}"
    return Preset


@deckd.page(on_call="yield")
class Focus(deckd.Page):
    title = "Focus"
    stay = True

    def subtitle(self):
        if left() == 0:
            return "Time up"
        return "Running" if until else "Ready"

    M5, M10, M15 = map(preset, (5, 10, 15))
    M20, M25, M30 = map(preset, (20, 25, 30))
    M40, M45, M60 = map(preset, (40, 45, 60))

    class Clock(deckd.Key):
        title = "Left"
        style = "dial"
        colors = ["#FFBB42", "#21FAD1"]
        refresh = 1

        def look(self):
            seconds = left()
            return dict(progress=seconds / (minutes * 60),
                        reading=f"{seconds//60}:{seconds%60:02}")

    class Start(deckd.Key):
        title, icon, status = "Start", "hourglass-medium", "done"

        def on_press(self):
            global until
            if not until or not left():
                until = monotonic() + (left() or minutes * 60)
            return "STARTED"

        def look(self):
            if until and left():
                return dict(title="Running", progress=deckd.LOADING, colors=["#36F5BC"])
            return {}

    class Pause(deckd.Key):
        title, icon, status = "Pause", "coffee", "warning"

        def on_press(self):
            global remaining, until
            remaining, until = left(), None
            return "PAUSED"

    class Reset(deckd.Key):
        title, icon = "Reset", "clock-counter-clockwise"

        def on_hold(self):
            global remaining, until
            remaining, until = minutes * 60, None
            return "RESET"

    layout = [
        [Back,  M5,  M10, M15, Start],
        [Title, M20, M25, M30, Pause],
        [Clock, M40, M45, M60, Reset],
    ]


@deckd.tile
class Open(deckd.Key):
    title = "Focus"
    icon = "hourglass-medium"
    opens = Focus


deckd.run()
