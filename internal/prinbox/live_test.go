package prinbox

import (
	"os"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/engine/github"
)

// Run explicitly to verify the signed-in CLI and live GitHub schema. Log only
// totals, never PR titles, account names, URLs or repository names.
func TestLiveInbox(t *testing.T) {
	if os.Getenv("DECKD_TEST_GITHUB_INBOX") != "1" {
		t.Skip("requires signed-in gh")
	}
	s := &Source{run: github.Run}
	s.poll(t.Context(), time.Now())
	for label, list := range map[string]List{"authored": s.snap.Authored, "reviews": s.snap.Reviews} {
		if !list.Fresh(time.Now()) {
			t.Errorf("%s unavailable", label)
		}
		checks := make(map[string]int)
		for _, p := range list.Rows {
			checks[p.Checks]++
		}
		t.Logf("%s rows=%d partial=%t checks=%v", label, len(list.Rows), list.Partial, checks)
	}
}
