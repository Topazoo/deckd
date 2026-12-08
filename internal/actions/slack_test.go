package actions

import (
	"context"
	"testing"

	"github.com/topazoo/deckd/internal/layout"
)

// The Slack page's OPEN SLACK key names no channel. It answered NO CHANNEL and opened nothing; it opens the workspace
// (or Slack itself when the settings name none), and a channel key still opens its channel.
func TestOpenSlackWithoutAChannelOpensTheWorkspace(t *testing.T) {
	for _, c := range []struct{ team, id, url string }{
		{"T0123456", "", "slack://open?team=T0123456"},
		{"", "", "slack://open"},
		{"T0123456", "C0123456", "slack://channel?team=T0123456&id=C0123456"},
	} {
		env, calls := testEnv(t)
		env.Cfg.Slack.Team = c.team
		r := openSlack(context.Background(), env, layout.Action{Kind: "slack", ID: c.id})
		if !r.OK || len(*calls) != 1 || (*calls)[0].name != open || len((*calls)[0].args) != 1 || (*calls)[0].args[0] != c.url {
			t.Fatalf("team %q, channel %q: %+v, ran %+v; want %s %s", c.team, c.id, r, *calls, open, c.url)
		}
	}
}
