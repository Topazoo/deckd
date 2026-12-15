package easel

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestEaselExamples(t *testing.T) {
	catalog := Examples()
	ids := []string{"release", "architecture", "review", "sketch", "flow", "night"}
	if len(catalog) != len(ids) {
		t.Fatal("example count")
	}
	for i, b := range catalog {
		if b.ID != ids[i] || b.Source != "" || !strings.HasSuffix(b.Purpose, "?") {
			t.Fatalf("invalid example %s", b.ID)
		}
		raw, err := json.Marshal(b)
		if err != nil {
			t.Fatal(err)
		}
		var fromJSON Board
		if err := Decode(raw, &fromJSON); err != nil {
			t.Fatal(err)
		}
		if _, err := Validate(fromJSON); err != nil {
			t.Errorf("%s: %v", b.ID, err)
		}
	}
	// Every caller receives its own editable nodes and marks.
	catalog[0].Nodes[2].Child.Nodes[0].Label = "modified"
	catalog[3].Ink[0].Points[0] = -1
	fresh := Examples()
	if fresh[0].Nodes[2].Child.Nodes[0].Label == "modified" || fresh[3].Ink[0].Points[0] < 0 {
		t.Fatal("shared example state")
	}
}

func TestEaselExampleDrillDownAndPatch(t *testing.T) {
	var store Store
	entry, _, err := store.Put("Local", Examples()[0], time.Now(), "")
	if err != nil {
		t.Fatal(err)
	}
	path := entry.ID + "/ci/test"
	checks, leaf := Resolve(entry.Board, path)
	if leaf != nil || checks.Kind != "list" || checks.ID != path {
		t.Fatal("parity checklist unavailable")
	}
	done := "done"
	updated, err := Apply(entry, Patch{Path: []string{"ci", "test"}, State: &done, Revision: entry.Revision})
	if err != nil {
		t.Fatal(err)
	}
	ci, _ := Resolve(updated, updated.ID+"/ci")
	before, _ := Resolve(entry.Board, entry.ID+"/ci")
	if ci.Nodes[1].State != "done" || before.Nodes[1].State != "active" {
		t.Error("patch did not preserve the original board")
	}
	_, test := Resolve(updated, updated.ID+"/ci/test/race")
	if test == nil || test.Detail == "" {
		t.Error("patch lost nested explanation")
	}
}
