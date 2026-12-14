package codexrecent

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const table = `CREATE TABLE threads(id TEXT PRIMARY KEY, source TEXT DEFAULT 'vscode',
 thread_source TEXT DEFAULT 'user', archived INTEGER DEFAULT 0, attached_thread_parent_id TEXT,
 recency_at_ms INTEGER, updated_at_ms INTEGER, cwd TEXT DEFAULT '/fictional/Atlas', name TEXT DEFAULT 'Atlas docs');`

func sql(t *testing.T, path, script string) {
	t.Helper()
	if _, err := os.Stat("/usr/bin/sqlite3"); err != nil {
		t.Skip("macOS sqlite3 not installed")
	}
	cmd := exec.Command("/usr/bin/sqlite3", "-init", "/dev/null", path)
	cmd.Stdin = strings.NewReader(script)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture sqlite: %s: %v", out, err)
	}
}
func testID(i int) string { return fmt.Sprintf("00000000-0000-4000-a000-%012d", i) }
func observed(s *Source) Snapshot {
	ext := map[string]any{}
	s.Add(ext)
	return ext[ExtKey].(Snapshot)
}

func TestReadOnlySourceFiltersBeforeSixAndRechecksExactThread(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CODEX_HOME", dir)
	path := filepath.Join(dir, "state_5.sqlite")
	var script strings.Builder
	script.WriteString(table)
	now := time.Now().Add(-time.Minute).UnixMilli()
	for i := range 14 {
		fmt.Fprintf(&script, "INSERT INTO threads (id,recency_at_ms) VALUES ('%s',%d);\n", testID(i), now+int64(i))
	}
	for i, check := range []string{"archived=1", "source='cli'", "thread_source='subagent'", "attached_thread_parent_id='parent'", "recency_at_ms=9999999999999", "id='not-an-id'"} {
		fmt.Fprintf(&script, "UPDATE threads SET %s WHERE id='%s';\n", check, testID(13-i))
	}
	fmt.Fprintf(&script, "UPDATE threads SET recency_at_ms=NULL,updated_at_ms=%d,name='http://no.example/secret',cwd='/never/export/Atlas' WHERE id='%s';", now+10, testID(7))
	sql(t, path, script.String())
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s := New(nil)
	s.Poll(t.Context())
	v := observed(s)
	if v.Status != "Ready" {
		_, err := s.query(t.Context(), "", time.Now())
		t.Fatalf("synthetic catalog query failed: %v", err)
	}
	if !v.Current(time.Now()) || v.Current(v.At.Add(91*time.Second)) || v.Current(v.At.Add(-time.Minute)) || len(v.Rows) != 6 || v.Rows[0].ID != testID(7) || v.Rows[0].Name != "Atlas" || v.Rows[0].Project != "Atlas" || v.Rows[0].At.UnixMilli() != now+10 || v.Rows[1].Name != "Atlas docs" || v.Rows[5].ID != testID(2) {
		t.Fatalf("wrong metadata/scope: %+v", v)
	}
	v.Rows[0].Name = "caller changed"
	if observed(s).Rows[0].Name != "Atlas" {
		t.Fatal("source rows leaked mutable slice")
	}
	if ok, err := s.Eligible(t.Context(), testID(0)); err != nil || !ok {
		t.Fatal("older still-open thread refused", err)
	}
	for _, id := range []string{testID(13), testID(12), testID(11), testID(10), testID(9), testID(8), "bad' OR 1=1 --"} {
		if ok, err := s.Eligible(t.Context(), id); err != nil || ok {
			t.Fatal("ineligible thread", id, err)
		}
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("poll or validation wrote to SQLite")
	}
	sql(t, path, fmt.Sprintf("UPDATE threads SET archived=1 WHERE id='%s';", testID(7)))
	if ok, err := s.Eligible(t.Context(), testID(7)); err != nil || ok {
		t.Fatal("a thread archived after rendering still opened", err)
	}
	if err := os.Rename(path, path+".moved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(path+".moved", path); err != nil {
		t.Fatal(err)
	}
	s.Poll(t.Context())
	if v := observed(s); v.Status != "Unavailable" || v.Current(time.Now()) {
		t.Fatal("substituted symlink treated as a verified empty source")
	}
}
func TestDisabledUnknownEmptyAndPrivateLabels(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CODEX_HOME", dir)
	s := New(nil)
	s.Poll(t.Context())
	if v := observed(s); v.Status != "Unavailable" {
		t.Fatal("missing source reported a zero")
	}
	path := filepath.Join(dir, "state_5.sqlite")
	sql(t, path, table)
	s.Poll(t.Context())
	if v := observed(s); v.Status != "Ready" || len(v.Rows) != 0 {
		t.Fatal("known empty source was unavailable")
	}
	if _, err := os.Stat(path + "-journal"); !os.IsNotExist(err) {
		t.Fatal("reader created a database journal")
	}
	off := false
	s = New(&off)
	s.Poll(t.Context())
	if v := observed(s); v.Status != "Disabled" || v.Current(time.Now()) {
		t.Fatal("opt-out ignored")
	}
	sql(t, path, fmt.Sprintf("INSERT INTO threads(id,recency_at_ms) VALUES('%s',1);", testID(1)))
	if ok, err := s.Eligible(t.Context(), testID(1)); ok || err != nil {
		t.Fatal("opted out identity was accepted", err)
	}
	for _, label := range []string{"https://private.invalid/abc", "token hidden", "A\nB", "read my mailbox now", "Open all my project files", "a-custom-unrecognized-value", "ghp_123456", "..."} {
		if got := friendlyName(label, "Atlas"); got != "Atlas" {
			t.Fatal("unsafe display label on key", got)
		}
	}
	for _, label := range []string{"target@host", "github_pat_fake", "private/path", "f179a5864c7b409fa19cf46f6ba36ac9"} {
		if got := projectLabel(label); got != "Codex" {
			t.Fatal("unsafe working folder on key", got)
		}
	}
}
