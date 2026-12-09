package live

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// work is one tool call and its result of about size bytes, at d.
func work(i, size int, d time.Duration) []any {
	id := "tu" + strconv.Itoa(i)
	return []any{
		map[string]any{"type": "assistant", "timestamp": ts(d), "message": map[string]any{"role": "assistant", "stop_reason": "tool_use",
			"content": []any{map[string]any{"type": "tool_use", "id": id, "name": "Bash", "input": map[string]any{"command": "make check"}}}}},
		map[string]any{"type": "user", "timestamp": ts(d), "message": map[string]any{"role": "user",
			"content": []any{map[string]any{"type": "tool_result", "tool_use_id": id, "content": strings.Repeat("ok ", size/3)}}}},
	}
}

// longTurn is more than the 2 MB a deck start reads first, of tool calls and results.
func longTurn(f *fixture, from time.Duration) {
	for i := range 25 {
		f.append(work(i, 100_000, from+time.Duration(i)*time.Second)...)
	}
}

// After a deck start, a turn longer than the first read still has its prompt read: 94 of 1,720 turns in a week were
// longer, and 44 of them, started by a peer, a /loop or a task report, read as his turn (audit 2026-12-08). The deck
// reads further back until it finds the prompt.
func TestALongTurnKeepsWhoStartedItAcrossAStart(t *testing.T) {
	for who, want := range map[string]string{"human": "YOUR TURN", "peer": "UPDATED"} {
		f := newFixture(t)
		f.append(map[string]any{"type": "user", "timestamp": ts(-30 * time.Minute), "turnOrigin": who, "isMeta": who != "human",
			"message": map[string]any{"role": "user", "content": "check the build"}})
		longTurn(f, -29*time.Minute)
		f.append(reply("All checks passed.", -time.Minute))
		f.registry("idle")
		f.start()
		f.waitFor(who+": "+want, func(s Snapshot) bool { x := one(s); return x != nil && x.State == want })
	}
}

// A link a chat published stays on the deck after a restart, though the chat went on long enough to push it out of the
// part of the transcript a start reads: 40 of 49 chat link sightings left that part within an hour (audit 2026-12-08).
func TestAPublishedLinkSurvivesARestart(t *testing.T) {
	const link = "https://claude.ai/artifact/AbCdEfGhIjKlMnOpQrStUv"
	f := newFixture(t)
	f.append(prompt("publish the plan", -40*time.Minute), reply("Published: "+link, -39*time.Minute))
	f.registry("idle")
	f.start()
	has := func(s Snapshot) bool {
		x := one(s)
		if x == nil {
			return false
		}
		for _, l := range x.Links {
			if l.URL == link {
				return true
			}
		}
		return false
	}
	f.waitFor("the published link", has)
	f.append(prompt("now the tests", -30*time.Minute))
	longTurn(f, -29*time.Minute)
	f.append(reply("Tests pass.", -time.Minute))
	f.waitFor("the later turn", func(s Snapshot) bool { x := one(s); return x != nil && strings.Contains(x.LastText, "Tests pass") })
	f.stop()
	f.start()
	f.waitFor("the published link after a restart", has)
}

// A restart keeps what a chat mentioned before the part a start reads first: its PRs and links, Slack's too. A
// restart forgot 58 of 68 PRs (audit 2026-12-08); the rest of each transcript is read in the background.
func TestARestartKeepsWhatAChatMentionedEarlier(t *testing.T) {
	const link = "https://claude.ai/artifact/ZyXwVuTsRqPoNmLkJiHgFe"
	f := newFixture(t)
	f.append(prompt("open the PR", -3*time.Hour),
		reply("Opened https://github.com/Ledgerly/api/pull/42 and posted in https://acme.slack.com/archives/C0123ABCD/p1733650000123456; plan at "+link, -3*time.Hour+time.Minute))
	f.append(prompt("now the tests", -2*time.Hour))
	longTurn(f, -2*time.Hour+time.Minute)
	f.append(reply("Tests pass.", -50*time.Minute))
	f.append(prompt("anything else?", -10*time.Minute), reply("Nothing else.", -9*time.Minute)) // the first read finds this prompt
	f.registry("idle")
	f.start()
	f.waitFor("the chat's earlier PR and links", func(s Snapshot) bool {
		x := one(s)
		if x == nil || !slices.Contains(x.PRs, "Ledgerly/api#42") {
			return false
		}
		has := func(u string) bool { return slices.ContainsFunc(x.Links, func(l LinkSnap) bool { return l.URL == u }) }
		return has(link) && has("https://acme.slack.com/archives/C0123ABCD/p1733650000123456")
	})
	if x := one(f.hub.Snapshot()); !strings.Contains(x.LastText, "Nothing else") {
		t.Errorf("the earlier read changed the chat's last words: %q", x.LastText)
	}
}
