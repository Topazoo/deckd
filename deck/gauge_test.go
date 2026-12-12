package deck

import (
	"strings"
	"testing"

	"github.com/topazoo/deckd/internal/wire"
)

// A gauge's fields go on the wire as the protocol names them: Loading wins over a Progress, rows keep their own
// colour, and a levels key's bars and blocks come with it.
func TestAGaugeKeyGoesOnTheWire(t *testing.T) {
	m := toWire(Key{Style: Meter, Title: "BUILD", Progress: Share(0.42), Reading: "4 OF 10", WarnAt: 0.8, AlertAt: 0.95,
		Colors: []string{"#b48cff"}, Bars: []Bar{{Label: "LINT", Progress: 1, Status: Done}}}, "id", "a").Face
	if m.Kind != wire.Meter || m.Progress == nil || m.Progress.Share != 0.42 || m.Reading != "4 OF 10" || m.WarnAt != 0.8 ||
		m.AlertAt != 0.95 || len(m.Colors) != 1 || len(m.Bars) != 1 || m.Bars[0].Lane != wire.OK || m.Bars[0].Progress != 1 {
		t.Errorf("meter: %+v", m)
	}
	if d := toWire(Key{Style: Dial, Progress: Share(0.3), Loading: true}, "id", "a").Face; d.Kind != wire.Dial || d.Progress == nil || !d.Progress.Loading {
		t.Errorf("a loading dial: %+v", d)
	}
	l := toWire(Key{Style: Levels, Levels: []float64{0.2, 0.8}, Segments: true, Peaks: true, Colors: Spectrum}, "id", "a").Face
	if l.Kind != wire.Levels || len(l.Levels) != 2 || !l.Segments || !l.Peaks || len(l.Colors) != len(Spectrum) || l.Progress != nil {
		t.Errorf("levels: %+v", l)
	}
	if b := toWire(Key{Title: "PLAIN"}, "id", "a").Face; b.Progress != nil || b.Reading != "" || len(b.Bars) > 0 {
		t.Errorf("a key with no gauge: %+v", b)
	}
}

// Problems names a row whose status deckd does not have, as the Python and TypeScript libraries refuse it.
func TestARowsStatusIsChecked(t *testing.T) {
	ps := Problems(Key{Style: Meter, Title: "CHECKS", Bars: []Bar{{Label: "TESTS", Progress: 0.5, Status: "purple"}}})
	found := false
	for _, p := range ps {
		found = found || strings.Contains(p, `row 1's status "purple"`)
	}
	if !found {
		t.Fatalf("problems: %q", ps)
	}
}
