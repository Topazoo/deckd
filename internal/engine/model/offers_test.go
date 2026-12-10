package model

import (
	"slices"
	"strings"
	"testing"
	"time"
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

// Claude Code writes a final reply as two records, the thinking and then the text, and both carry stop_reason
// end_turn. The commands are in the second: reading them at the first lost 86 of 296 offered commands in 7 days and
// showed the previous reply's 56 times (audit 2026-12-08).
func TestOffersInTheReplysTextRecordCount(t *testing.T) {
	s := New("x")
	s.Feed([]byte(`{"type":"user","timestamp":"2026-12-02T07:23:35Z","message":{"role":"user","content":"merge it when ready"}}`))
	s.Feed([]byte(`{"type":"assistant","timestamp":"2026-12-02T07:23:51.522Z","message":{"role":"assistant","stop_reason":"end_turn","content":[{"type":"thinking","thinking":"checking the PR"}]}}`))
	s.Feed([]byte(`{"type":"assistant","timestamp":"2026-12-02T07:23:51.530Z","message":{"role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"Ready:\n\n! gh pr merge 745 --repo acme/payments-api --squash"}]}}`))
	if len(s.Offers) != 1 || s.Offers[0].Kind != "merge" || s.Offers[0].Ref != "745" {
		t.Fatalf("offers after the text record: %+v, want the merge of 745", s.Offers)
	}
}

// The other way round: a reply that offers nothing leaves no offer, not even for the moment between its two records.
func TestAReplyThatOffersNothingLeavesNoOldOffer(t *testing.T) {
	s := New("x")
	s.Feed([]byte(`{"type":"user","timestamp":"2026-12-08T09:20:00Z","message":{"role":"user","content":"first"}}`))
	s.Feed([]byte(`{"type":"assistant","timestamp":"2026-12-08T09:23:14Z","message":{"role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"Merge when ready:\n\n! gh pr merge 652 -R acme/docs-site --squash"}]}}`))
	if len(s.Offers) != 1 {
		t.Fatalf("setup: %+v", s.Offers)
	}
	s.Feed([]byte(`{"type":"user","timestamp":"2026-12-08T09:23:20Z","message":{"role":"user","content":"what changed?"}}`))
	s.Feed([]byte(`{"type":"assistant","timestamp":"2026-12-08T09:23:34.100Z","message":{"role":"assistant","stop_reason":"end_turn","content":[{"type":"thinking","thinking":"answer"}]}}`))
	if len(s.Offers) != 0 {
		t.Fatalf("offers between the thinking and the text: %+v, want none", s.Offers)
	}
	s.Feed([]byte(`{"type":"assistant","timestamp":"2026-12-08T09:23:34.110Z","message":{"role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"Only the docs page changed. Nothing to run."}]}}`))
	if len(s.Offers) != 0 {
		t.Fatalf("offers after a reply that offers nothing: %+v, want none", s.Offers)
	}
}

// A command that feeds a heredoc is its command line and the heredoc, to the end word. Seen 2026-12-09: a branch
// protection PUT with its JSON under it, of which the deck kept the first line, so it copied a command that could not
// run and never saw the command run.
func TestOffersInReadsAHeredocWithItsCommand(t *testing.T) {
	text := "The apply worked. Now protect main:\n\n" +
		"! gh api -X PUT repos/acme/widgets/branches/main/protection --input - <<'JSON'\n" +
		"{\n  \"enforce_admins\": true,\n  \"restrictions\": null\n}\nJSON\n\n" +
		"Then:\n\n! gh pr merge 11 -R acme/widgets --squash"
	got := OffersIn(text)
	want := "gh api -X PUT repos/acme/widgets/branches/main/protection --input - <<'JSON'\n" +
		"{\n  \"enforce_admins\": true,\n  \"restrictions\": null\n}\nJSON"
	if len(got) != 2 || got[0].Cmd != want || got[0].Kind != "command" || got[1].Kind != "merge" {
		t.Fatalf("got %+v", got)
	}
	if !IsHeredocCommand(got[0].Cmd) || IsHeredocCommand(got[1].Cmd) {
		t.Error("IsHeredocCommand: want true for the PUT and false for the merge")
	}
}

// In a list item the command and its heredoc carry the item's indent, and the heredoc loses it with the command. A
// here-string (<<<) has no lines to read, and a heredoc that does not end before a code fence reads none.
func TestOffersInHeredocEdges(t *testing.T) {
	text := "1. Write the file:\n   ! cat > /tmp/x.json <<EOF\n   {\"a\": 1}\n   EOF\n" +
		"2. Then `! jq . /tmp/x.json`\n" +
		"! grep -c x <<< \"$list\"\n" +
		"```\n! psql <<'SQL'\nselect 1;\n```\n! aws sso login --profile dev"
	got := offerLines(OffersIn(text))
	want := []string{"command: cat > /tmp/x.json <<EOF\n{\"a\": 1}\nEOF", "command: jq . /tmp/x.json",
		"command: grep -c x <<< \"$list\"", "command: psql <<'SQL'", "sso: aws sso login --profile dev"}
	if !slices.Equal(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

// A bang clears the offer it ran when it is the same command, though not the same text: a heredoc command whose JSON
// you changed first, and a command you typed over lines with backslashes, which the deck read joined. A heredoc
// command with another command line is another command.
func TestABangClearsTheMultiLineCommandItRan(t *testing.T) {
	put := "gh api -X PUT repos/acme/widgets/branches/main/protection --input - <<'JSON'\n{\n  \"enforce_admins\": true\n}\nJSON"
	s := New("x")
	feedAll(t, s, prompt(0, "protect main, then merge"),
		reply(time.Minute, "Run these:\n\n! "+put+"\n\n! gh pr create --title \"fix: x\" \\\n  --base main\n\n"+
			"! gh pr merge 11 -R acme/widgets --squash"))
	if len(s.Offers) != 3 {
		t.Fatalf("setup: %q", offerLines(s.Offers))
	}
	feedAll(t, s, bang(90*time.Second, strings.Replace(put, "acme/widgets", "acme/gadgets", 1)))
	if len(s.Offers) != 3 {
		t.Fatalf("a PUT to another repo cleared an offer: %q", offerLines(s.Offers))
	}
	feedAll(t, s, bang(2*time.Minute, strings.Replace(put, "true", "false", 1)),
		bang(3*time.Minute, "gh pr create --title \"fix: x\" \\\n  --base main"))
	if got := offerLines(s.Offers); !slices.Equal(got, []string{"merge: gh pr merge 11 -R acme/widgets --squash"}) {
		t.Fatalf("offers after the two bangs: %q", got)
	}
}
