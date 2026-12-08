package layout

import (
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/engine/github"
	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/face"
)

// A chat that asks to merge or apply opens that PR's or plan's page, where the hold and OPEN CHAT both are; every
// other chat, and a PR the deck cannot show, goes to the chat's tab.
func TestAChatThatAsksToMergeOpensThePR(t *testing.T) {
	mine := pr("ledgerly/api#42")
	theirs := pr("ledgerly/api#43", func(p *github.PR) { p.Author = "someone-else" })
	cases := []struct {
		name     string
		s        live.SessionSnap
		prs      []github.PR
		view, id string
		wantPage bool
	}{
		{"merge offer, your PR", withGate(chat("aa01", "api", "decide", "MERGE", time.Minute), "gh pr merge 42 --repo ledgerly/api --squash", &mine),
			[]github.PR{mine}, "pr", "ledgerly/api#42", true},
		{"apply offer", withGate(chat("aa02", "infra", "decide", "APPLY", time.Minute), "gh pr comment 512 --repo ledgerly/platform --body 'atlantis apply -p prod-platform'", nil),
			nil, "plan", "", true},
		{"merge offer, someone else's PR", withGate(chat("aa03", "api", "decide", "MERGE", time.Minute), "gh pr merge 43 --repo ledgerly/api --squash", &theirs),
			[]github.PR{theirs}, "", "", false},
		{"a question, with a merge offered earlier", withGate(chat("aa04", "api", "decide", "ANSWER?", time.Minute), "gh pr merge 42 --repo ledgerly/api --squash", &mine),
			[]github.PR{mine}, "", "", false},
		{"a command to run", withGate(chat("aa05", "deploys", "decide", "RUN", time.Minute), "gh workflow run deploy-dev.yml --repo ledgerly/api -f ref=main", nil),
			nil, "", "", false},
	}
	for _, c := range cases {
		s := snapOf(c.s)
		for _, p := range c.prs {
			s.PRs[p.Key] = p
		}
		k := Layout(inp(t, s, NewMemory()))[0]
		if k.Face.Kind != face.Chat || k.Tap == nil {
			t.Fatalf("%s: first key %+v tap %+v", c.name, k.Face, k.Tap)
		}
		switch {
		case c.wantPage && (k.Tap.Kind != "view" || k.Tap.View != c.view || (c.id != "" && k.Tap.ID != c.id) || k.Face.Mark != face.MarkPage):
			t.Errorf("%s: tap %+v mark %q, want the %s page", c.name, k.Tap, k.Face.Mark, c.view)
		case !c.wantPage && (k.Tap.Kind != "raise" || k.Face.Mark != face.MarkOut):
			t.Errorf("%s: tap %+v mark %q, want its tab", c.name, k.Tap, k.Face.Mark)
		}
	}
}

// OPEN CHAT on the page a chat's offer leads to goes to the chat itself, never back to that page; its bubble keeps
// the chat's state.
func TestOpenChatOnTheOfferPageGoesToTheChat(t *testing.T) {
	p := pr("ledgerly/api#42")
	s := snapOf(withGate(chat("aa01", "api", "decide", "MERGE", time.Minute), "gh pr merge 42 --repo ledgerly/api --squash", &p))
	s.PRs[p.Key] = p
	x := inp(t, s, NewMemory())
	x.View = View{Name: "pr", ID: p.Key}
	k := Layout(x)[4]
	if k.Tap == nil || k.Tap.Kind != "raise" || k.Face.Mark != face.MarkOut || k.Face.State != "OPEN CHAT" || k.Face.Icon != "chat-circle-text" {
		t.Fatalf("OPEN CHAT: tap %+v face %+v", k.Tap, k.Face)
	}
}
