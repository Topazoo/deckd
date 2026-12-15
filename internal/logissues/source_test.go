package logissues

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var anchor = time.Date(2026, 12, 8, 15, 0, 0, 0, time.Local)

func write(t *testing.T, path, value string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.WriteString(value); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
}

func line(at time.Time, kind, session, label, word string, ok bool) string {
	b, _ := json.Marshal(map[string]any{"at": at, "phase": "end", "kind": kind, "session": session, "label": label, "word": word, "ok": ok, "out": "private-DATA", "cmd": []string{"private-COMMAND"}})
	return string(b) + "\n"
}
func op(at time.Time, msg string) string {
	return at.Format("2006-01-02 15:04:05.000") + " " + msg + "\n"
}

func TestActionReceiptsRecoverAndKeepOnlySafeQuestions(t *testing.T) {
	s := New(filepath.Join(t.TempDir(), "receipts.jsonl"))
	r, d := s.files[0].path, s.files[1].path
	write(t, d, "")
	s.Poll(anchor)
	if _, ok := s.Add(map[string]any{})["actionIssueCount"]; ok {
		t.Fatal("missing file was treated as a confirmed zero")
	}
	write(t, r, line(anchor.Add(-window), "open", "other", "expired", "NO TAB", false))
	write(t, r, strings.Replace(line(anchor, "tab", "", "private-label", "NO TAB", false), `"phase":"end"`, `"phase":"start"`, 1))
	write(t, r, strings.Replace(line(anchor, "tab", "", "private-label", "NO TAB", false), `"phase":"end"`, `"dryRun":true,"phase":"end"`, 1))
	write(t, r, line(anchor, "tab", "private-S", "private-L", "NO TAB", false))
	write(t, r, line(anchor.Add(time.Second), "tab", "private-S", "private-L", "NO TAB", false))
	write(t, r, line(anchor.Add(2*time.Second), "weird private-K", "private-S", "the other one", "contains private-R", false))
	s.Poll(anchor.Add(3 * time.Second))
	ext := s.Add(map[string]any{})
	v := ext["actionIssues"].(Snapshot)
	if ext["actionIssueCount"] != 2 || ext["actionIssueLatest"] != "FAILED" || v.Rows[0].Action != "Action" || ext["actionIssueLatestID"] == "" {
		t.Fatalf("%+v", ext)
	}
	b, _ := json.Marshal(v)
	if strings.Contains(string(b), "private-") {
		t.Fatalf("private data published")
	}
	if s.Poll(anchor.Add(4 * time.Second)) {
		t.Fatal("unchanged summary triggered a repaint")
	}
	firstID := v.Rows[1].ID
	lastTransition := v.EventID
	write(t, r, line(anchor.Add(5*time.Second), "weird private-K", "private-S", "the other one", "DONE", true))
	write(t, r, line(anchor.Add(6*time.Second), "tab", "private-S", "private-L", "NO TAB", false))
	s.Poll(anchor.Add(7 * time.Second))
	ext = s.Add(map[string]any{})
	if ext["actionIssueCount"] != 1 || ext["actionIssueLatestID"] != lastTransition {
		t.Fatal("duplicate log messages started a new episode", ext)
	}
	if ext["actionIssues"].(Snapshot).Rows[0].Path != r {
		t.Fatal("wrong source")
	}
	write(t, r, line(anchor.Add(8*time.Second), "tab", "private-S", "private-L", "OPENED", true))
	s.Poll(anchor.Add(9 * time.Second))
	if c := s.Add(map[string]any{})["actionIssueCount"]; c != 0 {
		t.Fatal("successful retry retained", c)
	}
	write(t, r, line(anchor.Add(10*time.Second), "tab", "private-S", "private-L", "NO TAB", false))
	s.Poll(anchor.Add(11 * time.Second))
	if id := s.Add(map[string]any{})["actionIssueLatestID"]; id == firstID {
		t.Fatal("new episode reused previous signal")
	}
	s.Poll(anchor.Add(window + 10*time.Second))
	if c := s.Add(map[string]any{})["actionIssueCount"]; c != 0 {
		t.Fatal("time window did not expire", c)
	}
}

