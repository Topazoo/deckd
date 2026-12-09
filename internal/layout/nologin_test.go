package layout

import (
	"testing"

	"github.com/topazoo/deckd/internal/engine/gates"
)

// While the deck does not know your GitHub login, PRS says so: a 0 there read as nothing to merge, and MY PRS was
// empty, when gh had only failed to answer at the deck's start (audit 2026-12-08).
func TestPRSSaysWhenTheLoginIsUnknown(t *testing.T) {
	t.Cleanup(func() { gates.SetMe("tester") })
	x := inp(t, snapOf(), NewMemory())
	gates.SetMe("")
	k := prsKey(x)
	if k.Face.Name != "PRS" || k.Face.State != "NO GITHUB LOGIN" || k.Tap != nil {
		t.Fatalf("with no login: %+v %+v", k.Face, k.Tap)
	}
	gates.SetMe("tester")
	if k := prsKey(x); k.Face.State == "NO GITHUB LOGIN" {
		t.Fatalf("with the login: %+v", k.Face)
	}
}
