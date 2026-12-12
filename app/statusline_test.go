package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The shape Claude Code sends, trimmed: the usage windows sit beside folders, ids and cost, which must not be kept.
const status = `{"session_id":"abc","cwd":"/work/secret-project","model":{"id":"m"},"cost":{"total_cost_usd":3.2},
 "rate_limits":{"five_hour":{"used_percentage":41.5,"resets_at":1797260400,"note":"x"},
                "seven_day":{"used_percentage":27,"resets_at":1797289200},
                "opus_week":{"used_percentage":9,"resets_at":1797289200}}}`

func TestStatuslineKeepsOnlyTheUsageFigures(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".deckd")
	if !keepUsage(strings.NewReader(status), dir) {
		t.Fatal("nothing written")
	}
	b, err := os.ReadFile(filepath.Join(dir, "statusline.json"))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"rate_limits":{"five_hour":{"used_percentage":41.5,"resets_at":1797260400},"seven_day":{"used_percentage":27,"resets_at":1797289200}}}`
	if string(b) != want {
		t.Errorf("file:\n got  %s\n want %s", b, want)
	}
	if fi, _ := os.Stat(filepath.Join(dir, "statusline.json")); fi.Mode().Perm() != 0o600 {
		t.Errorf("file mode %v, want 0600", fi.Mode().Perm())
	}
	if fi, _ := os.Stat(dir); fi.Mode().Perm() != 0o700 {
		t.Errorf("folder mode %v, want 0700", fi.Mode().Perm())
	}
}

func TestStatuslineLeavesTheLastFileWhenNoFiguresArrive(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "statusline.json")
	if err := os.WriteFile(p, []byte(`{"rate_limits":{"seven_day":{"used_percentage":27}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, in := range []string{
		`{"session_id":"abc"}`, // before the first reply
		`{"rate_limits":{}}`,   // a plan without limits
		`{"rate_limits":{"seven_day":{"resets_at":1797289200}}}`, // no percentage
		`not json`,
	} {
		if keepUsage(strings.NewReader(in), dir) {
			t.Errorf("wrote for %s", in)
		}
	}
	if b, _ := os.ReadFile(p); string(b) != `{"rate_limits":{"seven_day":{"used_percentage":27}}}` {
		t.Errorf("last file changed: %s", b)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".statusline-*")); len(left) != 0 {
		t.Errorf("temporary files left: %v", left)
	}
}

func TestStatuslineDropsAResetTimeOfAnOddShape(t *testing.T) {
	dir := t.TempDir()
	in := `{"rate_limits":{"seven_day":{"used_percentage":27,"resets_at":{"nested":["a","b"]}}}}`
	if !keepUsage(strings.NewReader(in), dir) {
		t.Fatal("nothing written")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "statusline.json")); string(b) != `{"rate_limits":{"seven_day":{"used_percentage":27}}}` {
		t.Errorf("file: %s", b)
	}
}

// Behind a Claude apps gateway that sets a spend limit, Claude Code adds rate_limits.spend_limit: the share, its reset,
// and (from a separate request every few minutes) the dollars spent, the limit and its period. The deck keeps them
// all, alone or beside the other windows.
func TestStatuslineKeepsASpendLimit(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{
			`{"rate_limits":{"seven_day":{"used_percentage":27,"resets_at":1797289200},
			  "spend_limit":{"used_percentage":62.8,"resets_at":1798787200,"used_usd":314.12,"limit_usd":500,"period":"monthly","x":1}}}`,
			`{"rate_limits":{"seven_day":{"used_percentage":27,"resets_at":1797289200},"spend_limit":{"used_percentage":62.8,"resets_at":1798787200,"used_usd":314.12,"limit_usd":500,"period":"monthly"}}}`,
		},
		{ // the dollars have not come yet
			`{"rate_limits":{"spend_limit":{"used_percentage":12,"resets_at":1798787200}}}`,
			`{"rate_limits":{"spend_limit":{"used_percentage":12,"resets_at":1798787200}}}`,
		},
		{ // past the limit: the share runs over 100
			`{"rate_limits":{"spend_limit":{"used_percentage":104,"used_usd":520,"limit_usd":500,"period":"weekly"}}}`,
			`{"rate_limits":{"spend_limit":{"used_percentage":104,"used_usd":520,"limit_usd":500,"period":"weekly"}}}`,
		},
		{ // amounts and periods the deck cannot use are dropped, the share kept
			`{"rate_limits":{"spend_limit":{"used_percentage":40,"used_usd":-3,"limit_usd":0,"period":"hourly"}}}`,
			`{"rate_limits":{"spend_limit":{"used_percentage":40}}}`,
		},
	} {
		dir := t.TempDir()
		if !keepUsage(strings.NewReader(c.in), dir) {
			t.Fatalf("nothing written for %s", c.in)
		}
		if b, _ := os.ReadFile(filepath.Join(dir, "statusline.json")); string(b) != c.want {
			t.Errorf("file:\n got  %s\n want %s", b, c.want)
		}
	}
}
