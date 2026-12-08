package main

import (
	"os/exec"
	"strings"
	"testing"
)

// The deck talks to the network in two places only: its WebSocket to the Stream Deck app on 127.0.0.1 (package deck)
// and the preview page on 127.0.0.1 (package preview). Everything else, including every engine and action package,
// must not be able to reach the network even through its imports. GitHub and AWS are reached only by running the
// gh and aws programs the person already uses. This test keeps it so: a new import that pulls in net fails here.
func TestOnlyTheDeckLinkAndThePreviewCanReachTheNetwork(t *testing.T) {
	gobin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no go tool")
	}
	out, err := exec.Command(gobin, "list", "-f", `{{.ImportPath}}|{{join .Deps " "}}`, "github.com/topazoo/deckd/...").Output()
	if err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{"github.com/topazoo/deckd/cmd/deckd": true, "github.com/topazoo/deckd/internal/deck": true, "github.com/topazoo/deckd/internal/preview": true}
	network := map[string]bool{"net": true, "net/http": true, "crypto/tls": true, "net/rpc": true, "net/smtp": true}
	checked := 0
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		pkg, deps, _ := strings.Cut(line, "|")
		checked++
		if allowed[pkg] {
			continue
		}
		for _, d := range strings.Fields(deps) {
			if network[d] {
				t.Errorf("%s can reach the network (through %s); only %v may", pkg, d, []string{"internal/deck", "internal/preview"})
			}
		}
	}
	if checked < 10 {
		t.Fatalf("checked only %d packages", checked)
	}
}
