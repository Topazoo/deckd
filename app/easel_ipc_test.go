package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/easel"
)

// macOS's sockaddr_un holds at most 104 bytes. A normal t.TempDir path can
// exceed it before we append a socket name. Never use the plugin's state dir.
func privateTestEasel(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "deck-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "e.sock")
}

// Wait for listen and chmod to finish without generating a probe request.
func testEaselServer(t *testing.T, handle func(easel.Request) easel.Response) (string, func()) {
	t.Helper()
	path := privateTestEasel(t)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	var serveErr error
	go func() {
		defer close(done)
		serveErr = serveEasel(ctx, path, handle)
	}()
	stop := func() {
		cancel()
		select {
		case <-done:
			if serveErr != nil {
				t.Error(serveErr)
			}
		case <-time.After(3 * time.Second):
			t.Error("easel did not release listener")
		}
	}
	t.Cleanup(stop)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSocket != 0 && info.Mode().Perm() == 0600 {
			return path, stop
		}
		select {
		case <-done:
			t.Fatalf("easel exited before accepting requests: %v", serveErr)
		case <-time.After(2 * time.Millisecond):
		}
	}
	t.Fatal("private socket was not ready")
	return "", nil
}

func TestEaselPrivateSocket(t *testing.T) {
	path := privateTestEasel(t)
	refuse := func() {
		t.Helper()
		if l, err := listenEasel(path); err == nil {
			l.Close()
			t.Fatal("unexpected listener")
		}
	}
	dir := filepath.Dir(path)
	if err := os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	}
	refuse()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("existing file"), 0600); err != nil {
		t.Fatal(err)
	}
	refuse()
	if b, err := os.ReadFile(path); err != nil || string(b) != "existing file" {
		t.Fatal("ordinary file was changed")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	stale, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	stale.SetUnlinkOnClose(false)
	if err := stale.Close(); err != nil {
		t.Fatal(err)
	}
	listener, err := listenEasel(path)
	if err != nil {
		t.Fatal("stale socket blocked restart", err)
	}
	defer listener.Close()
	refuse()
	if info, err := os.Lstat(path); err != nil || info.Mode()&os.ModeSocket == 0 || info.Mode().Perm() != 0600 {
		t.Fatal("live listener replaced or wrong permissions")
	}
}

func TestEaselIPCRequestAndShutdown(t *testing.T) {
	incoming := make(chan easel.Request, 4)
	want := easel.Response{OK: true, Ready: true, Connected: true, Visible: true, Revision: 5, Cursor: 7, Selection: []string{"service", "queue"}}
	path, stop := testEaselServer(t, func(q easel.Request) easel.Response { incoming <- q; return want })
	req := easel.Request{Op: "draw", Source: "Claude", Board: &easel.Board{ID: "demo", Title: "Service", Kind: "plan", Nodes: []easel.Node{{ID: "api", Label: "API"}}}}
	if got := easelClient(path, req); !reflect.DeepEqual(got, want) {
		t.Fatal("reply", got)
	}
	if q := <-incoming; !reflect.DeepEqual(q, req) {
		t.Fatal("request changed in transit", q)
	}
	if got := sendOne(path, easel.Request{Op: "draw", ID: strings.Repeat("a", easel.MaxMessage)}); got.OK || got.Error == "" {
		t.Fatal("oversized outbound request accepted")
	}
	for _, raw := range []string{
		"{not JSON}\n",
		"{\"op\":\"status\",\"extra\":true}\n",
		"{\"op\":\"status\"} {}\n",
		strings.Repeat(" ", easel.MaxMessage) + "{}\n",
	} {
		conn, err := net.DialTimeout("unix", path, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		conn.SetDeadline(time.Now().Add(3 * time.Second))
		_, err = conn.Write([]byte(raw))
		if err != nil {
			conn.Close()
			t.Fatal(err)
		}
		var got easel.Response
		err = json.NewDecoder(conn).Decode(&got)
		conn.Close()
		if err != nil || got.OK || got.Error != "invalid easel message" {
			t.Fatal("bad input response", err, got)
		}
	}
	if len(incoming) != 0 {
		t.Fatal("malformed input reached plugin")
	}
	stop()
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("socket still present after shutdown", err)
	}
	if r := sendOne(path, easel.Request{Op: "status", Source: "Claude"}); !r.OK || r.Ready || r.Connected || r.Reason == "" {
		t.Fatal("unavailable state", r)
	}
	if r := sendOne(path, req); r.OK || r.Error == "" {
		t.Fatal("draw looked successful without a plugin", r)
	}
}

