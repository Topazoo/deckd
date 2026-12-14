package codexusage

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/codexusage/model"
)

var fixed = time.Date(2026, 12, 8, 20, 0, 0, 0, time.UTC)

func testSource(t *testing.T, enabled *bool) (*Source, string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("CODEX_HOME", dir)
	s := New(enabled)
	s.now = func() time.Time { return fixed }
	t.Cleanup(s.Close)
	day := filepath.Join(dir, "sessions", fixed.Format("2006/01/02"))
	if e := os.MkdirAll(day, 0700); e != nil {
		t.Fatal(e)
	}
	return s, day
}
func header(provider string) string {
	return fmt.Sprintf("{\"type\":\"session_meta\",\"payload\":{\"model_provider\":%q,\"private\":\"fixture-only instructions\"}}\n", provider)
}
func record(at time.Time, value float64, mins int) string {
	return fmt.Sprintf("{\"timestamp\":%q,\"type\":\"event_msg\",\"payload\":{\"type\":\"token_count\",\"private\":\"fixture-only convo\",\"rate_limits\":{\"limit_id\":\"codex\",\"secondary\":null,\"primary\":{\"window_minutes\":%d,\"used_percent\":%g,\"resets_at\":%d}}}}\n", at.Format(time.RFC3339Nano), mins, value, at.Add(time.Duration(mins)*time.Minute).Unix())
}
func put(t *testing.T, p, data string) {
	t.Helper()
	if e := os.WriteFile(p, []byte(data), 0600); e != nil {
		t.Fatal(e)
	}
}
func appendTo(t *testing.T, path, b string) {
	t.Helper()
	f, e := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if e != nil {
		t.Fatal(e)
	}
	_, e = f.WriteString(b)
	if e != nil {
		t.Fatal(e)
	}
	if e = f.Close(); e != nil {
		t.Fatal(e)
	}
}
func quota(s *Source) model.Snapshot {
	s.Poll(context.Background())
	return s.Add(nil)["codexUsage"].(model.Snapshot)
}

func TestBoundedChangedTailReportsOnlyAccountNumericWindows(t *testing.T) {
	s, d := testSource(t, nil)
	p := filepath.Join(d, "rollout-01.jsonl")
	first := fixed.Add(-time.Minute)
	put(t, p, header("openai")+strings.Repeat("z", 2*tailBytes)+"\n"+record(first, 58, 10080))
	got := quota(s)
	if !got.Enabled || got.Status != "ready" || !got.At.Equal(first) || got.Week == nil || got.Week.Used != 58 || got.Five != nil || got.Origin != origin {
		t.Fatalf("weekly-only report: %+v", got)
	}
	latest := record(fixed, 61.5, 300)
	appendTo(t, p, latest[:len(latest)/2])
	got = quota(s)
	if got.Week == nil || got.Five != nil {
		t.Fatal("partial record invented a new window")
	}
	appendTo(t, p, latest[len(latest)/2:])
	got = quota(s)
	if got.Five == nil || got.Five.Used != 61.5 || got.Week != nil {
		t.Fatal("missing window retained a different observation")
	}
	b, e := json.Marshal(got)
	if e != nil || strings.Contains(string(b), "fixture-only") || strings.Contains(string(b), "rollout") {
		t.Fatal("reported projection included private content")
	}
	for _, v := range s.files {
		if v.offset <= tailBytes {
			t.Fatal("tail cursor did not advance to actual file location")
		}
	}
	// A fresh provider-incompatible file at the exact same path must revoke the previous samples.
	if e := os.Rename(p, p+".old"); e != nil {
		t.Fatal(e)
	}
	put(t, p, header("third-party")+record(fixed, 99, 300))
	got = quota(s)
	if got.Five != nil || got.Week != nil || got.Status != "unavailable" {
		t.Fatal("foreign rotated file inherited account history")
	}
	put(t, p, header("openai")+record(fixed, 26, 300))
	got = quota(s)
	if got.Five == nil || got.Five.Used != 26 {
		t.Fatal("rewrite was not recognized")
	}
	if e := os.Remove(p); e != nil {
		t.Fatal(e)
	}
	got = quota(s)
	if got.Five != nil || got.Status == "ready" {
		t.Fatal("deleted file still advertised a healthy quota")
	}
}
func TestUntrustedFilesAndElapsedRecords(t *testing.T) {
	s, d := testSource(t, nil)
	outside := filepath.Join(t.TempDir(), "outside")
	put(t, outside, header("openai")+record(fixed, 88, 300))
	if e := os.Symlink(outside, filepath.Join(d, "rollout-linked.jsonl")); e != nil {
		t.Fatal(e)
	}
	yesterday := filepath.Join(s.root, "sessions", "2026", "12", "07")
	untrusted := t.TempDir()
	put(t, filepath.Join(untrusted, "rollout-bad.jsonl"), header("openai")+record(fixed, 70, 300))
	if e := os.Symlink(untrusted, yesterday); e != nil {
		t.Fatal(e)
	}
	valid := filepath.Join(d, "rollout-valid.jsonl")
	at := fixed.Add(-7 * time.Hour)
	put(t, valid, header("openai")+record(at, 5, 300)+record(fixed.Add(time.Hour), 97, 10080)+strings.Replace(record(fixed, 99, 10080), `"codex"`, `"other"`, 1))
	got := quota(s)
	if !got.At.Equal(at) || got.Five == nil || got.Five.Used != 5 || got.Week != nil || got.WindowState(got.Five, fixed) != "expired" {
		t.Fatalf("invalid source leaked into reports: %+v", got)
	}
	off := false
	disabled, _ := testSource(t, &off)
	got = quota(disabled)
	if got.Enabled || got.Status != "disabled" || len(disabled.files) != 0 {
		t.Fatal("disabled reader touched files")
	}
}
func TestRateFieldsAreCheckedAndEitherSlotCanRepresentWeek(t *testing.T) {
	fresh := record(fixed, 58, 10080)
	for _, bad := range []string{strings.Replace(fresh, `"token_count"`, `"message"`, 1), strings.Replace(fresh, `"event_msg"`, `"response_item"`, 1), strings.Replace(fresh, `"used_percent":58`, `"used_percent":101`, 1), strings.Replace(fresh, `"used_percent":58`, `"used_percent":null`, 1), strings.Replace(fresh, `"window_minutes":10080`, `"window_minutes":60`, 1), strings.Replace(fresh, `"resets_at":`, `"resets_at":-`, 1)} {
		if g := parse([]byte(bad), fixed); !g.At.IsZero() {
			t.Error("accepted malformed or unrelated usage record")
		}
	}
	both := strings.Replace(fresh, `"secondary":null`, `"secondary":{"window_minutes":300,"used_percent":0,"resets_at":1796760800}`, 1)
	g := parse([]byte(both), fixed)
	if g.Week == nil || g.Five == nil || g.Week.Used != 58 || g.Five.Used != 0 {
		t.Fatal("zero or second window lost")
	}
}
func TestWindowStatesAndDateRollover(t *testing.T) {
	s, d := testSource(t, nil)
	at := fixed.Add(-10 * time.Minute)
	put(t, filepath.Join(d, "rollout-midnight.jsonl"), header("openai")+record(at, 26, 10080))
	g := quota(s)
	for _, tc := range []struct {
		now  time.Time
		want string
	}{{at.Add(-time.Second), "unknown"}, {at.Add(20 * time.Minute), "current"}, {at.Add(20*time.Minute + time.Second), "last-known"}, {g.Week.ResetsAt, "expired"}} {
		if got := g.WindowState(g.Week, tc.now); got != tc.want {
			t.Errorf("%v got %s want %s", tc.now, got, tc.want)
		}
	}
	tomorrow := fixed.AddDate(0, 0, 1)
	s.now = func() time.Time { return tomorrow }
	if latest := quota(s); !latest.At.Equal(at) {
		t.Fatal("midnight lost recent session report")
	}
	s.now = func() time.Time { return fixed.AddDate(0, 0, 10) }
	if latest := quota(s); !latest.At.IsZero() {
		t.Fatal("old directory remained in hot set")
	}
}

