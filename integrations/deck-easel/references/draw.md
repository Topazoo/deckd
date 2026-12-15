# Drawing examples

A first drawing can explain which fork matters. In this example the request has a fallback. Omit `edges` for a simple sequential plan. Lists carry no edges.

```json
{"id":"cache-a3f2","purpose":"What keeps reads working during a cache miss?","title":"Cache miss","kind":"flow","trace":["app","cache","origin"],"nodes":[{"id":"app","label":"Read","icon":"web"},{"id":"cache","label":"Cache","icon":"db","state":"active"},{"id":"fast","label":"Return","state":"done"},{"id":"origin","label":"Origin","child":{"title":"Fallback","kind":"list","nodes":[{"id":"limit","label":"Time limit","detail":"Cap the wait for the primary store."},{"id":"safe","label":"Stale copy","detail":"Allow a stale result only for eligible reads."}]}}],"edges":[{"from":"app","to":"cache"},{"from":"cache","to":"fast","label":"hit"},{"from":"cache","to":"origin","label":"miss"}]}
```

Change the route with `deck_patch` using the enclosing panel path. Use the revision returned by the last tool call.

```json
{"id":"cache-a3f2","path":[],"revision":1,"trace":["app","cache","fast"]}
```

Update a single step without losing another person's place. Here the numeric value is illustrative.

```json
{"id":"cache-a3f2","path":["origin","limit"],"revision":2,"value":"250 ms","state":"done"}
```

For a measured series pass `sample` with `values` in oldest-to-newest order, a short `unit`, and `at` equal to the latest observation in RFC 3339 UTC. Use observed values and time. A sample has 1–30 numbers. Tapping this node opens its chart. Use one of `value`, `sample` or `metric` per node.

## Freeform drawing

A sketch has a 100 × 40 coordinate grid. Key centers are x = 10, 30, 50, 70, 90 and y = 10 or 30. Each LCD spans 20 × 20 units with a physical gap to the next one. Straight lines and curves pass behind the gaps. Label the important turn. Give a hotspot a matching key cell using x = 0–4 and y = 0–1. Every node can open a detail, a chart or another original drawing.

```json
{"id":"burst-a3f2","kind":"sketch","title":"Queue shape","purpose":"Why can a short burst create a long drain?","ink":[{"op":"path","points":[2,32,21,32,29,5,46,11,64,21,86,31,98,32],"color":"cyan"},{"op":"dot","points":[29,5,1],"color":"amber"},{"op":"text","text":"Peak","points":[30,13]},{"op":"text","text":"Drain","points":[70,30]}],"nodes":[{"id":"peak","x":1,"y":0,"label":"Peak","detail":"Illustrative curve. Arrivals briefly outpaced the workers."}]}
```

### Ink

Marks are painted in array order. Use integer coordinates x = 0–99 and y = 0–39, increasing to the right and down. Start with the backdrop, add landmarks and routes, then finish with labels. A sketch may contain ink alone. For numeric data, place a value label over a contrasting fill. Send the board to `deck_draw` with `preview=true` to review the keys at actual size before showing it.

| op | points | What appears |
|---|---|---|
| line, arrow | [x1,y1,x2,y2] | A stroke between endpoints. The arrowhead is at the second point. |
| path | [x1,y1,x2,y2,…] | 2–32 connected vertices. Repeat the first vertex at the end for a closed outline. |
| polygon | [x1,y1,x2,y2,x3,y3,…] | A filled shape with 3–32 vertices. The last point joins the first. |
| curve | [x1,y1,cx1,cy1,cx2,cy2,x2,y2] | A cubic Bézier. Pull the first and last ends toward their respective control points. |
| arc | [x,y,radius,start,sweep] | Start 0–359 degrees clockwise from the right. Sweep 1–360 degrees clockwise. A top semicircle uses start 180 and sweep 180. |
| circle, dot | [x,y,radius] | An outline or filled disk. For these and arcs, radius is 1–50 units. |
| rect, box | [x1,y1,x2,y2] | An outline or filled shape between opposite corners. |
| text | [x,y] | Center the caption in `text`, up to 24 characters. The renderer keeps it on one key. Shorter is clearer. |
| value | [x,y] | Set `text` to a node ID in this panel. Displays its current value, authorized reading, sample or freshness status. A missing value is a dash. |
| glyph | [x,y] | Put an icon name from the node schema in `text`. Leave five units of margin on each side within the key. |
| station | [x,y] | A ring and center dot. Leave four units of margin. |
| badge | [x,y] | A framed caption of 1–9 characters in `text`. Use the horizontal key center and local y = 5–14. |

Set `color` to cyan, amber, violet, red, mint, white, blue, slate, black, orange or an opaque six-digit RGB hex string such as `#82FFE2`. Set `width` to 1–6 pixels at native size for line, arrow, path, curve, arc, circle or rect. Use a wider stroke for a selected route. Text has its own automatic size.

A panel allows up to 64 expanded marks. A glyph reserves four, a badge or station three, other marks one. The 256-vertex budget includes paths, polygons, the four points of each curve and 24 vertices per glyph. Aim for at most two short labels per key, separated vertically by at least six logical units. Give the eye a clear route through large illustrations.

### Bind custom art to data

In the [orbital relay example](../examples/orbit-transfer.json), two colored beams connect ground stations to a satellite. A tap on the satellite opens the measurement steps. Tapping a reading explains its meaning. To update the downlink on a published copy after a simulated change, substitute the board ID and revision returned by the host.

```json
{"id":"relay-demo","path":["down"],"revision":1,"value":"31 ms","state":"idle"}
```

The `value` mark redraws automatically. The stroke geometry stays in place. When a changed measurement must also move a shape, update the geometry and numbers in one new `deck_draw` with that same board ID.

The local CLI can print editable examples with `deckd easel example release`, `architecture`, `flow`, `review`, `sketch` or `night`. Prefer MCP for publishing. Keep drawings display-only. A tap opens a node or panel. Never add commands, image files, URLs, raw logs, private reasoning or credentials to the drawing.
