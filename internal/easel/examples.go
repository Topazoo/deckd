package easel

// Examples returns fresh, editable drawings. They contain no user data and
// no source identity. The caller supplies the origin when displaying one.
func Examples() []Board {
	return []Board{releaseExample(), architectureExample(), reviewExample(), sketchExample(), flowExample(), nightExample()}
}

// Keeping node IDs independent of labels lets a chat update ci/test without
// losing a user who has already opened its checklist.
func releaseExample() Board {
	tests := &Panel{Kind: "list", Title: "Parity", Nodes: []Node{
		{ID: "sample", Label: "Same read", State: "done", Icon: "db", Detail: "Read both views at the same event offset. Ignore the order of map keys and transport metadata."},
		{ID: "deletes", Label: "Deletes", State: "done", Icon: "file", Detail: "Remove a record during backfill. Replaying an old event must not resurrect it."},
		{ID: "race", Label: "Write race", State: "active", Icon: "code", Detail: "Pause a backfill write. Apply a newer update, then resume the old write. Check that the newest version wins."},
		{ID: "replay", Label: "Replay", Icon: "queue", Detail: "Deliver the same event twice and compare the final result with a single delivery."},
		{ID: "lag", Label: "Read lag", Icon: "test", Detail: "Measure event lag and tail latency. Agree on a rollback threshold before turning on the canary."},
	}}
	checks := &Panel{Kind: "flow", Title: "Dual read", Nodes: []Node{
		{ID: "read", Label: "Read both", Icon: "db", State: "done", Detail: "The existing view still serves traffic. Compare its answers with the new view in the background."},
		{ID: "test", Label: "Match?", Icon: "branch", State: "active", Child: tests},
		{ID: "canary", Label: "Canary", Icon: "deploy", Detail: "Switch only the pilot cohort. Continue updating both views so there is a route back."},
		{ID: "stop", Label: "Keep old", Icon: "lock", Detail: "Keep the original reader on any unexplained mismatch. Save the event offset for a replay."},
		{ID: "expand", Label: "Expand", Icon: "check", Detail: "Increase reach only when the two readers agree and the latency budget holds."},
		{ID: "rollback", Label: "Roll back", Icon: "branch", Detail: "On a parity error or a sustained latency breach, route reads back to the old view. Keep both writers running."},
	}, Edges: []Edge{
		{From: "read", To: "test"}, {From: "test", To: "canary", Label: "Equal"}, {From: "test", To: "stop", Label: "Drift"},
		{From: "canary", To: "expand", Label: "Healthy"}, {From: "canary", To: "rollback", Label: "Breach"},
	}}
	twoDecisions(checks.Nodes)
	return Board{Purpose: "When is the new reader safe to enable, and what sends traffic back?", ID: "release", Kind: "plan", Title: "Cutover plan", Nodes: []Node{
		{ID: "baseline", Label: "Baseline", State: "done", Detail: "Record the original reader's error rate and tail latency. Pick a pilot cohort."},
		{ID: "copy", Label: "Backfill", State: "done", Detail: "Build a second read model from a snapshot. Replay changes from its checkpoint before comparing answers."},
		{ID: "ci", Label: "Dual read", State: "active", Child: checks},
		{ID: "switch", Label: "Cut over", Detail: "Move the remaining reads in batches. Keep the old view current through the rollback window."},
		{ID: "retire", Label: "Retire old", Detail: "After the rollback window, verify there are no old reads left before stopping the old consumer."},
	}}
}

func architectureExample() Board {
	pipeline := &Panel{Kind: "system", Title: "Inside deckd", Nodes: []Node{
		{ID: "input", Label: "Drawing", Icon: "api", Detail: "The assistant sends a small board with a stable ID, labels and links."},
		{ID: "validate", Label: "Validate", Icon: "lock", Detail: "Check sizes, node IDs, icons and endpoints before changing the display."},
		{ID: "store", Label: "Boards", Icon: "db", Detail: "Keep separate copies by source and board ID. Updates reuse the same address."},
		{ID: "reject", Label: "Error", Icon: "file", Detail: "Return the validation error. Keep the last valid drawing on screen."},
		{ID: "keys", Label: "Layout", Icon: "web", Detail: "Use five header controls above a canvas spanning two rows of five keys."},
		{ID: "pixels", Label: "Render", Icon: "code", Detail: "Draw each changed key at twice its native size, then reduce it to 72 pixels."},
	}, Edges: []Edge{
		{From: "input", To: "validate"}, {From: "validate", To: "store", Label: "Valid"}, {From: "validate", To: "reject", Label: "Invalid"},
		{From: "store", To: "keys"}, {From: "keys", To: "pixels"},
	}}
	return Board{Purpose: "How does a chat become a drawing on the deck?", ID: "architecture", Kind: "system", Title: "Deck path", Nodes: []Node{
		{ID: "codex", Label: "Codex", Icon: "agent", Detail: "A local Codex session can draw a plan or update one step as work progresses."},
		{ID: "claude", Label: "Claude", Icon: "agent", Detail: "Claude uses the same board format and keeps its own set of board IDs."},
		{ID: "mcp", Label: "MCP", Icon: "api", Detail: "The local tool server translates status, draw and update requests for the plugin."},
		{ID: "deckd", Label: "deckd", Icon: "server", Child: pipeline},
		{ID: "elgato", Label: "Elgato", Icon: "queue", Detail: "The Stream Deck app receives key images and sends key presses back to deckd."},
		{ID: "deck", Label: "15 keys", Icon: "web", Detail: "Tapping a stack opens a child diagram. Back returns one level."},
	}, Edges: []Edge{
		{From: "codex", To: "mcp"}, {From: "claude", To: "mcp"}, {From: "mcp", To: "deckd"}, {From: "deckd", To: "elgato"}, {From: "elgato", To: "deck"},
	}}
}

