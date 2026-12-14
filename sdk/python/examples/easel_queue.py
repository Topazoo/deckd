"""A synthetic queue burst. By default print the board as JSON, without contacting the deck.

Use --render PATH for a local PNG. With --publish, send the drawing and one example revision.
"""

import argparse
import json
from pathlib import Path
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent.parent))
import deckd  # noqa: E402


def board() -> deckd.Board:
    # The graph is the earlier burst. Only the independent live count changes.
    ink = deckd.sketch()
    cyan, violet = "#45EEFF", "#B693FF"
    for x, icon, label, color in [(10, "web", "Ingest", cyan), (30, "queue", "Queue", "amber"),
                                  (50, "server", "Worker", violet), (70, "db", "Store", "mint")]:
        if x > 10:
            ink.arrow(x - 14, 8, x - 6, 8, color, 2)
        ink.glyph(x, 8, icon, color).text(x, 16, label)
    ink.hotspot(1, 0, {
        "id": "queue", "label": "Queue", "child": {
            "title": "Demo burst rates", "kind": "compare",
            "nodes": [{"label": "Ingest", "value": "480 jobs/s"}, {"label": "Worker", "value": "120 jobs/s"}],
        },
    })

    # The amber peak is a second tap target. The curve illustrates the drain.
    ink.polygon([2, 37, 12, 36, 24, 33, 30, 23, 43, 30, 58, 34, 76, 37], "#173D55")
    ink.path([2, 37, 12, 36, 24, 33, 30, 23], cyan, 2)
    ink.curve(30, 23, 42, 32, 55, 36, 76, 37, "mint", 2)
    ink.dot(30, 23, 1, "amber").text(10, 26, "Burst", cyan).text(70, 26, "Drain", "mint")
    ink.hotspot(1, 1, {"id": "peak", "label": "Peak", "detail": "One second at 480 in and 120 out added 360 jobs."})

    # Each key is 20 x 20 canvas units. The lower right key is cell (4, 1).
    ink.badge(90, 10, "Pending", "amber")
    ink.arc(90, 30, 8, 130, 280, "amber", 2).value(90, 30, "pending")
    ink.hotspot(4, 1, {"id": "pending", "label": "Pending", "value": "360", "detail": "Simulated jobs left to process."})
    return {"id": "queue-demo", "title": "Queue demo", "purpose": "What caused the backlog and how much remains?",
            **ink.build()}


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--render", type=Path)
    mode.add_argument("--publish", action="store_true")
    args = parser.parse_args()
    drawing = board()
    if args.render:
        args.render.write_bytes(deckd.easel.render(drawing))
    elif args.publish:
        first = deckd.easel.draw(drawing)
        # A real source would send this patch when the next observation arrives.
        latest = deckd.easel.patch(drawing["id"], {"path": ["pending"], "revision": first["revision"], "value": "240"})
        print(json.dumps(latest))
    else:
        print(json.dumps(drawing))


if __name__ == "__main__":
    main()