func TestRecoveryNeedsAPreviouslyVisibleMatchingFailure(t *testing.T) {
	s := New(filepath.Join(t.TempDir(), "receipts.jsonl"))
	r, d := s.files[0].path, s.files[1].path
	write(t, d, "")
	failed := line(anchor, "tab", "s", "demo", "NO TAB", false)
	success := line(anchor.Add(time.Second), "tab", "s", "demo", "OPENED", true)
	write(t, r, failed+success)
	s.Poll(anchor.Add(2 * time.Second))
	token := func() string { return s.Add(nil)["actionIssueRecoveryID"].(string) }
	if token() != "" {
		t.Fatal("startup replay emitted a recovery")
	}
	write(t, r, failed)
	s.Poll(anchor.Add(3 * time.Second))
	write(t, r, line(anchor.Add(4*time.Second), "tab", "other", "demo", "OPENED", true))
	s.Poll(anchor.Add(5 * time.Second))
	if token() != "" {
		t.Fatal("unrelated success marked this failure resolved")
	}
	write(t, r, success)
	s.Poll(anchor.Add(6 * time.Second))
	recovered := token()
	if recovered == "" {
		t.Fatal("matching successful retry emitted no recovery")
	}
	s.Poll(anchor.Add(7 * time.Second))
	if token() != recovered {
		t.Fatal("recovery signal was replayed")
	}
	write(t, r, failed)
	s.Poll(anchor.Add(8 * time.Second))
	s.Poll(anchor.Add(window))
	if token() != recovered {
		t.Fatal("expiry emitted a recovery")
	}
	if err := os.Remove(r); err != nil {
		t.Fatal(err)
	}
	s.Poll(anchor.Add(window + time.Second))
	if token() != recovered {
		t.Fatal("lost file emitted a recovery")
	}
}

func TestLoggedApprovalSuccessOnlyClearsItsOwnPR(t *testing.T) {
	s := New(filepath.Join(t.TempDir(), "receipts.jsonl"))
	r, d := s.files[0].path, s.files[1].path
	write(t, d, "")
	receipt := func(target string, ok bool) string {
		raw := line(anchor, "autoApprove", "", "auto-approve", "FAILED", ok)
		return strings.Replace(raw, `"phase":`, `"target":"`+target+`","phase":`, 1)
	}
	write(t, r, receipt("project/one#6", false)+receipt("project/two#7", true))
	s.Poll(anchor)
	if n := s.Add(nil)["actionIssueCount"]; n != 1 {
		t.Fatal(n)
	}
	write(t, r, receipt("project/one#6", true))
	s.Poll(anchor)
	if n := s.Add(nil)["actionIssueCount"]; n != 0 {
		t.Fatal(n)
	}
}
func TestRuntimeMessagesAndRecovery(t *testing.T) {
	s := New(filepath.Join(t.TempDir(), "receipts.jsonl"))
	r, d := s.files[0].path, s.files[1].path
	write(t, r, "")
	write(t, d, op(anchor, "start, pid 1")+op(anchor, "overflow title: secret")+op(anchor, "discard: draw key 5: secret")+op(anchor, "draw key wrong: secret"))
	write(t, d, op(anchor, "draw key 7: secret")+op(anchor.Add(time.Second), "draw key 9: secret")+op(anchor, "sso check: could not tell: secret"))
	write(t, d, op(anchor, "sso check: signed in; token now ends secret"))
	write(t, d, op(anchor.Add(-time.Hour), "save memory: secret")+op(anchor, "send key 1: secret"))
	s.Poll(anchor.Add(2 * time.Second))
	ext := s.Add(map[string]any{})
	if ext["actionIssueCount"] != 2 || ext["actionIssueLatest"] != "DRAW FAILED" {
		t.Fatal(ext)
	}
	for _, row := range ext["actionIssues"].(Snapshot).Rows {
		if row.Path != d {
			t.Fatal("wrong runtime log")
		}
	}
	s.Poll(anchor.Add(window + time.Second))
	if c := s.Add(map[string]any{})["actionIssueCount"]; c != 0 {
		t.Fatalf("old runtime errors shown %v", c)
	}
}

