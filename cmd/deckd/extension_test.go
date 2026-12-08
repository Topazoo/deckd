package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// deckd doctor reads the deck's log to say whether the calls extension reached the deck since the plugin started.
func TestDoctorSaysWhetherTheExtensionReachedTheDeck(t *testing.T) {
	log := filepath.Join(t.TempDir(), "deckd.log")
	for _, c := range []struct{ lines, want string }{
		{"", "not heard from in the deck's log"},
		{"2026-12-08 09:21:00.000 start, pid 10\nshort\n", "not heard from since the deck started at 2026-12-08 09:21:00"},
		{"2026-12-08 09:21:00.000 start, pid 10\n2026-12-08 09:22:00.000 calls extension: connected\n", "connected at 2026-12-08 09:22:00"},
		{"2026-12-08 09:21:00.000 start, pid 10\n2026-12-08 09:22:00.000 calls extension: connected\n2026-12-08 09:40:00.000 calls extension: disconnected\n", "last heard 2026-12-08 09:40:00 disconnected"},
		{"2026-12-08 09:22:00.000 calls extension: connected\n2026-12-08 10:00:00.000 start, pid 11\n", "not heard from since the deck started at 2026-12-08 10:00:00"},
		{"2026-12-08 10:00:00.000 start, pid 11\n2026-12-08 10:01:00.000 calls extension: refused a connection that did not pair (an older copy)\n", "refused one that could not pair at 2026-12-08 10:01:00"},
		{"2026-12-08 10:00:00.000 start, pid 11\n2026-12-08 10:01:00.000 calls extension: refused a connection that did not pair\n2026-12-08 10:05:00.000 calls extension: connected\n", "connected at 2026-12-08 10:05:00"},
		{"2026-12-08 10:00:00.000 start, pid 11\n2026-12-08 10:00:00.200 calls bridge: no pairing key (deckd install -yes writes it)\n", "the deck has no pairing key"},
	} {
		if err := os.WriteFile(log, []byte(c.lines), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := extensionWord(log, "/x/browser-extension"); !strings.HasPrefix(got, c.want) {
			t.Errorf("%q: %q, want it to start %q", c.lines, got, c.want)
		}
	}
	if got := extensionWord(filepath.Join(t.TempDir(), "none.log"), "/x/browser-extension"); !strings.HasPrefix(got, "no deck log yet") {
		t.Errorf("no log: %q", got)
	}
}
