package live

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The usage key's figures: the limits and a gateway's spend limit come from the status line's file, and whether extra
// usage is on from the one field deckd reads in ~/.claude.json, read again only when that file changes.
func TestUsageReadsExtraUsageAndASpendLimit(t *testing.T) {
	home := t.TempDir()
	h := &Hub{cfg: Config{Home: home, Now: time.Now, Log: func(string, ...any) {}}, sources: map[string]*Source{"usage": {}}}
	write := func(p, s string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	feed, claude := filepath.Join(home, ".deckd", "statusline.json"), filepath.Join(home, ".claude.json")
	write(feed, `{"rate_limits":{"seven_day":{"used_percentage":100,"resets_at":1797289200}}}`)
	h.readUsage()
	if h.usage == nil || h.usage.Pct != 100 || h.usage.NoWeek || h.usage.Extra {
		t.Fatalf("no ~/.claude.json: %+v", h.usage)
	}
	write(claude, `{"projects":{"/work":{"history":[]}},"oauthAccount":{"emailAddress":"someone@example.com","hasExtraUsageEnabled":true}}`)
	h.readUsage()
	if !h.usage.Extra {
		t.Fatalf("extra usage on: %+v", h.usage)
	}
	h.extra.on = false // the file has not changed, so it is not read again
	h.readUsage()
	if h.usage.Extra {
		t.Fatal("~/.claude.json was read again though it had not changed")
	}
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(claude, later, later); err != nil {
		t.Fatal(err)
	}
	h.readUsage()
	if !h.usage.Extra {
		t.Fatal("~/.claude.json was not read again after it changed")
	}
	write(feed, `{"rate_limits":{"spend_limit":{"used_percentage":62.8,"resets_at":1798787200,"used_usd":314.12,"limit_usd":500,"period":"monthly"}}}`)
	h.readUsage()
	u := h.usage
	if u == nil || !u.NoWeek || u.Spend == nil || u.Spend.Pct != 63 || u.Spend.UsedUSD == nil || *u.Spend.UsedUSD != 314.12 ||
		u.Spend.LimitUSD == nil || *u.Spend.LimitUSD != 500 || u.Spend.Period != "monthly" || u.Spend.ResetsAt.IsZero() {
		t.Fatalf("a spend limit alone: %+v %+v", u, u.Spend)
	}
	write(feed, `{"rate_limits":{"five_hour":{"used_percentage":40}}}`)
	h.readUsage()
	if h.usage != nil {
		t.Fatalf("a 5-hour figure alone is not enough to show: %+v", h.usage)
	}
}