func TestEaselFollowSelection(t *testing.T) {
	var calls atomic.Int32
	var bad atomic.Bool
	path, _ := testEaselServer(t, func(q easel.Request) easel.Response {
		if q.Op != "status" || q.ID != "demo" || q.Source != "ChatGPT" {
			bad.Store(true)
		}
		r := easel.Response{OK: true, Ready: true, Connected: true, Visible: true, Cursor: 12}
		if calls.Add(1) > 1 {
			r.Cursor++
			r.Selection = []string{"api", "jobs"}
		}
		return r
	})
	for _, q := range []easel.Request{
		{Op: "follow", ID: "bad/id"}, {Op: "follow", ID: "demo", Seconds: 16},
		{Op: "follow", ID: "demo", Seconds: -1}, {Op: "follow", ID: "demo", After: -1},
	} {
		if r := easelClient(path, q); r.OK || r.Error == "" {
			t.Fatal("invalid subscription accepted", q)
		}
	}
	if calls.Load() != 0 {
		t.Fatal("invalid follow reached plugin")
	}
	q := easel.Request{Op: "follow", Source: "ChatGPT", ID: "demo", After: 12}
	r := easelClient(path, q)
	if !r.OK || !r.Changed || r.Cursor != 13 || !reflect.DeepEqual(r.Selection, []string{"api", "jobs"}) || calls.Load() != 2 || bad.Load() {
		t.Fatalf("selection was lost or follow escaped its scope: %+v", r)
	}
}

func TestEaselFollowBounded(t *testing.T) {
	var visible atomic.Bool
	visible.Store(true)
	var calls atomic.Int32
	path, stop := testEaselServer(t, func(q easel.Request) easel.Response {
		calls.Add(1)
		return easel.Response{OK: true, Connected: true, Ready: true, Visible: visible.Load(), Cursor: 8}
	})
	q := easel.Request{Op: "follow", Source: "Claude", ID: "demo", After: 8, Seconds: 1}
	start := time.Now()
	r := easelClient(path, q)
	elapsed := time.Since(start)
	if !r.OK || r.Changed || elapsed < 850*time.Millisecond || elapsed > 1800*time.Millisecond || calls.Load() > 10 {
		t.Fatalf("timeout %v, %d polls, result %+v", elapsed, calls.Load(), r)
	}
	visible.Store(false)
	calls.Store(0)
	q.Seconds = 15
	if r := easelClient(path, q); r.Changed || r.Visible || calls.Load() != 1 {
		t.Fatal("continued following an inactive board", r)
	}
	stop()
	if r := easelClient(path, q); r.Ready || r.Connected || r.Changed {
		t.Fatal("missing deck reported a selection", r)
	}
}