func TestScanBudgetPaginatesWithoutPromotingAHiddenNewerReport(t *testing.T) {
	s, d := testSource(t, nil)
	for i := range folderBatch + 2 {
		name := fmt.Sprintf("rollout-%03d.jsonl", i)
		put(t, filepath.Join(d, name), header("openai")+record(fixed.Add(-2*time.Minute), float64(i%100), 10080))
	}
	first := quota(s)
	if len(s.files) > fileLimit || len(s.dirs) == 0 || first.Status != "partial" {
		t.Fatal("busy directory was unbounded or treated as a complete observation")
	}
	counted := 0
	for _, c := range s.files {
		if !c.scanned.IsZero() {
			counted++
		}
	}
	if counted > readsPerPoll {
		t.Fatal("read more than the changed-file limit")
	}
	_ = quota(s)
	if len(s.dirs) != 0 || len(s.files) > fileLimit {
		t.Fatal("paged directory never finished")
	}
}

func TestRepeatedPollKeepsOnlyImmutableReportedNumbers(t *testing.T) {
	s, d := testSource(t, nil)
	p := filepath.Join(d, "rollout-numeric.jsonl")
	put(t, p, header("openai")+record(fixed, 0, 10080))
	v := quota(s)
	if v.Week == nil || v.Week.Used != 0 {
		t.Fatal("missing a genuine reported zero")
	}
	old := v.Week
	appendTo(t, p, record(fixed, 55, 10080))
	j := quota(s)
	if old.Used != 0 || j.Week == nil || j.Week.Used != 55 {
		t.Fatal("new sample mutated an already displayed frame")
	}
}

func TestDelayedProviderHeaderAndOversizedContinuation(t *testing.T) {
	s, d := testSource(t, nil)
	p := filepath.Join(d, "rollout-partial-header.jsonl")
	h := header("openai")
	put(t, p, h[:8])
	_ = quota(s)
	appendTo(t, p, h[8:]+record(fixed.Add(-time.Minute), 1, 10080))
	if v := quota(s); v.Week == nil || v.Week.Used != 1 {
		t.Fatal("incomplete provider header was never retried")
	}
	appendTo(t, p, strings.Repeat("x", 2*tailBytes))
	_ = quota(s)
	// This syntactically valid suffix belongs to the existing oversized line.
	appendTo(t, p, record(fixed, 98, 10080))
	if v := quota(s); v.Week == nil || v.Week.Used != 1 {
		t.Fatal("mid-line suffix was accepted as a quota record")
	}
	appendTo(t, p, record(fixed, 10, 10080))
	if v := quota(s); v.Week == nil || v.Week.Used != 10 {
		t.Fatal("missed the first complete subsequent record")
	}
}
