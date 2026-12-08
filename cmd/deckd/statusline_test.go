package main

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
