package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// The decks a run leaves on another profile go to the next run once, and only to a run that starts soon after.
func TestTheHandOverGoesToTheNextRunOnce(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".deckd")
	now := time.Date(2026, 12, 12, 5, 30, 0, 0, time.UTC)
	saveHandOver(dir, []string{"DECK-B", "DECK-A"}, now)
	if fi, err := os.Stat(filepath.Join(dir, handOverFile)); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("hand-over file: %v %v", fi, err)
	}
	if got := takeHandOver(dir, now.Add(4*time.Second)); !slices.Equal(got, []string{"DECK-B", "DECK-A"}) {
		t.Fatalf("the next run got %v", got)
	}
	if got := takeHandOver(dir, now.Add(5*time.Second)); got != nil {
		t.Fatalf("a second run got %v as well", got)
	}
	saveHandOver(dir, []string{"DECK-A"}, now)
	if got := takeHandOver(dir, now.Add(3*time.Minute)); got != nil {
		t.Fatalf("a start long after got %v", got)
	}
	if _, err := os.Stat(filepath.Join(dir, handOverFile)); !os.IsNotExist(err) {
		t.Fatalf("an old hand-over was left behind: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, handOverFile), []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := takeHandOver(dir, now); got != nil {
		t.Fatalf("a broken file gave %v", got)
	}
}