func reviewExample() Board {
	return Board{Purpose: "What should we decide before adding a shared cache?", ID: "review", Kind: "list", Title: "Cache design", Nodes: []Node{
		{ID: "scope", Label: "What fits?", State: "done", Icon: "db", Detail: "Start with frequent reads of stable metadata. Bypass the cache for personalized or fast-changing values."},
		{ID: "keys", Label: "Key scope", State: "active", Icon: "lock", Detail: "Include tenant, resource and schema version. Which callers are allowed to share a cached answer?"},
		{ID: "expiry", Label: "Expiry", State: "warning", Icon: "branch", Detail: "An update can land just after a read. How stale can a response get before it must be refreshed?"},
		{ID: "burst", Label: "Cold start", Icon: "queue", Detail: "Coalesce concurrent misses for the same key. Avoid sending every waiting request to the backing store."},
		{ID: "outage", Label: "Outage", Icon: "server", Detail: "Test a cache outage. Limit fallback traffic so the primary store can keep serving its normal workload."},
	}}
}

func flowExample() Board {
	b := Board{Purpose: "How can a webhook retry avoid processing the same event twice?", ID: "flow", Kind: "flow", Title: "Retry demo", Trace: []string{"receive", "claim", "worker", "retry"}, Nodes: []Node{
		{ID: "receive", Label: "Webhook", Icon: "web", Value: "evt-42", Detail: "Verify the sender and extract the stable event ID. A delivery attempt ID can change on each retry."},
		{ID: "claim", Label: "New ID?", Icon: "branch", Detail: "In one transaction, insert the provider and event ID under a unique constraint and queue the work."},
		{ID: "worker", Label: "Worker", Icon: "server", State: "warning", Value: "Timeout", Detail: "Use the same event ID for downstream idempotency. A worker can crash after an external call succeeds."},
		{ID: "duplicate", Label: "Skip work", Icon: "lock", Detail: "A committed event already owns this ID. Acknowledge this delivery without queuing the event again."},
		{ID: "commit", Label: "Record", Icon: "db", Detail: "Persist completion and the downstream result so a replay can return the same outcome."},
		{ID: "retry", Label: "Retry", Icon: "queue", State: "active", Value: "2s delay", Detail: "For a temporary failure, retry with backoff and the original ID. Escalate after the retry budget runs out."},
	}, Edges: []Edge{
		{From: "receive", To: "claim"}, {From: "claim", To: "worker", Label: "New"}, {From: "claim", To: "duplicate", Label: "Seen"},
		{From: "worker", To: "commit", Label: "OK"}, {From: "worker", To: "retry", Label: "Timeout"},
	}}
	twoDecisions(b.Nodes)
	return b
}

// Keep both alternate outcomes directly under their decisions so each
// arrow can terminate on its own key without crossing another node.
func twoDecisions(nodes []Node) {
	for i, cell := range []int{0, 1, 3, 6, 4, 8} {
		x, y := cell%5, cell/5
		nodes[i].X, nodes[i].Y = &x, &y
	}
}

