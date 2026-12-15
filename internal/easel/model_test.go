package easel

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func sampleEaselBoard(id string) Board {
	return Board{ID: id, Title: "API", Kind: "plan", Nodes: []Node{{Label: "Design"}, {Label: "Build"}, {Label: "Test"}}}
}

func TestEaselBoardValidation(t *testing.T) {
	b := sampleEaselBoard("run-1")
	norm, err := Validate(b)
	if err != nil {
		t.Fatal(err)
	}
	if b.Nodes[0].ID != "" || b.Nodes[0].State != "" || len(b.Edges) != 0 {
		t.Fatal("validation mutated its input")
	}
	if norm.Nodes[0].ID != "1" || norm.Nodes[0].State != "idle" || !reflect.DeepEqual(norm.Edges, []Edge{{From: "1", To: "2"}, {From: "2", To: "3"}}) {
		t.Fatalf("wrong defaults: %+v", norm)
	}
	b.Kind = "list"
	if list, err := Validate(b); err != nil || len(list.Edges) != 0 {
		t.Fatal("list received artificial edges", err)
	}
	zero := 0
	for name, change := range map[string]func(*Board){
		"malformed board id":    func(b *Board) { b.ID = "other/board" },
		"no nodes":              func(b *Board) { b.Nodes = nil },
		"duplicate implicit id": func(b *Board) { b.Nodes[0].ID = "2" },
		"text control":          func(b *Board) { b.Title = "Bad\u202eorder" },
		"line break":            func(b *Board) { b.Nodes[1].Label = "Build\nTest" },
		"overlong detail":       func(b *Board) { b.Nodes[2].Detail = strings.Repeat("é", 181) },
		"unknown icon":          func(b *Board) { b.Nodes[0].Icon = "none" },
		"unknown state":         func(b *Board) { b.Nodes[0].State = "maybe" },
		"half position":         func(b *Board) { b.Nodes[0].X = &zero },
		"overlap": func(b *Board) {
			for i := range b.Nodes {
				b.Nodes[i].X, b.Nodes[i].Y = &zero, &zero
			}
		},
		"self link":        func(b *Board) { b.Edges = []Edge{{From: "1", To: "1"}} },
		"missing endpoint": func(b *Board) { b.Edges = []Edge{{From: "1", To: "4"}} },
		"repeated edge":    func(b *Board) { b.Edges = []Edge{{From: "1", To: "2"}, {From: "1", To: "2"}} },
		"list link":        func(b *Board) { b.Kind = "list"; b.Edges = []Edge{{From: "1", To: "2"}} },
		"ink in plan":      func(b *Board) { b.Ink = []Mark{{Op: "line", Points: []int{0, 0, 99, 39}}} },
	} {
		t.Run(name, func(t *testing.T) {
			b := sampleEaselBoard("run-1")
			change(&b)
			if _, err := Validate(b); err == nil {
				t.Fatal("accepted invalid board")
			}
		})
	}
}

func TestEaselSketchBounds(t *testing.T) {
	marks := []Mark{
		{Op: "line", Points: []int{0, 0, 99, 39}},
		{Op: "arrow", Points: []int{0, 39, 99, 0}, Color: "mint"},
		{Op: "rect", Points: []int{1, 1, 98, 37}},
		{Op: "box", Points: []int{10, 12, 20, 21}},
		{Op: "circle", Points: []int{50, 19, 50}},
		{Op: "dot", Points: []int{0, 0, 1}},
		{Op: "text", Points: []int{22, 18}, Text: strings.Repeat("A", 24)},
		{Op: "path", Points: make([]int, 64)},
	}
	for len(marks) < 64 {
		marks = append(marks, marks[0])
	}
	b := Board{ID: "art", Title: "Sketch", Kind: "sketch", Ink: marks}
	if _, err := Validate(b); err != nil {
		t.Fatal("legal sketch rejected", err)
	}
	if _, err := Validate(Board{ID: b.ID, Kind: b.Kind, Title: b.Title, Ink: append(marks, marks[0])}); err == nil {
		t.Fatal("accepted 65 marks")
	}
	for i, bad := range []Mark{
		{Op: "line", Points: []int{-1, 0, 99, 39}},
		{Op: "line", Points: []int{0, 0, 100, 39}},
		{Op: "arrow", Points: []int{0, 0, 99, 40}},
		{Op: "text", Points: []int{10, 10}, Text: strings.Repeat("a", 25)},
		{Op: "dot", Points: []int{25, 4, 0}},
		{Op: "circle", Points: []int{25, 4, 51}},
		{Op: "path", Points: []int{0, 0, 0, 0, 0}},
		{Op: "path", Points: make([]int, 66)},
		{Op: "rect", Points: []int{0, 0, 99, 39}, Color: "unknown"},
		{Op: "box", Points: []int{0, 0, 99, 39}, Text: "no"},
		{Op: "image", Text: "/tmp/untrusted.png"},
	} {
		b.Ink = []Mark{bad}
		if _, err := Validate(b); err == nil {
			t.Errorf("accepted invalid mark #%d", i)
		}
	}
	b.Ink = marks[:1]
	b.Nodes = []Node{{Label: "Inspect"}}
	if _, err := Validate(b); err == nil {
		t.Fatal("sketch hotspot needs a position")
	}
}

