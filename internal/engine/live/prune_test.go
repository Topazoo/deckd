package live

import (
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/engine/github"
)

// A PR no chat names any more is let go once it has not been read for prKeep; one read lately stays.
func TestPRsNoChatNamesAreLetGo(t *testing.T) {
	h, err := New(Config{Home: t.TempDir(), NoPoll: true})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	h.prs["acme/api#1"] = github.PR{Key: "acme/api#1", ReadAt: now.Add(-prKeep - time.Minute)}
	h.prs["acme/api#2"] = github.PR{Key: "acme/api#2", ReadAt: now.Add(-time.Minute)}
	h.dropOldPRs(now)
	if _, ok := h.prs["acme/api#1"]; ok {
		t.Error("a PR not named and not read for over prKeep was kept")
	}
	if _, ok := h.prs["acme/api#2"]; !ok {
		t.Error("a PR read a minute ago was let go")
	}
}