// A synthetic load profile. Place labels near the centers of their own
// physical keys. Each colored landmark opens the corresponding explanation.
func sketchExample() Board {
	spot := func(x int, id, label, detail string) Node {
		y := 1
		return Node{ID: id, Label: label, Detail: detail, X: &x, Y: &y}
	}
	return Board{Purpose: "How should a service respond to a burst of work?", ID: "sketch", Kind: "sketch", Title: "Load demo", Nodes: []Node{
		spot(0, "warm", "Warm up", "Establish a steady baseline before adding workers. This trace is illustrative."),
		spot(2, "peak", "Burst", "Increase parallel requests briefly. Compare queue depth with the time spent serving each request."),
		spot(4, "drain", "Recover", "Return to normal traffic. Look for a draining queue and a return to baseline latency."),
	}, Ink: []Mark{
		{Op: "dot", Color: "orange", Points: []int{71, 12, 7}},
		{Op: "line", Color: "black", Points: []int{63, 12, 79, 12}},
		{Op: "line", Color: "black", Points: []int{63, 14, 79, 14}},
		{Op: "line", Color: "black", Points: []int{64, 16, 78, 16}},
		{Op: "line", Color: "black", Points: []int{66, 18, 76, 18}},
		{Op: "path", Color: "blue", Points: []int{2, 15, 18, 15, 27, 7, 31, 12, 35, 11, 44, 17, 57, 10, 62, 15, 69, 19, 78, 14, 85, 16, 91, 11, 98, 13}},
		{Op: "path", Color: "violet", Points: []int{2, 19, 10, 13, 16, 15, 24, 12, 31, 19, 35, 14, 42, 18, 57, 15, 62, 19, 72, 18, 81, 12, 87, 16, 94, 15, 98, 17}},
		{Op: "text", Text: "Load", Color: "white", Points: []int{10, 6}},
		{Op: "path", Color: "cyan", Points: []int{1, 30, 6, 30, 10, 28, 15, 29, 22, 25, 25, 26, 28, 21, 30, 23, 34, 22, 38, 15, 43, 14, 47, 9, 50, 5, 54, 13, 57, 11, 62, 21, 66, 24, 71, 23, 74, 27, 78, 26, 84, 30, 90, 28, 94, 30, 98, 29}},
		{Op: "dot", Color: "mint", Points: []int{10, 28, 1}},
		{Op: "circle", Color: "mint", Points: []int{10, 28, 2}},
		{Op: "dot", Color: "amber", Points: []int{50, 5, 1}},
		{Op: "circle", Color: "amber", Points: []int{50, 5, 2}},
		{Op: "dot", Color: "mint", Points: []int{90, 28, 1}},
		{Op: "circle", Color: "mint", Points: []int{90, 28, 2}},
		{Op: "line", Color: "amber", Points: []int{50, 9, 50, 11}},
		{Op: "line", Color: "amber", Points: []int{50, 13, 50, 15}},
		{Op: "line", Color: "amber", Points: []int{50, 17, 50, 19}},
		{Op: "line", Color: "amber", Points: []int{50, 21, 50, 23}},
		{Op: "line", Color: "amber", Points: []int{50, 25, 50, 27}},
		{Op: "line", Color: "amber", Points: []int{50, 29, 50, 31}},
		{Op: "text", Text: "Warm up", Color: "mint", Points: []int{10, 36}},
		{Op: "text", Text: "Burst", Color: "amber", Points: []int{50, 35}},
		{Op: "text", Text: "Recover", Color: "mint", Points: []int{90, 36}},
	}}
}

// Night Shift is a compact, editable scene graph. There are no coordinates
// or calculated totals here. Each child is independently reusable.
func nightExample() Board {
	worker := &Panel{Kind: "spotlight", Title: "Example wait", Nodes: []Node{
		{Label: "Worker", State: "warning", Detail: "One possible explanation. A single worker must finish older jobs first."},
		{Label: "Ahead", Icon: "queue", Value: "3 jobs", Detail: "This scenario assumes three jobs ahead with 200 ms of work each."},
		{Label: "Wait", Value: "600 ms", Detail: "Three serial jobs at 200 ms apiece would explain the wait. Timing alone cannot prove the cause."},
	}}
	route := &Panel{Kind: "metro", Title: "Alert route", Nodes: []Node{
		{Label: "API"}, {Label: "Queue", ID: "wait", Value: "600 ms", State: "warning", Child: worker},
		{Label: "Worker"}, {Label: "Alerts"}, {Label: "Login", Value: "Direct"}, {Label: "Mail"},
	}, Edges: []Edge{{From: "1", To: "wait"}, {From: "wait", To: "3"}, {From: "3", To: "4"}, {From: "1", To: "5"}, {From: "3", To: "6"}}}
	compare := &Panel{Kind: "compare", Title: "Halve wait?", Nodes: []Node{
		{Label: "Now", Value: "800 ms", Detail: "600 ms waiting plus 200 ms spent on other stages."},
		{Label: "What if", Value: "500 ms", Detail: "With the other stages fixed, halving queue time saves 300 ms. This is a scenario."},
	}}
	timing := &Panel{Kind: "waterfall", Title: "Alert time", Nodes: []Node{
		{Label: "API", Value: "80 ms"}, {Label: "Queue", ID: "wait", Value: "600 ms", Child: compare},
		{Label: "Worker", Value: "80 ms"}, {Label: "Send", Value: "40 ms"},
	}}
	impact := &Panel{Kind: "orbit", Title: "Impact", Nodes: []Node{
		{Label: "Worker", Icon: "agent", State: "active", Detail: "Login takes a separate route and does not depend on this worker."},
		{Label: "Alerts", Icon: "alert", Value: "Late", State: "warning"},
		{Label: "Mail", Icon: "mail", Value: "Late", State: "warning"},
	}}
	return Board{ID: "night", Kind: "skyline", Title: "Night Shift", Purpose: "Where does the alert wait in this simulated incident?", Nodes: []Node{
		{ID: "metro", Label: "Metro", Child: route}, {ID: "trace", Label: "Trace", Child: timing}, {ID: "orbit", Label: "Orbit", Child: impact},
	}}
}