func TestEaselNestedReadback(t *testing.T) {
	x, y := 4, 1
	ink := []Mark{{Op: "arrow", Points: []int{5, 8, 90, 30}}}
	leaf := &Panel{Title: "Queue", Kind: "sketch", Ink: ink, Nodes: []Node{{ID: "tail", Label: "Lag", X: &x, Y: &y, Detail: "Six events"}}}
	group := &Panel{Title: "Servers", Kind: "system", Nodes: []Node{{ID: "jobs", Label: "Jobs", Child: leaf}, {ID: "api", Label: "API"}}}
	b := Board{ID: "run", Kind: "list", Title: "Services", Nodes: []Node{{ID: "hosts", Label: "Hosts", Child: group}}}
	var s Store
	e, _, err := s.Put("Codex", b, time.Unix(0, 0), "")
	if err != nil {
		t.Fatal(err)
	}
	// Mutating caller-owned values after publication must not affect a frame.
	x = 0
	ink[0].Points[2] = 1
	leaf.Nodes[0].Detail = "Changed"
	panel, n := Resolve(e.Board, "Codex:run/hosts/jobs/tail")
	if panel.ID != "Codex:run/hosts/jobs" || panel.Source != "Codex" || panel.Ink[0].Points[2] != 90 || n == nil || *n.X != 4 || n.Detail != "Six events" {
		t.Fatal("lost snapshot isolation or leaf path")
	}
	group.Nodes = group.Nodes[1:]
	next, _, err := s.Put("Codex", b, time.Unix(1, 0), "")
	if err != nil {
		t.Fatal(err)
	}
	panel, n = Resolve(next.Board, "Codex:run/hosts/jobs/tail")
	if n != nil || panel.ID != "Codex:run/hosts" || panel.Title != "Servers" {
		t.Fatal("stale path did not fall back to its nearest existing parent")
	}
	panel, n = Resolve(next.Board, "Claude:run/hosts/api")
	if n != nil || panel.ID != "Codex:run" {
		t.Fatal("followed another provider's path")
	}
}

func TestEaselTreeLimits(t *testing.T) {
	ten := func() []Node {
		nodes := make([]Node, 10)
		for i := range nodes {
			nodes[i].Label = "Stage"
		}
		return nodes
	}
	b := Board{ID: "run", Title: "Plan", Kind: "plan", Nodes: ten()}
	for i := 0; i < 3; i++ {
		b.Nodes[i].Child = &Panel{Title: "Phase", Kind: "list", Nodes: ten()}
	}
	if _, err := Validate(b); err != nil {
		t.Fatal(err)
	}
	b.Nodes[3].Child = &Panel{Title: "Too many", Kind: "list", Nodes: []Node{{Label: "41"}}}
	if _, err := Validate(b); err == nil {
		t.Fatal("accepted 41 total nodes")
	}
	deep := &Panel{Title: "Deep", Kind: "plan", Nodes: []Node{{Label: "Inspect"}}}
	deep.Nodes[0].Child = deep
	b.Nodes = []Node{{Label: "Open", Child: deep}}
	if _, err := Validate(b); err == nil {
		t.Fatal("unbounded recursion")
	}
}

func TestEaselHistoryIsolation(t *testing.T) {
	var s Store
	now := time.Unix(100, 0)
	b := sampleEaselBoard("work")
	b.Source = "Forged"
	if _, _, err := s.Put("Unknown", b, now, ""); err == nil {
		t.Fatal("invalid provider accepted")
	}
	for _, source := range []string{"Claude", "Codex", "ChatGPT"} {
		e, changed, err := s.Put(source, b, now, "")
		if err != nil || !changed || e.ID != source+":work" || e.Source != source || e.Revision != 1 {
			t.Fatal("provider isolation failed", e, err)
		}
	}
	s.Pinned = "Claude:work"
	s.Hide("Claude:work")
	if s.Pinned != "" {
		t.Fatal("dismissed board remained pinned")
	}
	retry, changed, err := s.Put("Claude", b, now.Add(time.Minute), "")
	if err != nil || changed || !retry.Hidden || retry.Revision != 1 {
		t.Fatal("retry reopened or revised hidden board", err)
	}
	b.Nodes[0].State = "done"
	update, changed, err := s.Put("Claude", b, now.Add(2*time.Minute), "")
	if err != nil || !changed || !update.Hidden || update.Revision != 2 {
		t.Fatal("new revision lost user dismissal", err)
	}
	for _, id := range []string{"Codex:work", "ChatGPT:work"} {
		if e, ok := s.Find(id); !ok || e.Hidden || e.Revision != 1 || e.Nodes[0].State != "idle" {
			t.Errorf("update leaked across sources: %s", id)
		}
	}
	if !s.Remove("Claude:work") || s.Remove("Claude:work") || len(s.Snapshot("auto").Items) != 2 {
		t.Fatal("clear removed wrong history")
	}
}

