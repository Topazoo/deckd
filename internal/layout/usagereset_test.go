package layout

import (
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/render"
)

// A limit whose reset time has passed is not shown until new figures arrive: the last figures can still say 100%, and
// the key said 5H BACK 9AM at 10 AM (audit 2026-12-08).
func TestALimitPastItsResetIsNotShown(t *testing.T) {
	five := 100
	s := snapOf()
	draw := func(what string) {
		t.Helper()
		k := Layout(inp(t, s, NewMemory()))[9]
		if _, over := render.Draw(k.Face); len(over) > 0 {
			t.Errorf("%s: words left out: %+v", what, over)
		}
	}
	s.Usage = &live.Usage{Pct: 50, ResetsAt: t0.Add(72 * time.Hour), Five: &five, FiveResetsAt: t0.Add(time.Hour)}
	if k := Layout(inp(t, s, NewMemory()))[9]; len(k.Face.Bars) != 2 || !strings.HasPrefix(k.Face.State, "5H BACK") {
		t.Fatalf("at the 5-hour limit, before its reset: %+v", k.Face)
	}
	s.Usage.FiveResetsAt = t0.Add(-time.Hour)
	if k := Layout(inp(t, s, NewMemory()))[9]; len(k.Face.Bars) != 1 || k.Face.Bars[0].Label != "WEEK LIMIT" || strings.Contains(k.Face.State, "BACK") {
		t.Fatalf("an hour after the 5-hour reset: %+v", k.Face)
	}
	draw("5-hour reset")
	s.Usage = &live.Usage{Pct: 100, ResetsAt: t0.Add(-time.Minute), Five: &five, FiveResetsAt: t0.Add(-time.Hour)}
	if k := Layout(inp(t, s, NewMemory()))[9]; k.Face.Name != "CLAUDE USE" || k.Face.State != "LIMITS RESET" || len(k.Face.Bars) != 0 {
		t.Fatalf("after both resets: %+v", k.Face)
	}
	draw("both reset")
}
