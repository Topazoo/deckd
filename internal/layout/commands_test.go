package layout

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/engine/github"
)

// Every command a chat leaves you counts on COMMANDS, a merge and an apply too: a chat left a merge and the key said
// 0 (2026-12-08, "docs-overhaul just gave a command for example"). Each key names what it runs, and a tap hands the
// command to its chat, the same for every kind.
func TestCommandsCountsEveryCommandAChatLeft(t *testing.T) {
	p := pr("ledgerly/php-sdk#10")
	a := withGate(chat("aa01", "docs refresh", "decide", "MERGE +1", time.Minute), "gh pr merge 10 -R ledgerly/php-sdk --squash", &p)
	a = withGate(a, "npm login", nil)
	b := withGate(chat("bb02", "infra", "decide", "APPLY +1", 2*time.Minute), `gh pr comment 7 -R ledgerly/infra --body "atlantis apply -d prod"`, nil)
	b = withGate(b, "aws sso login --profile dev-read", nil)
	s := snapOf(a, b)
	s.PRs[p.Key] = p
	if k := Layout(inp(t, s, NewMemory()))[6]; k.Face.Name != "4" || k.Tap == nil || k.Tap.View != "commands" {
		t.Fatalf("COMMANDS key: %+v", k.Face)
	}
	x := inp(t, s, NewMemory())
	x.View = View{Name: "commands"}
	keys := Layout(x)
	var names []string
	for _, c := range keys[2:6] {
		names = append(names, c.Face.Name)
		if c.Tap == nil || c.Tap.Kind != "handoff" || !strings.HasPrefix(c.Tap.Text, "! ") {
			t.Errorf("%s: tap %+v", c.Face.Name, c.Tap)
		}
	}
	want := []string{"MERGE PHP SDK #10", "RUN NPM LOGIN", "APPLY INFRA PROD", "SIGN IN AWS"}
	if !slices.Equal(names, want) {
		t.Fatalf("names %q, want %q", names, want)
	}
}

// A merge whose PR is merged already asks nothing: it leaves COMMANDS as it leaves the chat's key.
func TestCommandsLeaveOutADoneMerge(t *testing.T) {
	p := pr("ledgerly/php-sdk#10", func(p *github.PR) { p.State = "MERGED" })
	s := snapOf(withGate(chat("aa01", "docs refresh", "quiet", "IDLE", time.Minute), "gh pr merge 10 -R ledgerly/php-sdk --squash", &p))
	s.PRs[p.Key] = p
	if k := Layout(inp(t, s, NewMemory()))[6]; k.Face.Name != "0" {
		t.Fatalf("COMMANDS key: %+v", k.Face)
	}
}

// A command with no pattern is named by what it runs, in a few words: the program and its first words, or the
// script a shell or language runs.
func TestCommandWordsNameWhatACommandRuns(t *testing.T) {
	for cmd, want := range map[string]string{
		"npm login":                                              "NPM LOGIN",
		"gh run rerun 4747 -R acme/sdk --failed":                 "GH RUN RERUN",
		"git -C /Users/someone/repos/api push":                   "GIT",
		"bash ~/x/live-changes/publish_pr_guides.sh 714 --apply": "PUBLISH PR GUIDES",
		"python3 ~/.x/feed-config/e2e/s4/e7_env.py":              "E7 ENV",
		"zsh /Users/someone/x/apply-1127-staging.sh":             "APPLY 1127 STAGING",
		"/Users/someone/x/portal/backend/deploy.sh":              "DEPLOY",
		"open ~/x/out/gallery.html":                              "OPEN GALLERY",
		"(cd ~/repos/api && npm run build)":                      "NPM RUN BUILD",
		"P=/tmp/x bash ~/x/check.sh":                             "CHECK",
		"aws sts get-caller-identity --profile x":                "AWS STS",
		"for r in a b; do gh api x; done":                        "COMMAND",
	} {
		if got := commandWords(cmd); got != want {
			t.Errorf("%q: %q, want %q", cmd, got, want)
		}
	}
}

// A chat whose name is too long for the line under a command keeps its first words there, so you can tell which chat
// left it ("FROM A CHAT" said nothing when three chats had commands).
func TestCommandsSayWhichChatEvenWhenItsNameIsLong(t *testing.T) {
	s := snapOf(withGate(chat("cc03", "receipt upload single card", "decide", "RUN", time.Minute), "npm login", nil))
	x := inp(t, s, NewMemory())
	x.View = View{Name: "commands"}
	st := Layout(x)[2].Face.State
	if st == "FROM A CHAT" || st == "" || !strings.HasPrefix("RECEIPT UPLOAD SINGLE CARD", st) {
		t.Fatalf("state %q", st)
	}
}