func TestEaselHistoryEviction(t *testing.T) {
	var s Store
	now := time.Unix(200, 0)
	for i := 0; i <= MaxBoards; i++ {
		if i == MaxBoards {
			s.Pinned = "Claude:a"
		}
		id := string(rune('a' + i))
		if _, _, err := s.Put("Claude", sampleEaselBoard(id), now.Add(time.Duration(i)*time.Second), "Claude:b"); err != nil {
			t.Fatal(err)
		}
	}
	snap := s.Snapshot("auto")
	if len(snap.Items) != MaxBoards || snap.Pinned != "Claude:a" {
		t.Fatal("unbounded history or lost pin")
	}
	for _, id := range []string{"Claude:a", "Claude:b"} {
		if _, ok := snap.Find(id); !ok {
			t.Errorf("evicted protected board %s", id)
		}
	}
	if _, ok := snap.Find("Claude:c"); ok {
		t.Fatal("did not evict oldest unprotected board")
	}
	s.Prune(now.Add(Lifetime))
	if s.Pinned != "" || len(s.Snapshot("auto").Items) != MaxBoards-1 {
		t.Fatal("expiry at lifetime boundary failed")
	}
	s.Reset()
	if len(s.Snapshot("auto").Items) != 0 || s.Pinned != "" {
		t.Fatal("reset retained drawings")
	}
}

func TestEaselPatchAtomicAndScoped(t *testing.T) {
	var history Store
	b := sampleEaselBoard("release")
	b.Purpose = "Which migration steps can overlap?"
	b.Nodes[0].Child = &Panel{Kind: "list", Title: "Checks", Nodes: []Node{{ID: "api", Label: "API", State: "active"}, {ID: "ui", Label: "UI", State: "done"}}}
	entry, _, err := history.Put("Claude", b, time.Unix(1, 0), "")
	if err != nil {
		t.Fatal(err)
	}
	blocked, bad, why := "blocked", "invalid", "Awaiting a test fixture"
	valid := Patch{Path: []string{"1", "api"}, Revision: 1, State: &blocked, Detail: &why}
	for _, invalid := range []Patch{
		{Path: valid.Path, Revision: 2, State: &blocked},
		{Path: valid.Path, State: &bad, Detail: &why},
		{Path: []string{"1", "missing"}, State: &blocked},
		{Path: []string{"2", "api"}, State: &blocked},
		{Path: []string{"1"}},
	} {
		if _, err := Apply(entry, invalid); err == nil {
			t.Errorf("accepted %+v", invalid)
		}
	}
	next, err := Apply(entry, valid)
	if err != nil {
		t.Fatal(err)
	}
	item, ok := history.Find(entry.ID)
	if !ok || item.Nodes[0].Child.Nodes[0].State != "active" || item.Nodes[0].Child.Nodes[0].Detail != "" {
		t.Fatal("patch mutated the stored parent before publication")
	}
	published, _, err := history.Put("Claude", next, time.Unix(2, 0), "")
	if err != nil || published.ID != entry.ID || published.Revision != 2 || published.Purpose != b.Purpose {
		t.Fatal("board identity or purpose lost", err)
	}
	_, api := Resolve(published.Board, "Claude:release/1/api")
	if api == nil || api.Label != "API" || api.State != blocked || api.Detail != why || published.Nodes[0].Child.Nodes[1].State != "done" {
		t.Fatal("wrong nested node changed")
	}
	if _, err := Apply(published, valid); err == nil {
		t.Fatal("stale revision overwrote user's newer drawing")
	}
}

func TestEaselDecodeLimits(t *testing.T) {
	for _, raw := range [][]byte{
		[]byte(`{"id":"abc","nodes":[{"label":"X","action":"run"}]}`),
		[]byte(`{"id":"abc"}{"id":"extra"}`),
		[]byte("{\"id\":\"\xff\"}"),
		[]byte(strings.Repeat(" ", MaxMessage) + "{}"),
	} {
		if Decode(raw, &Board{}) == nil {
			t.Error("invalid or oversized drawing accepted")
		}
	}
	b := Board{ID: "a", Kind: "sketch", Title: "Signal"}
	for i := 0; i < 8; i++ {
		b.Ink = append(b.Ink, Mark{Op: "path", Points: make([]int, 64)})
	}
	if _, err := Validate(b); err != nil {
		t.Fatal("256 vertices should fit", err)
	}
	b.Ink = append(b.Ink, Mark{Op: "path", Points: []int{0, 0, 1, 1}})
	if _, err := Validate(b); err == nil {
		t.Fatal("oversized sketch paths accepted")
	}
}