func TestEaselHintPrivacy(t *testing.T) {
	const input = `{"session_id":"unique-session-for-test","hook_event_name":"UserPromptSubmit","prompt":"private-prompt-for-test","cwd":"private-path-for-test"}`
	seen := make(chan easel.Request, 8)
	path, _ := testEaselServer(t, func(q easel.Request) easel.Response {
		seen <- q
		return easel.Response{OK: true, Connected: true, Ready: true, Visible: true, Mode: "manual", Revision: 13, Selection: []string{"private-branch"}, Reason: "private-reason"}
	})
	run := func(source string) string {
		t.Helper()
		var out bytes.Buffer
		easelHint(path, source, strings.NewReader(input), &out)
		var envelope struct {
			HookSpecificOutput struct{ HookEventName, AdditionalContext string }
		}
		if err := json.Unmarshal(out.Bytes(), &envelope); err != nil {
			t.Fatal("missing hook context", err)
		}
		h := envelope.HookSpecificOutput
		q := <-seen
		if !regexp.MustCompile(`^chat-[0-9a-f]{12}$`).MatchString(q.ID) || !reflect.DeepEqual(q, easel.Request{Op: "status", Source: source, ID: q.ID}) {
			t.Fatal("plugin received more than the anonymous status request")
		}
		if h.HookEventName != "UserPromptSubmit" || strings.Contains(out.String(), "private-") || strings.Contains(out.String(), "unique-session-for-test") {
			t.Fatal("prompt, path, response, or session text escaped")
		}
		if strings.Contains(h.AdditionalContext, "mcp__deck_easel__deck_draw") != (source == "Claude") {
			t.Fatal("use the deferred tool name only on Claude")
		}
		for _, s := range []string{q.ID, "deck_draw", "deck_patch", "deck_status", "13", "Manual", "kind=plan", "ordered steps", "current step", "milestones", "flow", "purpose"} {
			if !strings.Contains(h.AdditionalContext, s) {
				t.Fatal("missing guidance", s)
			}
		}
		return q.ID
	}
	claude := run("Claude")
	if run("Claude") != claude || run("ChatGPT") == claude {
		t.Fatal("session tag is unstable or shared across providers")
	}
	for _, in := range []string{"bad JSON", `{"hook_event_name":"Stop"}`, `{}`} {
		var out bytes.Buffer
		easelHint(path, "Claude", strings.NewReader(in), &out)
		if out.Len() != 0 {
			t.Fatal("irrelevant hook emitted text")
		}
	}
	var out bytes.Buffer
	easelHint(path, "unknown", strings.NewReader(input), &out)
	if out.Len() != 0 || len(seen) != 0 {
		t.Fatal("unrecognized hook contacted the deck")
	}
}

func TestEaselHintCallPriority(t *testing.T) {
	path, _ := testEaselServer(t, func(q easel.Request) easel.Response {
		return easel.Response{OK: true, Connected: true, Ready: true, Mode: "auto", Reason: easel.MeetingPriority}
	})
	for _, source := range []string{"Claude", "ChatGPT"} {
		var out bytes.Buffer
		easelHint(path, source, strings.NewReader(`{"hook_event_name":"UserPromptSubmit","session_id":"call-test"}`), &out)
		for _, part := range []string{"Call controls have priority", "library only", "deck_draw", "deck_patch"} {
			if !strings.Contains(out.String(), part) {
				t.Errorf("%s did not get %q", source, part)
			}
		}
	}
}

func TestEaselHintSilentAndBounded(t *testing.T) {
	const input = `{"hook_event_name":"UserPromptSubmit","prompt":"private"}`
	silent := func(path string) {
		t.Helper()
		var out bytes.Buffer
		start := time.Now()
		easelHint(path, "Claude", strings.NewReader(input), &out)
		if elapsed := time.Since(start); elapsed > 850*time.Millisecond || out.Len() != 0 {
			t.Fatalf("unexpected hook output or slow return after %v", elapsed)
		}
	}
	silent(privateTestEasel(t))
	for _, r := range []easel.Response{{OK: true, Mode: "auto"}, {OK: true, Connected: true, Mode: "off"}, {OK: true, Connected: true, Reason: "locked"}, {Error: "unavailable"}} {
		path, stop := testEaselServer(t, func(easel.Request) easel.Response { return r })
		silent(path)
		stop()
	}
	release := make(chan struct{})
	defer close(release)
	entered := make(chan struct{})
	path, _ := testEaselServer(t, func(easel.Request) easel.Response {
		close(entered)
		<-release
		return easel.Response{OK: true, Ready: true, Connected: true}
	})
	silent(path)
	select {
	case <-entered:
	default:
		t.Fatal("timeout test missed responder")
	}
}

// The wait budget must include the last socket read, even when the plugin
// stops replying. A one-second follow cannot incur a fresh two-second timeout.
func TestEaselFollowSlowPeer(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	var calls atomic.Int32
	path, _ := testEaselServer(t, func(easel.Request) easel.Response {
		if calls.Add(1) > 1 {
			<-release
		}
		return easel.Response{OK: true, Connected: true, Ready: true, Visible: true, Cursor: 7}
	})
	start := time.Now()
	r := easelClient(path, easel.Request{Op: "follow", Source: "Codex", ID: "demo", After: 7, Seconds: 1})
	if elapsed := time.Since(start); elapsed > 1700*time.Millisecond || r.Changed || calls.Load() < 2 {
		t.Fatalf("slow responder escaped the requested time budget or invented a change: %v, %d polls, %+v", elapsed, calls.Load(), r)
	}
}
