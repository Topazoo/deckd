package auto

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/config"
)

var t0 = time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)

const (
	headA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	headB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

var cfg = config.AutoApprove{Name: "SAM", Author: "sam-dev", Owners: []string{"acme"}, Bot: "sam-dev", Marker: "acme-bot review", Hours: 5}

// fake is gh: the search answers from prs; a head read answers from heads; the activity log answers from pushes
// (default: the head, pushed ten seconds after its commit); an approval answers approved.
type fake struct {
	prs     []map[string]any
	heads   map[string]string    // "acme/api#1" -> "sha open false"
	pushes  map[string]time.Time // "acme/api#1" -> when its head was pushed
	logHead map[string]string    // "acme/api#1" -> the head the activity log names, if not the PR's
	refuse  bool                 // the approval call fails
	noLog   bool                 // the activity call fails
	ran     [][]string
	failAll bool
}

func (f *fake) run(_ context.Context, name string, args ...string) ([]byte, error) {
	f.ran = append(f.ran, append([]string{name}, args...))
	if f.failAll {
		return nil, errors.New("exit status 1: HTTP 502")
	}
	switch {
	case args[0] == "api" && args[1] == "graphql":
		b, _ := json.Marshal(map[string]any{"data": map[string]any{"viewer": map[string]any{"login": "me"}, "search": map[string]any{"nodes": lastComments(f.prs, args)}}})
		return b, nil
	case args[0] == "api" && args[1] == "-X" && args[2] == "GET" && strings.HasSuffix(args[3], "/activity"):
		if f.noLog {
			return nil, errors.New("exit status 1: HTTP 403")
		}
		repo := strings.TrimSuffix(strings.TrimPrefix(args[3], "repos/"), "/activity")
		n := strings.TrimPrefix(args[5], "ref=refs/heads/sam/")
		key := repo + "#" + n
		for _, p := range f.prs {
			if p["repository"].(map[string]any)["nameWithOwner"] == repo && strconv.Itoa(p["number"].(int)) == n {
				head := p["headRefOid"].(string)
				if h, ok := f.logHead[key]; ok {
					head = h
				}
				at := t0.Add(-time.Hour + 10*time.Second)
				if t, ok := f.pushes[key]; ok {
					at = t
				}
				b, _ := json.Marshal([]map[string]any{{"after": head, "timestamp": at.Format(time.RFC3339), "activity_type": "push"}})
				return b, nil
			}
		}
		return []byte("[]"), nil
	case args[0] == "api" && args[1] == "-X" && args[2] == "POST":
		if f.refuse {
			return []byte(`{"message":"Can not approve your own pull request"}`), errors.New("exit status 1")
		}
		var sha string
		for _, a := range args {
			if strings.HasPrefix(a, "commit_id=") {
				sha = strings.TrimPrefix(a, "commit_id=")
			}
		}
		return []byte(`{"state":"APPROVED","commit_id":"` + sha + `"}`), nil
	case args[0] == "api" && strings.HasPrefix(args[1], "repos/"):
		key := strings.Replace(strings.TrimPrefix(args[1], "repos/"), "/pulls/", "#", 1)
		return []byte(f.heads[key] + "\n"), nil
	}
	return nil, errors.New("unexpected " + strings.Join(args, " "))
}

// lastComments is prs as GitHub answers the query in args: comments(last: N) gives each PR's last N comments only.
func lastComments(prs []map[string]any, args []string) []map[string]any {
	m := regexp.MustCompile(`comments\(last: (\d+)\)`).FindStringSubmatch(strings.Join(args, " "))
	if m == nil {
		return prs
	}
	n, _ := strconv.Atoi(m[1])
	out := make([]map[string]any, 0, len(prs))
	for _, p := range prs {
		nodes := p["comments"].(map[string]any)["nodes"].([]any)
		if len(nodes) > n {
			q := map[string]any{}
			for k, v := range p {
				q[k] = v
			}
			q["comments"] = map[string]any{"nodes": nodes[len(nodes)-n:]}
			p = q
		}
		out = append(out, p)
	}
	return out
}

// The bot's newest verdict is read when many comments follow it: GitHub gives only the last N comments, and 2 of 21
// open PRs of the named author had the verdict further back than 15 (39 and 22 comments) and read WAITING (audit
// 2026-12-08).
func TestAVerdictFollowedByManyCommentsIsRead(t *testing.T) {
	p := pr("acme/api", 3, headA, "💬 Comment", time.Minute, func(p map[string]any) {
		c := p["comments"].(map[string]any)
		nodes := c["nodes"].([]any)
		for i := range 30 {
			nodes = append(nodes, map[string]any{"author": map[string]any{"login": "pat"},
				"createdAt": t0.Add(-time.Hour + time.Duration(2+i)*time.Minute).Format(time.RFC3339), "body": "a reply"})
		}
		c["nodes"] = nodes
	})
	f := &fake{prs: []map[string]any{p}}
	w, _ := newWatcher(t, f)
	w.Check(context.Background())
	if st := w.State(); len(st.PRs) != 1 || st.PRs[0].Status != Comment {
		t.Fatalf("a verdict with 30 comments after it: %+v", st.PRs)
	}
}

func (f *fake) approvals() [][]string {
	var out [][]string
	for _, r := range f.ran {
		if len(r) > 3 && r[2] == "-X" && r[3] == "POST" {
			out = append(out, r)
		}
	}
	return out
}

// pr builds one search result. verdictAt is when the bot's verdict comment was posted, relative to the commit.
func pr(repo string, n int, head string, verdict string, verdictAt time.Duration, opts ...func(map[string]any)) map[string]any {
	committed := t0.Add(-time.Hour)
	owner, _, _ := strings.Cut(repo, "/")
	p := map[string]any{
		"number": n, "title": "a change", "url": "https://github.com/" + repo + "/pull/1", "state": "OPEN", "isDraft": false,
		"reviewDecision": "REVIEW_REQUIRED", "headRefOid": head, "headRefName": "sam/" + strconv.Itoa(n),
		"repository":     map[string]any{"nameWithOwner": repo, "owner": map[string]any{"login": owner}},
		"headRepository": map[string]any{"nameWithOwner": repo},
		"author":         map[string]any{"login": "sam-dev"},
		"commits":        map[string]any{"nodes": []any{map[string]any{"commit": map[string]any{"oid": head, "committedDate": committed.Format(time.RFC3339)}}}},
		"reviews":        map[string]any{"nodes": []any{}},
		"comments":       map[string]any{"nodes": []any{}},
	}
	if verdict != "" {
		body := "## 🤖 acme-bot review — " + verdict + "\n<sub>first pass</sub>\n\n**Summary:** fine."
		p["comments"] = map[string]any{"nodes": []any{map[string]any{"author": map[string]any{"login": "sam-dev"},
			"createdAt": committed.Add(verdictAt).Format(time.RFC3339), "body": body}}}
	}
	for _, o := range opts {
		o(p)
	}
	return p
}

func newWatcher(t *testing.T, f *fake) (*Watcher, *[]string) {
	t.Helper()
	var logged []string
	w := New(cfg, "/opt/homebrew/bin/gh", f.run, filepath.Join(t.TempDir(), "automations.json"),
		func(phase, target string, cmd []string, ok *bool, word, out string) {
			logged = append(logged, phase+" "+target+" "+word)
		}, nil)
	w.now = func() time.Time { return t0 }
	return w, &logged
}

func TestOffItOnlyReads(t *testing.T) {
	f := &fake{prs: []map[string]any{pr("acme/api", 1, headA, "✅ Approve", time.Minute)}, heads: map[string]string{"acme/api#1": headA + " open false"}}
	w, _ := newWatcher(t, f)
	w.Check(context.Background())
	st := w.State()
	if st.On || len(st.PRs) != 1 || st.PRs[0].Status != Approve || len(f.approvals()) != 0 {
		t.Fatalf("off: %+v, approvals %v", st, f.approvals())
	}
	for _, r := range f.ran {
		if len(r) > 3 && r[3] == "POST" {
			t.Fatalf("wrote while off: %v", r)
		}
	}
}

func TestOnItApprovesOnlyWhatQualifies(t *testing.T) {
	stale := pr("acme/web", 2, headB, "✅ Approve", -time.Minute) // the verdict predates the commit
	comment := pr("acme/api", 3, headA, "💬 Comment", time.Minute)
	changes := pr("acme/api", 4, headA, "🔴 Request changes", time.Minute)
	none := pr("acme/api", 5, headA, "", 0)
	other := pr("other/api", 6, headA, "✅ Approve", time.Minute) // not a named organisation
	draft := pr("acme/api", 7, headA, "✅ Approve", time.Minute, func(p map[string]any) { p["isDraft"] = true })
	someoneElse := pr("acme/api", 8, headA, "✅ Approve", time.Minute, func(p map[string]any) { p["author"] = map[string]any{"login": "pat"} })
	approved := pr("acme/api", 9, headA, "✅ Approve", time.Minute, func(p map[string]any) { p["reviewDecision"] = "APPROVED" })
	mine := pr("acme/api", 10, headA, "✅ Approve", time.Minute, func(p map[string]any) {
		p["reviews"] = map[string]any{"nodes": []any{map[string]any{"author": map[string]any{"login": "me"}, "state": "APPROVED", "commit": map[string]any{"oid": headA}}}}
	})
	spoof := pr("acme/api", 11, headA, "✅ Approve", time.Minute, func(p map[string]any) {
		p["comments"].(map[string]any)["nodes"].([]any)[0].(map[string]any)["author"] = map[string]any{"login": "pat"}
	})
	footerDisagrees := pr("acme/api", 12, headA, "✅ Approve", time.Minute, func(p map[string]any) {
		c := p["comments"].(map[string]any)["nodes"].([]any)[0].(map[string]any)
		c["body"] = c["body"].(string) + "\n<sub>verdict: `COMMENT`</sub>"
	})
	good := pr("acme/api", 1, headA, "✅ Approve", time.Minute)
	f := &fake{prs: []map[string]any{stale, comment, changes, none, other, draft, someoneElse, approved, mine, spoof, footerDisagrees, good},
		heads: map[string]string{"acme/api#1": headA + " open false"}}
	w, logged := newWatcher(t, f)
	if _, err := w.TurnOn(); err != nil {
		t.Fatal(err)
	}
	w.Check(context.Background())
	got := f.approvals()
	if len(got) != 1 || got[0][4] != "repos/acme/api/pulls/1/reviews" || got[0][len(got[0])-1] != "commit_id="+headA {
		t.Fatalf("approvals %v", got)
	}
	want := map[string]Status{"acme/web#2": Waiting, "acme/api#3": Comment, "acme/api#4": Changes, "acme/api#5": Waiting,
		"acme/api#9": Approved, "acme/api#10": Mine, "acme/api#11": Waiting, "acme/api#12": Unknown, "acme/api#1": Mine}
	st := w.State()
	if len(st.PRs) != len(want) {
		t.Fatalf("listed %d, want %d: %+v", len(st.PRs), len(want), st.PRs)
	}
	for _, p := range st.PRs {
		if want[p.Key] != p.Status {
			t.Errorf("%s: %s, want %s", p.Key, p.Status, want[p.Key])
		}
	}
	if len(st.Approved) != 1 || strings.Join(*logged, ";") != "start acme/api#1 ;end acme/api#1 APPROVED" {
		t.Fatalf("approved %+v logged %v", st.Approved, *logged)
	}
}

func TestAMovedHeadIsNotApproved(t *testing.T) {
	f := &fake{prs: []map[string]any{pr("acme/api", 1, headA, "✅ Approve", time.Minute)}, heads: map[string]string{"acme/api#1": headB + " open false"}}
	w, _ := newWatcher(t, f)
	w.TurnOn()
	w.Check(context.Background())
	if len(f.approvals()) != 0 {
		t.Fatalf("approved a pull request whose head moved: %v", f.approvals())
	}
}

func TestAFailedApprovalIsNotCounted(t *testing.T) {
	f := &fake{prs: []map[string]any{pr("acme/api", 1, headA, "✅ Approve", time.Minute)}, heads: map[string]string{"acme/api#1": headA + " open false"}, refuse: true}
	w, logged := newWatcher(t, f)
	w.TurnOn()
	w.Check(context.Background())
	if st := w.State(); len(st.Approved) != 0 || st.PRs[0].Status != Approve || !strings.HasSuffix((*logged)[1], "FAILED") {
		t.Fatalf("state %+v logged %v", st, *logged)
	}
}

func TestItTurnsItselfOff(t *testing.T) {
	f := &fake{prs: []map[string]any{pr("acme/api", 1, headA, "✅ Approve", time.Minute)}, heads: map[string]string{"acme/api#1": headA + " open false"}}
	w, _ := newWatcher(t, f)
	until, _ := w.TurnOn()
	if !until.Equal(t0.Add(5 * time.Hour)) {
		t.Fatalf("until %v", until)
	}
	w.now = func() time.Time { return t0.Add(5*time.Hour + time.Second) }
	w.Check(context.Background())
	if st := w.State(); st.On || len(f.approvals()) != 0 {
		t.Fatalf("still on after its hours: %+v", st)
	}
}

func TestItStopsAfterTenApprovals(t *testing.T) {
	var prs []map[string]any
	heads := map[string]string{}
	for i := 1; i <= 12; i++ {
		prs = append(prs, pr("acme/api", i, headA, "✅ Approve", time.Minute))
		heads["acme/api#"+strconv.Itoa(i)] = headA + " open false"
	}
	f := &fake{prs: prs, heads: heads}
	w, _ := newWatcher(t, f)
	w.TurnOn()
	w.Check(context.Background())
	st := w.State()
	if len(f.approvals()) != maxApprovals || st.On || st.Stopped == "" {
		t.Fatalf("approvals %d, state %+v", len(f.approvals()), st)
	}
}

func TestOnSurvivesARestartAndOffIsKept(t *testing.T) {
	f := &fake{}
	w, _ := newWatcher(t, f)
	w.TurnOn()
	w2 := New(cfg, "gh", f.run, w.path, nil, nil)
	w2.now = w.now
	if st := w2.State(); !st.On || !st.Until.Equal(t0.Add(5*time.Hour)) {
		t.Fatalf("after a restart: %+v", st)
	}
	if err := w2.TurnOff(); err != nil {
		t.Fatal(err)
	}
	w3 := New(cfg, "gh", f.run, w.path, nil, nil)
	w3.now = w.now
	if w3.State().On {
		t.Fatal("off did not stick")
	}
	if fi, err := os.Stat(w.path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("file %v %v", fi, err)
	}
}

func TestAFailedReadApprovesNothing(t *testing.T) {
	f := &fake{failAll: true}
	w, _ := newWatcher(t, f)
	w.TurnOn()
	w.Check(context.Background())
	if st := w.State(); st.Err == "" || len(f.approvals()) != 0 {
		t.Fatalf("state %+v", st)
	}
}

func TestNotSetUpDoesNothing(t *testing.T) {
	f := &fake{}
	w := New(config.AutoApprove{}, "gh", f.run, "", nil, nil)
	if _, err := w.TurnOn(); err == nil {
		t.Fatal("turned on with no colleague in the settings")
	}
	w.Check(context.Background())
	if len(f.ran) != 0 || w.State().Enabled {
		t.Fatalf("ran %v", f.ran)
	}
}

func TestVerdict(t *testing.T) {
	for body, want := range map[string]string{
		"## 🤖 acme-bot review — ✅ Approve\n<sub>verdict: `APPROVE`</sub>": "approve",
		"## 🤖 acme-bot review — 💬 Comment":                                "comment",
		"## 🤖 acme-bot review — 🔴 Request changes":                        "request changes",
		"## 🤖 acme-bot review — ✅ Not approved":                           "unknown",
		"## 🤖 acme-bot review — ✅ Approve\n<sub>verdict: `COMMENT`</sub>": "unknown",
		"thanks! acme-bot review — ✅ Approve was wrong":                   "unknown",
	} {
		if got, ok := Verdict(body, "acme-bot review"); !ok || got != want {
			t.Errorf("%q: %q %v, want %q", body, got, ok, want)
		}
	}
	if _, ok := Verdict("nothing here", "acme-bot review"); ok {
		t.Error("a comment without the marker read as a verdict")
	}
	long := strings.Repeat("x", 400) + "acme-bot review — ✅ Approve"
	if _, ok := Verdict(long, "acme-bot review"); ok {
		t.Error("a marker deep in the body read as a verdict")
	}
}

// A commit's date is when it was made: a verdict posted between the commit and its push is about an older head.
func TestTheVerdictMustFollowThePush(t *testing.T) {
	committed := t0.Add(-time.Hour)
	fork := pr("acme/api", 4, headA, "✅ Approve", time.Minute, func(p map[string]any) {
		p["headRepository"] = map[string]any{"nameWithOwner": "someone/api"}
	})
	f := &fake{prs: []map[string]any{
		pr("acme/api", 1, headA, "✅ Approve", time.Minute), // pushed 10s after the commit, verdict a minute after
		pr("acme/api", 2, headA, "✅ Approve", time.Minute), // pushed after the verdict
		pr("acme/api", 3, headA, "✅ Approve", time.Minute), // the log's newest push is another head
		fork,
	}, pushes: map[string]time.Time{"acme/api#2": committed.Add(2 * time.Minute)}, logHead: map[string]string{"acme/api#3": headB}}
	w, _ := newWatcher(t, f)
	w.Check(context.Background())
	want := map[string]Status{"acme/api#1": Approve, "acme/api#2": Waiting, "acme/api#3": Unknown, "acme/api#4": Unknown}
	for _, p := range w.State().PRs {
		if want[p.Key] != p.Status {
			t.Errorf("%s: %s, want %s", p.Key, p.Status, want[p.Key])
		}
	}
	f2 := &fake{prs: []map[string]any{pr("acme/api", 1, headA, "✅ Approve", time.Minute)}, noLog: true}
	w2, _ := newWatcher(t, f2)
	w2.Check(context.Background())
	if st := w2.State(); st.PRs[0].Status != Unknown {
		t.Fatalf("an unreadable activity log: %s", st.PRs[0].Status)
	}
}

// A read-only watcher (the preview, the frame command) shows the saved state and the pull requests, and never acts.
func TestReadOnlyNeverActs(t *testing.T) {
	f := &fake{prs: []map[string]any{pr("acme/api", 1, headA, "✅ Approve", time.Minute)}, heads: map[string]string{"acme/api#1": headA + " open false"}}
	w, _ := newWatcher(t, f)
	w.TurnOn() // the deck's own process turned it on
	ro := New(cfg, "gh", f.run, w.path, nil, nil).ReadOnly()
	ro.now = w.now
	ro.Check(context.Background())
	st := ro.State()
	if !st.On || len(st.PRs) != 1 || st.PRs[0].Status != Approve || len(f.approvals()) != 0 {
		t.Fatalf("read-only: %+v, approvals %v", st, f.approvals())
	}
	if _, err := ro.TurnOn(); err == nil || ro.TurnOff() == nil {
		t.Fatal("a read-only watcher turned it on or off")
	}
	if !w.State().On {
		t.Fatal("the read-only watcher changed the saved state")
	}
}
