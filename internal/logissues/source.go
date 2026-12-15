// Package logissues follows deckd's local action receipts and exposes only a safe summary to the keys.
package logissues

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

const window = 30 * time.Minute
const ssoReadReason = "CHECK FAILED"
const readLimit = 256 << 10

// The bridge emits these process lifecycle events only after a real bind result.
const BridgePortBusy = "calls bridge: address in use; retrying"
const BridgeListening = "calls bridge: listening"
const bridgeReason = "BRIDGE DOWN"

var bridgeGroup = sha256.Sum256([]byte(bridgeReason))

type Issue struct {
	Action  string
	Reason  string
	At      time.Time
	Path    string
	ID      string
	visible bool
	active  bool // a verified ongoing outage, retained until its matching listening event
}

type Snapshot struct {
	RecoveryID string
	EventID    string
	Rows       []Issue
	Status     string
	Files      []File
}

type File struct{ Path, Label, Status string }

type Source struct {
	files     []*reader
	mu        sync.RWMutex
	published Snapshot
}
type reader struct {
	path, label  string
	file         os.FileInfo
	offset       int64
	mark         []byte
	partialUntil time.Time
	recoveryID   string
	recoveryAt   time.Time
	groups       map[[32]byte]Issue
}

func New(receiptsPath string) *Source {
	r := &reader{path: receiptsPath, label: "Receipts", groups: map[[32]byte]Issue{}}
	d := &reader{path: filepath.Join(filepath.Dir(receiptsPath), "deckd.log"), label: "Deckd log", groups: map[[32]byte]Issue{}}
	return &Source{files: []*reader{r, d}, published: Snapshot{Status: "READING"}}
}

// Add copies the last published summary into a new layout input. Disk IO is confined to Poll.
func (s *Source) Add(ext map[string]any) map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v := s.published
	if ext == nil {
		ext = map[string]any{}
	}
	ext["actionIssues"] = v
	ext["actionIssueStatus"] = v.Status
	ext["actionIssueRecoveryID"] = v.RecoveryID
	if rowID, _, ok := strings.Cut(v.RecoveryID, "~"); ok {
		ext["actionIssueRecoveryRowID"] = rowID
	}
	if v.Status == "" || len(v.Rows) > 0 {
		ext["actionIssueCount"] = len(v.Rows)
		if len(v.Rows) > 0 {
			ext["actionIssueLatest"] = v.Rows[0].Reason
			ext["actionIssueLatestAction"] = v.Rows[0].Action
			ext["actionIssueRowID"] = v.Rows[0].ID
			ext["actionIssueLatestID"] = v.EventID
		}
	}
	return ext
}

