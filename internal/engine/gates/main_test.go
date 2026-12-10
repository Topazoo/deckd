package gates

import (
	"os"
	"testing"
)

// The tests run as an invented GitHub user, so the deck knows whose PRs it may run.
func TestMain(m *testing.M) {
	SetMe("tester")
	os.Exit(m.Run())
}
