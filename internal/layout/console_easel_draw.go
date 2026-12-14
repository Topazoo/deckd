package layout

import (
	"github.com/topazoo/deckd/internal/easel"
	"github.com/topazoo/deckd/internal/face"
)

// The ten drawing keys are addressed independently of the fixed header.
// Position depends on topology and input order, never on labels or state.
// The current step may change without displacing any other key.
func easelPositions(b easel.Board, ids map[string]int) [10]int {
	pos := [10]int{0, 1, 2, 3, 4, 9, 8, 7, 6, 5}
	if len(b.Nodes) == 0 {
		return pos
	}
	if b.Nodes[0].X != nil {
		for i, n := range b.Nodes {
			x, y := *n.X, *n.Y
			pos[i] = x + Cols*y
		}
		return pos
	}
	if b.Kind == "list" {
		return [10]int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}
	}
	if b.Kind == "plan" {
		return pos
	}
	// Put siblings in one column and merges after their longest input.
	// If the graph has cycles or is too deep or wide, retain its declared
	// order and follow it around the corner, as on the plan view.
	var depth [10]int
	last := 0
	for range len(b.Nodes) {
		changed := false
		for _, edge := range b.Edges {
			a, z := ids[edge.From], ids[edge.To]
			if depth[z] <= depth[a] {
				depth[z] = depth[a] + 1
				last = max(last, depth[z])
				if last >= Cols {
					return pos
				}
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	var rows [Cols]int
	// Fewer than five layers leave room for labeled wires between nodes.
	columns := [Cols][Cols]int{{2}, {1, 3}, {0, 2, 4}, {0, 1, 3, 4}, {0, 1, 2, 3, 4}}
	var layered [10]int
	for i, d := range depth[:len(b.Nodes)] {
		if rows[d] == 2 {
			return pos
		}
		layered[i] = columns[last][d] + rows[d]*Cols
		rows[d]++
	}
	return layered
}

// Prefer spare keys to straight lines through a different node. The small
// fixed grid bounds both the search and the memory used per directed edge.
func easelPath(keys *[10]Key, src, dst int) []int {
	var dist, prev [10]int
	var seen [10]bool
	for i := range dist {
		dist[i] = 999
	}
	dist[src] = 0
	for range dist {
		at, best := 0, 1000
		for i, d := range dist {
			if !seen[i] && d < best {
				at, best = i, d
			}
		}
		if at == dst {
			break
		}
		seen[at] = true
		for _, next := range []int{at - 1, at + 1, at - Cols, at + Cols} {
			if next < 0 || next >= len(keys) || seen[next] || next/Cols != at/Cols && next%Cols != at%Cols {
				continue
			}
			cost := dist[at] + 2
			if next != dst {
				if keys[next].Face.Kind != face.Flat {
					cost += 16
				}
				cost += min(len(keys[next].Face.Diagram.Wires), 3) * 3
			}
			if cost < dist[next] {
				dist[next] = cost
				prev[next] = at
			}
		}
	}
	// Returned order is destination to source to simplify reconstruction.
	route := []int{dst}
	for dst != src {
		dst = prev[dst]
		route = append(route, dst)
	}
	return route
}

func easelPort(delta int) face.Port {
	switch delta {
	case 1:
		return face.EastPort
	case -1:
		return face.WestPort
	case Cols:
		return face.SouthPort
	case -Cols:
		return face.NorthPort
	}
	return face.NodePort
}

func drawEasel(in Input, b easel.Board) [10]Key {
	var keys [10]Key
	for i := range keys {
		keys[i] = Key{Ident: "easel:sky:" + b.ID + ":" + itoa(i), Face: face.Key{Console: true, Kind: face.Flat, Col: i % Cols, Row: i / Cols, Diagram: &face.Diagram{}}}
	}
	ids := map[string]int{}
	for i, n := range b.Nodes {
		ids[n.ID] = i
	}
	pos := easelPositions(b, ids)
	// Keep the board layout stable as a chat steps through a route. Only
	// adjacent pairs in Trace get the lit wire, even on a cyclic graph.
	var focus [10]bool
	var followed [10][10]bool
	for i, id := range b.Trace {
		focus[ids[id]] = true
		if i > 0 {
			followed[ids[b.Trace[i-1]]][ids[id]] = true
		}
	}
	style := func(selected bool) face.TraceStyle {
		if len(b.Trace) == 0 {
			return face.TraceNone
		}
		if selected {
			return face.TracePath
		}
		return face.TraceOther
	}
	var incoming, outgoing [10]int
	for _, e := range b.Edges {
		from, to := ids[e.From], ids[e.To]
		outgoing[from]++
		incoming[to]++
	}
	for i, n := range b.Nodes {
		id := b.ID + "/" + n.ID
		f := face.Key{Console: true, Kind: face.Tile, Name: n.Label, Icon: n.Icon, N: i + 1, Col: pos[i] % Cols, Row: pos[i] / Cols,
			Diagram: &face.Diagram{Kind: b.Kind, Child: n.Child != nil, Trace: style(focus[i]), Value: n.Value}, Lane: face.Quiet}
		if f.Icon == "" && b.Kind != "plan" && b.Kind != "list" {
			switch {
			case outgoing[i] > 1:
				f.Icon = "branch"
			case incoming[i] > 1:
				f.Icon = "merge"
			case outgoing[i] == 0:
				f.Icon = "check"
			case incoming[i] == 0:
				f.Icon = "start"
			}
		}
		switch n.State {
		case "active":
			f.Lane, f.State = face.Work, "Active"
			if in.Cfg == nil || !in.Cfg.ConsoleStill {
				f.Anim = face.AnimPlay
				f.Fps = min(10, in.Cfg.Frames())
			}
		case "blocked":
			f.Lane, f.State = face.Stall, "Blocked"
		case "done":
			f.Lane, f.State = face.OK, "Done"
		case "warning":
			f.Lane, f.State = face.Warn, "Warning"
		}
		keys[pos[i]] = Key{Face: f, Ident: "easel:node:" + id, Tap: &Action{Kind: "view", View: "consoleeaseldetail", ID: id, Label: "inspect node"}}
	}
	if b.Kind == "list" {
		return keys
	}
	for _, e := range b.Edges {
		src, dst := pos[ids[e.From]], pos[ids[e.To]]
		line := easelPath(&keys, src, dst)
		trace := style(followed[ids[e.From]][ids[e.To]])
		lane := keys[dst].Face.Lane
		if lane == face.Quiet {
			lane = keys[src].Face.Lane
		}
		// A long track can caption its own branch. With adjacent nodes use
		// the recipient's second line instead. Detail retains every label.
		if e.Label != "" {
			at := dst
			for _, idx := range line {
				if keys[idx].Face.Kind == face.Flat && keys[idx].Face.Head == "" {
					at = idx
					break
				}
			}
			if at != dst || incoming[ids[e.To]] == 1 {
				keys[at].Face.Head = e.Label
			}
		}
		for j, idx := range line {
			w := face.Wire{Lane: lane, Trace: trace}
			if j < len(line)-1 {
				w.From = easelPort(line[j+1] - idx)
			}
			if j > 0 {
				w.To = easelPort(line[j-1] - idx)
			}
			d := keys[idx].Face.Diagram
			if keys[idx].Face.Kind == face.Flat && d.Trace != face.TracePath {
				d.Trace = trace
			}
			d.Wires = append(d.Wires, w)
		}
	}
	return keys
}
