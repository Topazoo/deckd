package model

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"
)

// The JavaScript engine's conclusions on the author's recent transcripts (tools/engine-fixtures.mjs), checked line for
// line against this port. The fixture holds real names, so it lives in testdata/local (gitignored) and the test skips
// when it is absent.
type jsExpect struct {
	Title       *string `json:"title"`
	CustomTitle bool    `json:"customTitle"`
	Cwd         *string `json:"cwd"`
	Branch      *string `json:"branch"`
	Model       *string `json:"model"`
	Planning    bool    `json:"planning"`
	Turn        *struct {
		Origin    string `json:"origin"`
		StartedAt *int64 `json:"startedAt"`
	} `json:"turn"`
	EndedAt            *int64  `json:"endedAt"`
	EndReason          *string `json:"endReason"`
	LastOrigin         string  `json:"lastOrigin"`
	LastPromptAt       *int64  `json:"lastPromptAt"`
	LastPersonPromptAt *int64  `json:"lastPersonPromptAt"`
	Question           *struct {
		Tool string `json:"tool"`
		At   *int64 `json:"at"`
		N    int    `json:"n"`
	} `json:"question"`
	Limit *struct {
		At       *int64 `json:"at"`
		ResetsAt *int64 `json:"resetsAt"`
		Text     string `json:"text"`
	} `json:"limit"`
	Error *struct {
		At   *int64 `json:"at"`
		Text string `json:"text"`
	} `json:"error"`
	LastTextTail string  `json:"lastTextTail"`
	LastTextAt   *int64  `json:"lastTextAt"`
	Gates        []Offer `json:"gates"`
	Activity     *string `json:"activity"`
	Recap        *struct {
		Text string `json:"text"`
		At   *int64 `json:"at"`
	} `json:"recap"`
	PRs           []string          `json:"prs"`
	Jira          []string          `json:"jira"`
	Links         []string          `json:"links"`
	Titles        map[string]string `json:"titles"`
	Files         []string          `json:"files"`
	CaseSlug      *string           `json:"caseSlug"`
	ContextTokens *int              `json:"contextTokens"`
	Compactions   int               `json:"compactions"`
	FirstPrompt   *string           `json:"firstPrompt"`
	Todo          *struct {
		Done, Total int
		Now         *string `json:"now"`
	} `json:"todo"`
	View struct {
		Lane, State string
		Since       *int64 `json:"since"`
	} `json:"view"`
}

func (o *Offer) UnmarshalJSON(b []byte) error {
	var m map[string]*string
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	get := func(k string) string {
		if v := m[k]; v != nil {
			return *v
		}
		return ""
	}
	*o = Offer{Kind: get("kind"), Verb: get("verb"), Ref: get("ref"), Repo: get("repo"), Extra: get("extra"), Cmd: get("cmd")}
	return nil
}

func ms(t time.Time) *int64 {
	if t.IsZero() {
		return nil
	}
	v := t.UnixMilli()
	return &v
}

func eqMs(a, b *int64) bool { return (a == nil && b == nil) || (a != nil && b != nil && *a == *b) }

