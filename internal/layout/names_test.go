package layout

import (
	"testing"

	"github.com/topazoo/deckd/internal/engine/live"
)

// A chat with neither a name nor a title (closed before it had one, or new and not yet answered) is named by its
// folder, as closedName's and DisplayName's comments say. label.Of alone answers "?" for it, which told nobody which
// chat it was.
func TestNamelessChatsTakeTheirFolder(t *testing.T) {
	if got := closedName(live.ClosedSnap{ID: "0b8e5d9e-0000-4000-8000-000000000001", Repo: "drill-chat"}); got != ShortRepo("drill-chat") {
		t.Errorf("closed chat: %q, want %q", got, ShortRepo("drill-chat"))
	}
	if got := closedName(live.ClosedSnap{ID: "0b8e5d9e-0000-4000-8000-000000000002"}); got != "chat" {
		t.Errorf("closed chat without a folder: %q, want chat", got)
	}
	s := live.SessionSnap{ID: "0b8e5d9e-0000-4000-8000-000000000003", Repo: "service-order-subscription"}
	if got := DisplayName(s); got != ShortRepo(s.Repo) {
		t.Errorf("open chat: %q, want %q", got, ShortRepo(s.Repo))
	}
	if got := distinctNames([]live.SessionSnap{s})[s.ID]; got != ShortRepo(s.Repo) {
		t.Errorf("open chat among others: %q, want %q", got, ShortRepo(s.Repo))
	}
	// A title still wins over the folder.
	if got := closedName(live.ClosedSnap{ID: "0b8e5d9e-0000-4000-8000-000000000004", Title: "Ledger export review", Repo: "drill-chat"}); got == ShortRepo("drill-chat") || got == "?" {
		t.Errorf("titled closed chat: %q", got)
	}
}
