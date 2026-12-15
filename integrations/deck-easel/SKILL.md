---
name: deck-easel
description: Use the local Stream Deck proactively for current steps, plans, custom illustrations, flowcharts, dependencies, comparisons, trends and anything easier to understand visually. Draw early and revise as work progresses. Skip trivial replies and duplicate dashboard summaries.
---

# Show the work as it happens

Use the local deck_easel tools without waiting for the user to ask. Check deck_status once unless the current prompt hook confirms readiness. Honor silence. If off or unavailable, continue in chat. Keep the chat explanation complete.

- **Working through a task** — As soon as the meaningful steps are clear, publish a plan. Include the current step and what follows. A useful short plan earns a drawing even if the user only asked you to do the work. Mark one step active. Change its state at a milestone or blocker, update the next step and finish with accurate outcomes.
- **Advising on next steps** — When the answer has ordered steps, publish the plan before answering, even for a brief reply. Mark only known completions as done. Keep an unconfirmed gate ahead of the action it controls. When the user reports progress, move the highlight on the same board.
- **Explaining something** — Draw whatever becomes easier to understand when seen, including a branch, feedback loop, decision, timeline, trade-off, dependency or measured change. Draw when the relationship becomes clear, even midway through a turn.
- **Stay selective** — Skip greetings, single facts, files or commands one at a time, decorative progress, and routine PR, usage and Slack counts already on the deck. Show observable work and public conclusions only. Never put private reasoning or identifying data on the keys.

## Start with one illustrated deck_draw call

Choose by meaning. Start directly in the useful view. For a spatial idea, draw a custom sketch with a clear reading direction and one highlighted relationship. For a standard arrangement, send short facts and let the renderer place them. Reserve the skyline for navigating multiple genuinely different perspectives.

| What the reader needs | kind and input |
|---|---|
| Track the task and current step | plan with short steps in order. Give each a stable ID and mark one active. |
| Show a unique shape, a route through a system, a retry loop or a measurement at a specific point | sketch with layered ink, live value labels and tap targets. Use the [canvas guide](references/draw.md) and [illustrated example](examples/orbit-transfer.json). |
| Follow a request or ordered process | metro with 2–5 stops in order. Use trace for the route that matters. |
| See which services depend on one thing | orbit with the hub first and 2–4 dependent nodes. Use meaningful icons. |
| Explain a single subject | spotlight with the subject first and 1–2 related facts. Its expression follows the subject's state. |
| Find the bottleneck | waterfall with 2–4 consecutive, non-overlapping durations in one unit. |
| Weigh alternatives | compare with 2–4 nonnegative values in the same unit, such as 80 ms and 50 ms. |
| Inspect a change over time | trend with one named node containing a timestamped sample of 3–30 points. |
| Switch perspectives | skyline with 2–3 labeled destinations, each containing a child view. |

Example of a plan at the verification stage

```json
{"id":"change-demo","title":"Import fix","kind":"plan","purpose":"Which checks remain before release?","nodes":[{"id":"isolate","label":"Isolate","state":"done"},{"id":"fix","label":"Fix","state":"done"},{"id":"verify","label":"Verify","state":"active","detail":"Check both the normal and retry paths."},{"id":"release","label":"Release"}]}
```

Example with illustrative data only

```json
{"id":"timing-demo","title":"Demo delay","purpose":"Where did the time go?","kind":"waterfall","nodes":[{"label":"API","value":"80 ms"},{"id":"wait","label":"Queue","value":"600 ms","detail":"Three quarters of this example is waiting."},{"label":"Worker","value":"120 ms"}]}
```

Use the board ID from the current prompt hook when available. Otherwise choose a distinct short slug for this chat. State a stable question in purpose. Keep changing numbers in the nodes so the question stays current. Use stable node IDs for edits. Keep one active subject, distinct one- or two-word labels (aim for eight characters), and one observation per key. Preserve uncertainty. Omit coordinates for automatic placement. Use flow for labeled forks, plan for ordered steps, system for complex dependencies and list for independent items.

## Draw a custom illustration

Compose `kind="sketch"` on a continuous 100 × 40 canvas across the ten drawing keys. Position key subjects at x = 10, 30, 50, 70 or 90 and y = 10 or 30. Draw filled polygons first, then paths, curves or arcs, then readable labels. Use a vivid accent to trace the important route. Put hotspots at key cells x = 0–4 and y = 0–1. A tap opens a detail, another sketch or any other panel. Bind a `value` mark to a local node ID so a patch changes the reading in place.

Here a demo circuit shows a retry returning to a worker. The upper path is the normal route. The lower loop carries the delay.

```json
{"id":"retry-demo","title":"Retry demo","kind":"sketch","purpose":"Where does a failed batch wait before trying again?","ink":[{"op":"glyph","text":"queue","points":[10,10]},{"op":"arrow","points":[17,10,42,10],"color":"mint"},{"op":"glyph","text":"agent","points":[50,10],"color":"white"},{"op":"arrow","points":[58,10,82,10],"color":"mint"},{"op":"glyph","text":"db","points":[90,10],"color":"mint"},{"op":"curve","points":[55,16,63,20,90,17,90,30],"color":"#FF9252","width":3},{"op":"path","points":[90,30,19,30,10,26],"color":"#FF9252","width":2},{"op":"arrow","points":[10,26,10,16],"color":"#FF9252","width":2},{"op":"badge","text":"Error","points":[90,30],"color":"#FF9252"},{"op":"box","points":[42,26,58,36],"color":"black"},{"op":"value","text":"wait","points":[50,30],"color":"amber"},{"op":"text","text":"Retry","points":[30,35],"color":"amber"}],"nodes":[{"id":"worker","label":"Worker","x":2,"y":0,"detail":"The worker retries transient errors after a delay."},{"id":"wait","label":"Backoff","value":"2 s","state":"active","x":2,"y":1,"detail":"The batch waits before it re-enters the queue."},{"id":"fail","label":"Error","x":4,"y":1,"detail":"Check whether the error is transient before retrying."}]}
```

## Revise as evidence changes

- Put useful evidence or another view in detail or child. A tap is navigation only. Never use a tap as authorization.
- Inspect disposition, scene, advice, visible and queued. During meetings the library can accept updates while controls stay visible. Only claim a board is on screen if visible is true. Respect dismissal and Manual mode. If an unusual composition needs a visual check, deck_draw with preview true returns a PNG without publishing. Omit preview to publish. Standard scenes need no preview call.
- Use deck_patch with current revision and stable path to replace one reading, state, detail, child or trace. The illustration recomputes. Redraw the same ID once when moving the active step between nodes, when several facts change together, or when the topology changes. Avoid unchanged updates. On conflicts, reconcile using deck_status. Respect an open branch. Use deck_follow once only for an interactive walkthrough.
- Send only safe aggregates, verified observations or clearly identified simulations. Omit credentials, links, identifying details, raw logs and private reasoning. Relay an authorized measurement as value or sample. Independent AWS refresh requires a physical hold.

[Short recipes](references/scenes.md) cover nesting, revisions, live evidence and custom symbols. [Freeform drawing](references/draw.md) covers graph and sketch coordinates.
