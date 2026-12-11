#!/usr/bin/env python3
"""A deckd extension in Python with no library: a counter on a key.

deckd starts it from the settings,

    "extensions": {"counter": {"command": ["/usr/bin/python3", "/path/to/counter.py"], "settings": {"start": 10}}}

and "counter:count" in the grid places its key; "start", if given, is where the count begins. A tap opens its page: ADD ONE (a tap) and RESET (a one-second hold,
since it throws the count away). The page's line says how many chats wait on you.

It speaks the extension protocol (docs/protocol.md): JSON-RPC 2.0, one message per line, on its standard input and
output. Anything it prints on standard error goes to deckd's log.
"""
import json
import sys

count = 0
waiting = 0  # chats whose lane says they wait on you
open_pages = set()  # the pages on show, by (page, id)


def send(message):
    message["jsonrpc"] = "2.0"
    sys.stdout.write(json.dumps(message) + "\n")
    sys.stdout.flush()


def notify(method, params):
    send({"method": method, "params": params})


def answer(msg_id, result):
    send({"id": msg_id, "result": result})


def show_tile():
    notify("tiles/set", {"tile": "count", "keys": [{
        "face": {"kind": "count", "words": str(count), "state": "COUNTED", "mark": "page"},
        "tap": {"kind": "page", "page": "count"},
        "id": "count",
    }]})


def show_page(page_id):
    notify("page/set", {"page": "count", "id": page_id, "title": "COUNTER", "state": f"{waiting} CHATS WAIT",
                        "keys": [
                            {"face": {"icon": "plus-circle", "words": "ADD ONE"},
                             "tap": {"kind": "add"}, "id": "add"},
                            {"face": {"icon": "clock-counter-clockwise", "words": "RESET", "state": "HOLD 1 SECOND"},
                             "hold": {"kind": "reset"}, "id": "reset"},
                        ]})


def show():
    show_tile()
    for page, page_id in open_pages:
        show_page(page_id)


def run(action):
    """Runs one of its actions; deckd has already checked the press (a reset only from a completed hold)."""
    global count
    if action.get("dryRun"):
        return {"ok": True, "word": "DRY RUN"}
    if action["kind"] == "add":
        count += 1
        return {"ok": True, "word": "ADDED"}
    count = 0
    return {"ok": True, "word": "RESET"}


for line in sys.stdin:  # ends when deckd closes its input: time to exit
    msg = json.loads(line)
    method, params = msg.get("method"), msg.get("params") or {}
    if method == "initialize":
        count = (params.get("settings") or {}).get("start", 0)
        answer(msg["id"], {
            "protocol": 1, "version": "1.0.0",
            "tiles": ["count"], "pages": ["count"],
            "actions": [{"kind": "add", "effect": "go"}, {"kind": "reset", "effect": "do"}],
            "subscribe": ["chats"],
        })
        show_tile()
    elif method == "state":
        waiting = sum(1 for chat in params.get("chats", []) if chat["lane"] in ("turn", "decide"))
        show()
    elif method == "page/open":
        open_pages.add((params["page"], params.get("id", "")))
        show_page(params.get("id", ""))
    elif method == "page/close":
        open_pages.discard((params["page"], params.get("id", "")))
    elif method == "action/run":
        answer(msg["id"], run(params))
        show()
    elif method == "shutdown":
        answer(msg["id"], None)
