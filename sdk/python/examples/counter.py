"""A count on a key, with deckd.py: tap the key for its page, ADD ONE with a tap, RESET with a one-second hold. The
page's line says how many chats wait on you.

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


@deckd.tile(name="count")
def count_tile():
    return deckd.Key(str(count), kind="count", state="COUNTED", mark="page", tap=deckd.GoTo(count_page), id="count")


@deckd.page(name="count")
def count_page(state):
    waiting = sum(1 for chat in state.chats if chat.lane in ("turn", "decide"))
    return deckd.Page("COUNTER", f"{waiting} CHATS WAIT", [
        deckd.Key("ADD ONE", icon="plus-circle", tap=deckd.Run(add), id="add"),
        deckd.Key("RESET", icon="clock-counter-clockwise", state="HOLD 1 SECOND", hold=deckd.Run(reset), id="reset"),
    ])


@deckd.action
def add(press):
    global count
    if press.dry_run:
        return "DRY RUN"
    count += 1
    return "ADDED"


@deckd.action(effect="do")  # it throws the count away, so only a completed hold runs it
def reset(press):
    global count
    if press.dry_run:
        return "DRY RUN"
    count = 0
    return "RESET"


deckd.serve(version="1.0.0")