func s(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

var originName = map[Origin]string{Person: "person", Agent: "agent", Scheduled: "scheduled", Notify: "notify", Auto: "auto"}

// prefixEq accepts clipped strings: the JavaScript clips by UTF-16 units, Go by bytes on a rune boundary.
func prefixEq(a, b string) bool { return strings.HasPrefix(a, b) || strings.HasPrefix(b, a) }

func sortedKeys[V any](m map[string]V) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// subsetOrEqual: a map the Go side caps at maxPerMap must equal the JavaScript set when that set is small enough,
// and be part of it otherwise.
func subsetOrEqual(goKeys, jsKeys []string) bool {
	if len(jsKeys) <= maxPerMap {
		return slices.Equal(goKeys, jsKeys)
	}
	for _, k := range goKeys {
		if !slices.Contains(jsKeys, k) {
			return false
		}
	}
	return true
}

// withLocalLinkSettings sets the owner's team-site and docs hosts and ticket projects, which the JavaScript engine had
// built in and the Go code takes from the settings, from testdata/local/link-settings.json, for this test only.
func withLocalLinkSettings(t *testing.T) {
	b, err := os.ReadFile("testdata/local/link-settings.json")
	if err != nil {
		return
	}
	var ls struct {
		Sites    []string `json:"sites"`
		Docs     []string `json:"docs"`
		JiraKeys []string `json:"jiraKeys"`
		JSHosts  []string `json:"jsHosts"` // the hosts the JavaScript engine knew; Go also finds other Slack and Jira sites
	}
	if err := json.Unmarshal(b, &ls); err != nil {
		t.Fatalf("link-settings.json: %v", err)
	}
	SetLinkHosts(ls.Sites, ls.Docs)
	SetJiraKeys(ls.JiraKeys)
	jsHosts = ls.JSHosts
	t.Cleanup(func() { SetLinkHosts(nil, nil); SetJiraKeys(nil); jsHosts = nil })
}

// jsHosts, when set, limits the links compared with the JavaScript engine to the hosts it knew.
var jsHosts []string

func jsKnown(links []string) []string {
	if jsHosts == nil {
		return links
	}
	var out []string
	for _, l := range links {
		rest, _ := strings.CutPrefix(l, "https://")
		if host, _, _ := strings.Cut(rest, "/"); slices.Contains(jsHosts, host) {
			out = append(out, l)
		}
	}
	return out
}

func TestParityWithTheJavaScriptEngine(t *testing.T) {
	withLocalLinkSettings(t)
	raw, err := os.ReadFile("testdata/local/model.json")
	if err != nil {
		t.Skip("no local fixture: run node tools/engine-fixtures.mjs")
	}
	var cases []struct {
		Path   string   `json:"path"`
		Lines  int      `json:"lines"`
		Bytes  int64    `json:"bytes"`
		Now    int64    `json:"now"`
		Expect jsExpect `json:"expect"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	fields := map[string]int{}
	bad := map[string]int{}
	// Fields the light policy (2026-12-08) reads differently from the JavaScript engine on purpose: every prompt sets
	// the origin, isMeta ones included (turn, lastOrigin); a bang or local slash command answers a finished turn
	// (offers, recap); real output ends a usage limit (limit); and the view follows the policy (view). Links come
	// only from what a chat said, ran, published or opened (audit 2026-12-08): not from a file's contents being
	// written, an artifact listing, or a site link a script's output cut short, so those links, their titles and the
	// tickets a listing named are left out (links, titles, jira). Their agreement is logged, not required.
	policy := map[string]bool{"turn": true, "lastOrigin": true, "offers": true, "recap": true, "limit": true, "limit.resetsAt": true, "view": true,
		"links": true, "titles": true, "jira": true}
	for _, c := range cases {
		f, err := os.Open(c.Path)
		if err != nil {
			continue // the transcript moved since the fixture was written
		}
		ss := New("x")
		// Read only what the JavaScript engine read: live transcripts grow between the fixture and the test.
		sc := bufio.NewScanner(io.LimitReader(f, c.Bytes))
		sc.Buffer(make([]byte, 1<<20), 64<<20)
		for sc.Scan() {
			if len(sc.Bytes()) > 0 {
				ss.Feed(sc.Bytes())
			}
		}
		f.Close()
		e := c.Expect
		now := time.UnixMilli(c.Now)
		v := ss.View("", now)
		check := func(name string, ok bool, got, want any) {
			fields[name]++
			if !ok {
				bad[name]++
				if !policy[name] && bad[name] <= 2 {
					t.Errorf("%s: %s: go %v, js %v", short(c.Path), name, clipAny(got), clipAny(want))
				}
			}
		}
		check("title", ss.Title == s(e.Title), ss.Title, s(e.Title))
		check("cwd", ss.Cwd == s(e.Cwd), ss.Cwd, s(e.Cwd))
		check("branch", ss.Branch == s(e.Branch), ss.Branch, s(e.Branch))
		check("model", ss.Model == s(e.Model), ss.Model, s(e.Model))
		check("planning", ss.Planning == e.Planning, ss.Planning, e.Planning)
		check("turn", (ss.Turn == nil) == (e.Turn == nil) && (ss.Turn == nil || (originName[ss.Turn.Origin] == e.Turn.Origin && eqMs(ms(ss.Turn.StartedAt), e.Turn.StartedAt))), ss.Turn, e.Turn)
		check("endedAt", eqMs(ms(ss.EndedAt), e.EndedAt), ms(ss.EndedAt), e.EndedAt)
		check("endReason", ss.EndReason == s(e.EndReason), ss.EndReason, s(e.EndReason))
		check("lastOrigin", originName[ss.LastOrigin] == e.LastOrigin, originName[ss.LastOrigin], e.LastOrigin)
		check("lastPersonPromptAt", eqMs(ms(ss.LastPersonPromptAt), e.LastPersonPromptAt), ms(ss.LastPersonPromptAt), e.LastPersonPromptAt)
		check("question", (ss.Question == nil) == (e.Question == nil) && (ss.Question == nil || (ss.Question.Tool == e.Question.Tool && len(ss.Question.Items) == e.Question.N)), ss.Question, e.Question)
		check("limit", (ss.Limit == nil) == (e.Limit == nil) && (ss.Limit == nil || (eqMs(ms(ss.Limit.At), e.Limit.At) && prefixEq(ss.Limit.Text, e.Limit.Text))), ss.Limit, e.Limit)
		if ss.Limit != nil && e.Limit != nil {
			check("limit.resetsAt", eqMs(ms(ss.Limit.ResetsAt), e.Limit.ResetsAt), ms(ss.Limit.ResetsAt), e.Limit.ResetsAt)
		}
		check("error", (ss.Error == nil) == (e.Error == nil) && (ss.Error == nil || prefixEq(ss.Error.Text, e.Error.Text)), ss.Error, e.Error)
		tail := ss.LastText
		if r := []rune(tail); len(r) > 2000 {
			tail = string(r[len(r)-2000:])
		}
		check("lastText", prefixEq(reverse(tail), reverse(e.LastTextTail)), len(tail), len(e.LastTextTail))
		check("lastTextAt", eqMs(ms(ss.LastTextAt), e.LastTextAt), ms(ss.LastTextAt), e.LastTextAt)
		if ss.LastBang == nil || ss.LastBang.At.Before(ss.EndedAt) {
			check("offers", slices.Equal(ss.Offers, e.Gates) || (len(ss.Offers) == 0 && len(e.Gates) == 0), ss.Offers, e.Gates)
		}
		check("activity", ss.Activity == s(e.Activity), ss.Activity, s(e.Activity))
		check("recap", (ss.Recap == nil) == (e.Recap == nil) && (ss.Recap == nil || ss.Recap.Text == e.Recap.Text), ss.Recap, e.Recap)
		check("prs", subsetOrEqual(sortedKeys(ss.PRs), nz(e.PRs)), len(ss.PRs), len(e.PRs))
		check("jira", subsetOrEqual(sortedKeys(ss.Jira), nz(e.Jira)), len(ss.Jira), len(e.Jira))
		check("links", subsetOrEqual(jsKnown(sortedKeys(ss.Links)), nz(e.Links)), jsKnown(sortedKeys(ss.Links)), e.Links)
		check("titles", len(ss.Titles) == len(e.Titles), ss.Titles, e.Titles)
		check("files", slices.Equal(sortedKeys(ss.Files), nz(e.Files)), len(ss.Files), len(e.Files))
		check("caseSlug", ss.CaseSlug == s(e.CaseSlug), ss.CaseSlug, s(e.CaseSlug))
		check("contextTokens", e.ContextTokens == nil && ss.ContextTokens == 0 || e.ContextTokens != nil && *e.ContextTokens == ss.ContextTokens, ss.ContextTokens, e.ContextTokens)
		check("compactions", ss.Compactions == e.Compactions, ss.Compactions, e.Compactions)
		check("firstPrompt", prefixEq(ss.FirstPrompt, s(e.FirstPrompt)), ss.FirstPrompt, s(e.FirstPrompt))
		check("todo", (ss.Todo == nil) == (e.Todo == nil) && (ss.Todo == nil || (ss.Todo.Done == e.Todo.Done && ss.Todo.Total == e.Todo.Total)), ss.Todo, e.Todo)
		check("view", v.Lane == e.View.Lane && v.State == e.View.State && eqMs(ms(v.Since), e.View.Since), v, e.View)
	}
	for name, n := range fields {
		note := ""
		if policy[name] {
			note = " (policy field: not required)"
		}
		t.Logf("%-20s %d/%d agree%s", name, n-bad[name], n, note)
	}
}

func nz(xs []string) []string {
	if xs == nil {
		return []string{}
	}
	return xs
}

func reverse(s string) string {
	r := []rune(s)
	slices.Reverse(r)
	return string(r)
}

func short(p string) string {
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}

func clipAny(v any) string {
	b, _ := json.Marshal(v)
	if len(b) > 160 {
		b = append(b[:160], "..."...)
	}
	return string(b)
}
