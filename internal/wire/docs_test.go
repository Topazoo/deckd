package wire

import (
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"testing"

	"github.com/topazoo/deckd/internal/layout"
)

// The grid EXTENDING.md shows is the default grid with UNREAD in place of PLANS, and a grid deckd takes.
func TestTheGridInExtendingIsTheDefaultWithUnread(t *testing.T) {
	doc, err := os.ReadFile("../../EXTENDING.md")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile("(?s)```json\n(\\{\n  \"grid\".*?)```").FindSubmatch(doc)
	if m == nil {
		t.Fatal("no grid example in EXTENDING.md")
	}
	var shown struct{ Grid [][]string }
	if err := json.Unmarshal(m[1], &shown); err != nil {
		t.Fatal(err)
	}
	want := make([][]string, len(layout.DefaultGrid))
	for i, row := range layout.DefaultGrid {
		want[i] = slices.Clone(row)
		if j := slices.Index(row, "plans"); j >= 0 {
			want[i][j] = "unread"
		}
	}
	if !slices.EqualFunc(shown.Grid, want, slices.Equal) {
		t.Fatalf("EXTENDING.md shows %q, the default with unread is %q", shown.Grid, want)
	}
	RegisterTile("unread", func(State, int) []Key { return nil })
	if bad := layout.CheckGrid(shown.Grid); len(bad) > 0 {
		t.Fatalf("deckd refuses the grid: %q", bad)
	}
}
