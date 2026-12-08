package model

import (
	"slices"
	"testing"
)

func offerLines(os []Offer) []string {
	var out []string
	for _, o := range os {
		out = append(out, o.Kind+": "+o.Cmd)
	}
	return out
}

// Chats leave you a command inside a bullet or a sentence as often as on a line of its own (43 of 700 commands in a
// week of real replies, 2026-12-08, none of them read before): the deck reads it there too.
func TestOffersInReadsCommandsInBulletsAndSentences(t *testing.T) {
	text := "Two things wait on you:\n" +
		"1. Run `! aws sso login --profile dev-read`. Then I'll redo the check.\n" +
		"- **Merge:** `! gh pr merge 177 -R acme/sdk --squash`\n" +
		"If GitHub refuses, the fallback is `! gh pr update-branch 12 -R acme/api`, then the merge again."
	got := offerLines(OffersIn(text))
	want := []string{"sso: aws sso login --profile dev-read", "merge: gh pr merge 177 -R acme/sdk --squash",
		"command: gh pr update-branch 12 -R acme/api"}
	if !slices.Equal(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

// A command the deck has no pattern for still asks something of you, so it is kept, to copy into its chat (152 of 700
// in a week were dropped before).
func TestOffersInKeepsCommandsItHasNoPatternFor(t *testing.T) {
	text := "Ready when you are:\n\n```\n! gh run rerun 4747 -R acme/sdk --failed\n! npm login\n```"
	got := OffersIn(text)
	if len(got) != 2 || got[0] != (Offer{Kind: "command", Verb: "RUN", Cmd: "gh run rerun 4747 -R acme/sdk --failed"}) ||
		got[1] != (Offer{Kind: "command", Verb: "RUN", Cmd: "npm login"}) {
		t.Fatalf("got %+v", got)
	}
}

// Backticks and bangs that are not a command left for you are not read as one.
func TestOffersInSkipsBangsThatAreNotCommands(t *testing.T) {
	text := "Lines marked `!!` have no tie-out. In Go, `a != b` and `!ok` are code.\n" +
		"Type `!` and then the command. CSS keeps `!important`, and `! ` alone is nothing.\n" +
		"! **Careful:** this line is a warning, not a command."
	if got := OffersIn(text); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
}

// A command split over lines with backslashes is one command: what is copied must run as written.
func TestOffersInJoinsLinesThatEndInABackslash(t *testing.T) {
	text := "```\n! gh pr create --title \"fix: x\" \\\n  --body \"y\" \\\n  --base main\n```\nThen tell me."
	got := OffersIn(text)
	if len(got) != 1 || got[0].Cmd != `gh pr create --title "fix: x" --body "y" --base main` {
		t.Fatalf("got %+v", got)
	}
}

// The same command in a bullet and again in a block is one thing to do; a line that starts with a quoted command and
// goes on in words gives the command alone.
func TestOffersInListsEachCommandOnce(t *testing.T) {
	text := "- `! gh pr merge 10 -R acme/sdk --squash`\n\n```\n! gh pr merge 10 -R acme/sdk --squash\n```\n" +
		"`! op signin` (then tell me to retry)"
	got := offerLines(OffersIn(text))
	want := []string{"merge: gh pr merge 10 -R acme/sdk --squash", "command: op signin"}
	if !slices.Equal(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}
