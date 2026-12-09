package layout

import (
	"github.com/topazoo/deckd/internal/engine/gates"
	"os"
	"testing"
)

// The tests run as an invented GitHub user, so the deck knows whose PRs it may run.
func TestMain(m *testing.M) {
	gates.SetMe("tester")
	os.Exit(m.Run())
}
