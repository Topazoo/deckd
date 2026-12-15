# Illustrated scenes

These JSON examples are synthetic. Adapt their structure to the user's actual question. Replace illustrative data with verified observations or label the example clearly. Start with the smallest useful view. The names, numbers and icons change with the subject.

## Two views, one decision

```json
{"id":"reader-demo","title":"Read demo","purpose":"Which stage changed after the rollout?","nodes":[{"label":"Path","child":{"title":"Read path","kind":"metro","nodes":[{"label":"Client"},{"label":"Cache","state":"warning","detail":"The sample misses the cache."},{"label":"Origin","value":"90 ms"}]}},{"label":"Impact","child":{"title":"Tail time","kind":"compare","nodes":[{"label":"Before","value":"40 ms"},{"id":"after","label":"After","value":"90 ms"}]}}]}
```

The omitted root kind becomes skyline. For navigation across updates, use explicit IDs or keep the same node order. Generated IDs are strings starting at 1. Here is the corresponding deck_patch for a later observation.

```json
{"id":"reader-demo","revision":1,"path":["2","after"],"value":"55 ms"}
```

## Trace a path without making up links

Order the main stops first. Append up to two one-stop branches, each from a different main stop. Supply all the edges for a branch. Use flow for arbitrary links or edge labels.

```json
{"id":"path-demo","title":"Route demo","purpose":"Where does a retry wait?","kind":"metro","nodes":[{"label":"Ingress"},{"label":"Worker"},{"label":"Done"},{"label":"Retry","state":"blocked","value":"2 min"}],"edges":[{"from":"1","to":"2"},{"from":"2","to":"3"},{"from":"2","to":"4"}],"trace":["1","2","4"]}
```

## Choose a subject and its evidence

```json
{"id":"impact-demo","title":"Impact demo","purpose":"Which jobs share a worker?","kind":"orbit","nodes":[{"label":"Worker","icon":"agent"},{"label":"Alerts","icon":"alert","state":"warning"},{"label":"Mail","icon":"mail","value":"3 min"},{"label":"Sync","icon":"db","state":"active"}]}
```

```json
{"id":"queue-demo","title":"Queue demo","purpose":"Why is the worker behind?","kind":"spotlight","nodes":[{"label":"Worker","state":"warning"},{"label":"Ahead","icon":"queue","value":"3 jobs"},{"label":"Wait","value":"600 ms","detail":"In this model three earlier jobs take 200 ms each."}]}
```

Use meaningful icons from agent, alert, api, branch, check, cloud, code, db, deploy, file, lock, mail, queue, server, test, user and web. Supported states are idle, active, warning, blocked and done. Color carries state. Never infer success or failure from the size of a value alone.

## Timing, trends and measurements

Use waterfall only for additive sequential stages. Overlapping spans need a custom timeline. Use compare for independent measurements. Same-unit values share a scale. With two percentages the gap is in percentage points.

For trend, send one node with a sample. Use the actual UTC instant of the last observation, oldest point first. This fixed illustration should appear historical outside its time window.

```json
{"id":"trend-demo","title":"History demo","purpose":"When did the backlog peak?","kind":"trend","nodes":[{"id":"depth","label":"Backlog","sample":{"at":"2025-01-01T12:00:00Z","unit":"jobs","values":[3,5,11,38,52,31,15,9,4]}}]}
```

Update that node with a replacement sample. If the assistant has authorized data, the deck needs no further credentials. Do not promote an old observation to live. A separate local metric query can use a configured profile only after the user holds Start read.

## Combine symbols on a custom sketch

Use the 100 × 40 canvas. The key centers are x = 10, 30, 50, 70, 90 and y = 10, 30. glyph draws a named icon. badge frames a short caption. station draws a stop over a line. Use color and relative placement to reveal the relationship. Use one labeled tap target per meaningful area. Check the optional preview for custom shapes.

```json
{"id":"spatial-demo","title":"Split demo","purpose":"Where do the two paths diverge?","kind":"sketch","ink":[{"op":"glyph","points":[10,10],"text":"api"},{"op":"line","points":[16,10,50,10]},{"op":"arrow","points":[50,10,83,10],"color":"mint"},{"op":"path","points":[50,10,50,24,56,30,79,30],"color":"amber"},{"op":"station","points":[50,10]},{"op":"glyph","points":[90,10],"text":"db","color":"mint"},{"op":"badge","points":[90,30],"text":"Retry","color":"amber"},{"op":"badge","points":[10,30],"text":"Write"}],"nodes":[{"id":"split","label":"Split","x":2,"y":0,"detail":"Successful writes go to storage. Retryable failures return to the queue."},{"id":"retry","label":"Retry","x":4,"y":1,"detail":"Only retry when the operation is safe to repeat."}]}
```

For a custom composition, layer polygon fills, Bézier curves, gauge arcs and live value labels. Use the [canvas reference](draw.md) and [orbital relay example](../examples/orbit-transfer.json). Keep captions on different keys or space them six units apart on one LCD. A panel allows 64 expanded marks. A glyph reserves four, a badge or station three. Named scenes handle these budgets for you.
