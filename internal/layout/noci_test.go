package layout

import (
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/engine/gates"
	"github.com/topazoo/deckd/internal/engine/github"
	"github.com/topazoo/deckd/internal/render"
)

// A PR with no CI says NO CHECKS YET while CI may still start, then READY, NO CI, and its merge key holds to merge and
// says no CI ran.
func TestAPRWithNoCISaysSoAndMerges(t *testing.T) {
	for _, c := range []struct {
		name, row string
		hold      bool
		state     string
	}{
		{"just pushed", "NO CHECKS YET", false, "NO CHECKS YET"},
		{"no CI", "READY, NO CI", true, "NO CI"},
	} {
		p := pr("ledgerly/api#42", func(p *github.PR) {
			p.Checks, p.HeadSince = "none", t0.Add(-time.Minute)
			if c.hold {
				p.HeadSince = t0.Add(-time.Hour)
			}
		})
		p.Ready = gates.Ready(&p)
		if w, _, _ := prStatus(p); w != c.row {
			t.Errorf("%s: row %q, want %q", c.name, w, c.row)
		}
		s := snapOf(chat("aa01", "api", "turn", "YOUR TURN", time.Minute))
		s.Sessions[0].PRs = []string{p.Key}
		s.PRs[p.Key] = p
		x := inp(t, s, NewMemory())
		x.Cfg = merges(t)
		k := mergeKey(x, p)
		if (k.Hold != nil) != c.hold || !strings.Contains(k.Face.State, c.state) {
			t.Errorf("%s: merge key %q hold %v", c.name, k.Face.State, k.Hold != nil)
		}
		if _, over := render.Draw(k.Face); len(over) > 0 {
			t.Errorf("%s: merge key draws with words left out: %+v", c.name, over)
		}
	}
}
