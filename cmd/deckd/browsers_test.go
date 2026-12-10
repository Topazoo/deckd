package main

import (
	"strings"
	"testing"

	"github.com/topazoo/deckd/internal/config"
)

// A browser "browsers" lists that the deck cannot read is said in doctor and the log; a short name it knows is not.
func TestABrowserTheDeckCannotReadIsSaid(t *testing.T) {
	got := browserProblems(&config.Config{Browser: "Arc", Browsers: []string{"Dia", "chrome", "Netscape"}})
	if len(got) != 1 || !strings.Contains(got[0], `"Netscape"`) || !strings.Contains(got[0], "Google Chrome") {
		t.Fatalf("problems: %q", got)
	}
}