func (s *Source) Run(ctx context.Context, kick func()) {
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		if s.Poll(time.Now()) && kick != nil {
			kick()
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// Poll is owned by a single background reader. It publishes a fresh slice only when the summary changes.
func (s *Source) Poll(now time.Time) bool {
	var next Snapshot
	var rows []Issue
	for _, f := range s.files {
		status := f.read(now)
		if status == "" && now.Before(f.partialUntil) {
			status = "PARTIAL"
		}
		next.Files = append(next.Files, File{f.path, f.label, status})
		if status != "" {
			next.Status = "PARTIAL"
		}
		for id, issue := range f.groups {
			if !issue.active && !issue.At.After(now.Add(-window)) {
				delete(f.groups, id)
				continue
			}
			if status == "" || status == "PARTIAL" {
				issue.visible = true
				f.groups[id] = issue
				rows = append(rows, issue)
			}
		}
	}
	if next.Files[0].Status == "NO FILE" && next.Files[1].Status == "NO FILE" {
		next.Status = "NO LOGS"
	}
	sort.Slice(rows, func(i, j int) bool {
		if !rows[i].At.Equal(rows[j].At) {
			return rows[i].At.After(rows[j].At)
		}
		if rows[i].Action != rows[j].Action {
			return rows[i].Action < rows[j].Action
		}
		if rows[i].Reason != rows[j].Reason {
			return rows[i].Reason < rows[j].Reason
		}
		return rows[i].ID < rows[j].ID
	})
	next.Rows = rows
	var newestRecovery time.Time
	for _, f := range s.files {
		if f.recoveryAt.After(newestRecovery) {
			newestRecovery, next.RecoveryID = f.recoveryAt, f.recoveryID
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// Removing or reordering existing groups should never replay an old glow.
	next.EventID = s.published.EventID
	previous := make(map[string]bool, len(s.published.Rows))
	for _, row := range s.published.Rows {
		previous[row.ID] = true
	}
	for _, row := range rows {
		if !previous[row.ID] {
			next.EventID = row.ID
			break
		}
	}
	if reflect.DeepEqual(next, s.published) {
		return false
	}
	s.published = next
	return true
}

func (s *reader) read(now time.Time) string {
	// The expected files are regular files created by this app. Avoid following a replacement link or blocking on a pipe.
	f, err := os.OpenFile(s.path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if errors.Is(err, os.ErrNotExist) {
		s.reset()
		return "NO FILE"
	}
	if err != nil {
		return "UNAVAILABLE"
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return "UNAVAILABLE"
	}
	if s.file != nil && (!os.SameFile(s.file, st) || st.Size() < s.offset || !s.matches(f)) {
		s.reset()
	}
	s.file = st
	if st.Size() == s.offset {
		return ""
	}
	start := max(s.offset, st.Size()-readLimit)
	// Limit work after a burst or on startup. A reading with skipped history is a lower bound.
	if start > s.offset {
		s.clearHistory()
		s.partialUntil = now.Add(window)
	}
	buf, err := io.ReadAll(io.NewSectionReader(f, start, st.Size()-start))
	if err != nil {
		return "UNAVAILABLE"
	}
	if start > s.offset {
		var previous [1]byte
		if _, err := f.ReadAt(previous[:], start-1); err != nil {
			return "UNAVAILABLE"
		}
		if previous[0] != '\n' {
			n := bytes.IndexByte(buf, '\n')
			if n < 0 {
				return "PARTIAL"
			}
			start += int64(n + 1)
			buf = buf[n+1:]
		}
	}
	last := bytes.LastIndexByte(buf, '\n')
	if last >= 0 {
		for line := range bytes.SplitSeq(buf[:last], []byte{'\n'}) {
			s.apply(line, now)
		}
		start += int64(last + 1)
	}
	s.offset = start // a last partial record stays here until its newline arrives
	n := min(s.offset, 64)
	s.mark = make([]byte, n)
	if _, err := f.ReadAt(s.mark, s.offset-n); err != nil && n > 0 {
		return "UNAVAILABLE"
	}
	return ""
}

func (s *reader) matches(f *os.File) bool {
	if len(s.mark) == 0 {
		return true
	}
	buf := make([]byte, len(s.mark))
	_, err := f.ReadAt(buf, s.offset-int64(len(buf)))
	return err == nil && bytes.Equal(buf, s.mark)
}

func (s *reader) reset() {
	s.file = nil
	s.offset = 0
	s.mark = nil
	s.partialUntil = time.Time{}
	s.clearHistory()
}

func (s *reader) clearHistory() {
	for k, row := range s.groups {
		if !row.active {
			delete(s.groups, k)
		}
	}
}

func (s *reader) resolve(key [32]byte, at, now time.Time) {
	previous, found := s.groups[key]
	if !found || at.Before(previous.At) {
		return
	}
	if previous.visible && (previous.active || previous.At.After(now.Add(-window))) && !at.Before(s.recoveryAt) {
		s.recoveryAt = at
		s.recoveryID = previous.ID + "~" + at.Format(time.RFC3339Nano)
	}
	delete(s.groups, key)
}

func (s *reader) apply(line []byte, now time.Time) {
	if s.label == "Deckd log" {
		s.operational(line, now)
		return
	}
	var r struct {
		At                                        time.Time
		Phase, Kind, Session, Label, Word, Target string
		OK                                        *bool
		DryRun                                    bool
	}
	if json.Unmarshal(line, &r) != nil || r.OK == nil || r.DryRun || r.Phase != "end" || r.Kind == "" || r.At.After(now) || !r.At.After(now.Add(-window)) {
		return
	}
	// The approval worker records a per-PR target. Ordinary completion records identify the action by kind, session and label. Keep only the digest.
	identity, _ := json.Marshal([4]string{r.Kind, r.Session, r.Label, r.Target})
	id := sha256.Sum256(identity)
	previous, found := s.groups[id]
	if found && r.At.Before(previous.At) {
		return
	}
	if *r.OK {
		s.resolve(id, r.At, now)
		return
	}
	name := actionNames[r.Kind]
	if name == "" {
		name = "Action"
	}
	reason := reasons[r.Word]
	if reason == "" {
		reason = "FAILED"
	}
	s.record(id, name, reason, r.At, now)
}

func (s *reader) record(key [32]byte, action, reason string, at, now time.Time) {
	id := s.groups[key].ID
	if id == "" {
		id = hex.EncodeToString(key[:8]) + "-" + at.Format(time.RFC3339Nano)
	}
	if _, exists := s.groups[key]; !exists && len(s.groups) >= 256 {
		var oldest [32]byte
		var first time.Time
		for group, row := range s.groups {
			if !row.active && (first.IsZero() || row.At.Before(first)) {
				oldest, first = group, row.At
			}
		}
		delete(s.groups, oldest)
		s.partialUntil = now.Add(window)
	}
	s.groups[key] = Issue{visible: s.groups[key].visible, active: s.groups[key].active, Action: action, Reason: reason, At: at, Path: s.path, ID: id}
}

// Operational logs use openLog's millisecond local timestamp. Only recognize known producer messages.
func (s *reader) operational(line []byte, now time.Time) {
	const format = "2006-01-02 15:04:05.000"
	if len(line) <= len(format)+1 || line[len(format)] != ' ' {
		return
	}
	at, err := time.ParseInLocation(format, string(line[:len(format)]), now.Location())
	if err != nil || at.After(now) {
		return
	}
	msg := string(line[len(format)+1:])
	switch msg {
	case BridgeListening:
		s.resolve(bridgeGroup, at, now)
		return
	case BridgePortBusy:
		if previous, ok := s.groups[bridgeGroup]; ok && at.Before(previous.At) {
			return
		}
		s.record(bridgeGroup, "Calls link", bridgeReason, at, now)
		issue := s.groups[bridgeGroup]
		issue.active = true
		s.groups[bridgeGroup] = issue
		return
	}
	if !at.After(now.Add(-window)) {
		return
	}
	if strings.HasPrefix(msg, "sso check: signed in;") || strings.HasPrefix(msg, "sso check: the session ended") {
		delete(s.groups, sha256.Sum256([]byte(ssoReadReason)))
		return
	}
	for _, c := range runtimeErrors {
		if !strings.HasPrefix(msg, c.prefix) {
			continue
		}
		if c.key {
			suffix := msg[len(c.prefix):]
			number, _, ok := strings.Cut(suffix, ": ")
			if !ok || number == "" || len(number) > 2 || strings.Trim(number, "0123456789") != "" {
				continue
			}
		}
		s.record(sha256.Sum256([]byte(c.reason)), c.action, c.reason, at, now)
		return
	}
}

var runtimeErrors = []struct {
	prefix, action, reason string
	key                    bool
}{
	{"draw key ", "Key image", "DRAW FAILED", true},
	{"send key ", "Deck image", "SEND FAILED", true},
	{"connect: ", "Deck link", "CONNECTION", false},
	{"hub: ", "Live sources", "HUB FAILED", false},
	{"calls bridge: ", "Calls link", bridgeReason, false},
	{"watch: ", "File watcher", "WATCH FAILED", false},
	{"sso check: could not tell: ", "AWS check", ssoReadReason, false},
	{"save memory: ", "Deck memory", "SAVE FAILED", false},
}
var actionNames = map[string]string{
	"autoApprove": "Review approval", "autoApproveStop": "Stop reviews", "tab": "Browser tab", "slack": "Slack", "call": "Call control", "callfront": "Call window", "leave": "Leave call", "file": "Open file", "copy": "Clipboard", "url": "Open link", "gate": "Run gate", "sso": "AWS login", "newchat": "New chat", "start": "Start chat", "resume": "Resume chat", "handoff": "Handoff", "awake": "Stay awake", "raise": "Terminal", "app": "Open app", "settings": "Settings", "run": "Run script", "shortcut-run": "Run shortcut", "shortcut-view": "Edit shortcut",
}
var reasons = map[string]string{
	"NO TAB": "NO TAB", "TAB CHANGED": "TAB CHANGED", "NO TERMINAL": "NO TERMINAL", "NOT ALLOWED": "NOT ALLOWED", "NO APP": "NO APP", "BAD LINK": "BAD LINK", "GONE": "FILE GONE", "NO FILE": "NO FILE", "NO GATE": "NO GATE", "GATES OFF": "GATES OFF", "NO AWS CLI": "NO AWS CLI", "SET SSO": "SET SSO", "NO FOLDER": "NO FOLDER", "NO LAUNCHER": "NO LAUNCHER", "NO CALL": "NO CALL", "NO CONTROL": "NO CONTROL", "NO CHANNEL": "NO CHANNEL", "CHECK SHORTCUT": "CHECK FLOW", "NOT LISTED": "NOT LISTED", "NO PANE": "NO PANE", "STALE": "STALE", "CI RED": "CI RED",
}
