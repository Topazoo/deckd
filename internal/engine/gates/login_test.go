package gates

import "testing"

// While the deck does not know who you are, no PR is yours, and a gate says so in its own word: NOT YOURS read as
// someone else's PR when the deck had only failed to ask gh at its start (audit 2026-12-08). The login can be set
// later, when gh answers.
func TestAGateSaysWhenTheLoginIsUnknown(t *testing.T) {
	t.Cleanup(func() { SetMe("tester") })
	g := Parse("gh pr merge 7 --repo Org/repo --squash")
	p := good()
	SetMe("")
	if Mine("tester") {
		t.Fatal("a PR is mine with no login")
	}
	if c := Preflight(g, &p, now); c.Refusal != "NO LOGIN" {
		t.Fatalf("refusal %q, want NO LOGIN", c.Refusal)
	}
	SetMe("tester")
	if !Mine("tester") || Login() != "tester" {
		t.Fatal("the login set later does not count")
	}
	if c := Preflight(g, &p, now); c.Refusal != "" {
		t.Fatalf("refusal %q once the login is known", c.Refusal)
	}
}
