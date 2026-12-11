"""A count on a key, written with deckd.py: tap the key for its page, ADD ONE with a tap, RESET with a one-second
hold. The page's line says how many chats wait on you.

In deckd's settings ("start" is where the count begins), and "counter:count" in the grid:

    "extensions": {"counter": {"command": ["/usr/bin/python3", "/path/to/counter.py"], "settings": {"start": 10}}}
"""

import os
import sys

sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), ".."))  # deckd.py; drop once installed
import deckd  # noqa: E402

count = 0


@deckd.on_start
def begin():
    global count
    count = deckd.settings.get("start", 0)


@deckd.page
class Counter(deckd.Page):  # BACK and the title come first, then these keys, in order
    title = "COUNTER"

    def subtitle(self, deck):
        return f"{len(deck.waiting_chats)} CHATS WAIT"

    class AddOne(deckd.Key):
        title = "ADD ONE"
        icon = "plus-circle"

        def on_press(self):
            global count
            count += 1
            return "ADDED"

    class Reset(deckd.Key):
        title = "RESET"
        icon = "clock-counter-clockwise"

        def on_hold(self):  # it throws the count away, so only a one-second hold runs it
            global count
            count = 0
            return "RESET"


@deckd.tile  # on home, where the grid says "counter:count"
class Count(deckd.Key):
    style = "number"
    subtitle = "COUNTED"
    opens = Counter

    def title(self):
        return str(count)


deckd.run(version="1.0.0")
