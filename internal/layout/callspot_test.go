package layout

import (
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/config"
)

// Where a call's key goes on home (callSpot): the call row's last blank key, else its last key other than MORE, MIC
// and CAMERA. A call never hides MORE, the way to every page not on home, nor MIC and CAMERA, which follow the call.
// What it covers is first on MORE until the call ends.
func TestTheCallNeverCoversMore(t *testing.T) {
	x := inp(t, snapOf(), NewMemory())
	x.Apps.Call = apps.Call{App: "zoom", Mic: "on", Cam: "on", Leave: true, Since: x.Now.Add(-3 * time.Minute)}
	for _, c := range []struct {
		name    string
		row     []string // the bottom row, when not the default one
		callRow int
		at      int    // the call's key
		first   string // first on MORE: what the call covers, or MORE's own first key when it covers a blank
	}{
		{"the default grid: beside MIC and CAMERA", nil, 0, 11, "browser"},
		{"a blank is taken first", []string{"slack", "blank", "browser", "mic", "more"}, 0, 11, "more:awake"},
		{"CAMERA last: MORE, MIC and CAMERA are passed over", []string{"slack", "browser", "more", "mic", "camera"}, 0, 11, "browser"},
		{"the middle row: its last key", nil, 2, 9, "usage"},
	} {
		grid := [][]string{DefaultGrid[0], DefaultGrid[1], DefaultGrid[2]}
		if c.row != nil {
			grid[2] = c.row
		}
		x.Cfg = testCfg(t, config.Config{Grid: grid, CallRow: c.callRow})
		x.View = View{}
		k := Layout(x)
		if k[c.at].Ident != "call:page" {
			t.Errorf("%s: the call's key at %d: %s", c.name, c.at, k[c.at].Ident)
		}
		for i, key := range k {
			if name := grid[i/Cols][i%Cols]; (name == "more" || name == "mic" || name == "camera") && key.Ident == "call:page" {
				t.Errorf("%s: the call covers %s", c.name, name)
			}
		}
		x.View = View{Name: "more"}
		if f := Layout(x)[2]; !strings.HasPrefix(f.Ident, c.first) {
			t.Errorf("%s: first on MORE: %s, want %s", c.name, f.Ident, c.first)
		}
	}

	// A tool that is off says so on home (BROWSER IS OFF); covered by the call, it gives MORE nothing to list.
	x.Cfg = bareCfg(t, config.Config{Grid: DefaultGrid})
	x.View = View{}
	if k := Layout(x); k[11].Ident != "call:page" || k[10].Ident != "tooloff:slack" {
		t.Errorf("tools off: %s %s", k[11].Ident, k[10].Ident)
	}
	x.View = View{Name: "more"}
	if f := Layout(x)[2]; !strings.HasPrefix(f.Ident, "more:awake") {
		t.Errorf("a tool that is off, covered: first on MORE: %s", f.Ident)
	}

	// After the call, nothing is covered: MORE starts with its own keys again.
	x.Cfg = testCfg(t, config.Config{})
	x.Apps.Call = apps.Call{}
	x.View = View{Name: "more"}
	if f := Layout(x)[2]; !strings.HasPrefix(f.Ident, "more:awake") {
		t.Errorf("after the call, first on MORE: %s", f.Ident)
	}
}