func TestBoundedTailRotationPartialLineAndUnavailable(t *testing.T) {
	dir := t.TempDir()
	s := New(filepath.Join(dir, "receipts.jsonl"))
	r, d := s.files[0].path, s.files[1].path
	write(t, d, "")
	a := line(anchor, "call", "", "a", "NO CALL", false)
	write(t, r, strings.Repeat("x", readLimit+100)+"\n"+a[:10])
	s.Poll(anchor)
	ext := s.Add(map[string]any{})
	if _, ok := ext["actionIssueCount"]; ok {
		t.Fatalf("partial zero: %+v", ext)
	}
	write(t, r, a[10:])
	s.Poll(anchor)
	ext = s.Add(map[string]any{})
	if ext["actionIssueCount"] != 1 || ext["actionIssues"].(Snapshot).Status != "PARTIAL" {
		t.Fatal("lost split line or completeness", ext)
	}
	if err := os.Rename(r, r+".old"); err != nil {
		t.Fatal(err)
	}
	write(t, r, line(anchor, "file", "", "b", "GONE", false))
	s.Poll(anchor)
	ext = s.Add(map[string]any{})
	if ext["actionIssueCount"] != 1 || ext["actionIssueLatest"] != "FILE GONE" || ext["actionIssues"].(Snapshot).Status != "" {
		t.Fatal("old receipt survived rotation", ext)
	}
	if err := os.WriteFile(r, []byte(line(anchor, "url", "", "longer target than before", "BAD LINK", false)), 0600); err != nil {
		t.Fatal(err)
	}
	s.Poll(anchor)
	if s.Add(map[string]any{})["actionIssueLatest"] != "BAD LINK" {
		t.Fatal("same inode rewrite not noticed")
	}
	if err := os.Remove(r); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(r, 0700); err != nil {
		t.Fatal(err)
	}
	s.Poll(anchor)
	ext = s.Add(map[string]any{})
	if _, ok := ext["actionIssueCount"]; ok || ext["actionIssues"].(Snapshot).Files[0].Status != "UNAVAILABLE" {
		t.Fatal(ext)
	}
}

func TestBridgeRecoveryMatchesTheListeningPortAndPersistsWhileBusy(t *testing.T) {
	s := New(filepath.Join(t.TempDir(), "receipts.jsonl"))
	r, d := s.files[0].path, s.files[1].path
	write(t, r, "")
	write(t, d, op(anchor, BridgePortBusy))
	s.Poll(anchor)
	bridgeID := s.Add(nil)["actionIssueRowID"].(string)
	now := anchor.Add(window + time.Minute)
	s.Poll(now)
	if a := s.Add(nil); a["actionIssueCount"] != 1 || a["actionIssueRowID"] != bridgeID {
		t.Fatal("ongoing outage expired", a)
	}
	write(t, d, op(now, "watch: denied"))
	write(t, r, line(now, "tab", "fixture", "tab", "NO TAB", false))
	s.Poll(now)
	write(t, d, op(anchor.Add(-time.Minute), BridgeListening))
	s.Poll(now)
	if n := s.Add(nil)["actionIssueCount"]; n != 3 {
		t.Fatal("older listening event cleared an active outage", n)
	}
	write(t, d, op(now.Add(time.Second), BridgeListening))
	s.Poll(now.Add(time.Second))
	ext := s.Add(nil)
	if ext["actionIssueCount"] != 2 || ext["actionIssueRecoveryRowID"] != bridgeID {
		t.Fatal("listening did not clear exactly the bridge", ext)
	}
	for _, row := range ext["actionIssues"].(Snapshot).Rows {
		if row.Reason == bridgeReason {
			t.Fatal(row)
		}
	}
	recovered := ext["actionIssueRecoveryID"]
	write(t, d, op(now.Add(2*time.Second), BridgeListening))
	s.Poll(now.Add(2 * time.Second))
	if s.Add(nil)["actionIssueRecoveryID"] != recovered {
		t.Fatal("an already healthy listener emitted a recovery")
	}
	write(t, r, line(now.Add(3*time.Second), "tab", "fixture", "tab", "OK", true))
	s.Poll(now.Add(3 * time.Second))
	if a := s.Add(nil); a["actionIssueCount"] != 1 || a["actionIssueRecoveryID"] == recovered {
		t.Fatal("new matching receipt recovery lost", a)
	}
}

func TestStartupListeningResolvesPreviousBridgeVersion(t *testing.T) {
	s := New(filepath.Join(t.TempDir(), "receipts.jsonl"))
	write(t, s.files[0].path, "")
	d := s.files[1].path
	write(t, d, op(anchor, "calls bridge: listen tcp 127.0.0.1:47391: bind: address already in use"))
	write(t, d, op(anchor.Add(time.Second), BridgeListening))
	s.Poll(anchor.Add(time.Second))
	ext := s.Add(nil)
	if ext["actionIssueCount"] != 0 || ext["actionIssueRecoveryID"] != "" {
		t.Fatal("healthy startup counted an outage or fabricated a visible recovery", ext)
	}
}
