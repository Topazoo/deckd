package model

import (
	"encoding/json"
	"regexp"
	"strings"
	"time"
)

// object decodes a tool input into its fields, each still raw, so one field of an unexpected type costs only that
// field.
func object(raw json.RawMessage) map[string]json.RawMessage {
	if len(raw) == 0 || raw[0] != '{' {
		return nil
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return nil
	}
	return m
}

// str is a string field of a tool input, or "".
func str(m map[string]json.RawMessage, key string) string {
	return stringOf(m[key])
}

func questions(in map[string]json.RawMessage) []QItem {
	var qs []struct {
		Question    string            `json:"question"`
		Header      string            `json:"header"`
		Options     []json.RawMessage `json:"options"`
		MultiSelect bool              `json:"multiSelect"`
	}
	if json.Unmarshal(in["questions"], &qs) != nil {
		return nil
	}
	out := make([]QItem, 0, len(qs))
	for _, q := range qs {
		it := QItem{Q: q.Question, Header: q.Header, Multi: q.MultiSelect}
		for _, o := range q.Options {
			var opt struct {
				Label string `json:"label"`
			}
			if json.Unmarshal(o, &opt) == nil {
				it.Options = append(it.Options, opt.Label)
			}
		}
		out = append(out, it)
	}
	return out
}

func todos(in map[string]json.RawMessage, at time.Time) *Todo {
	var ts []struct {
		Status     string `json:"status"`
		ActiveForm string `json:"activeForm"`
	}
	if json.Unmarshal(in["todos"], &ts) != nil {
		return nil
	}
	t := &Todo{Total: len(ts), At: at}
	for _, x := range ts {
		if x.Status == "completed" {
			t.Done++
		}
		if t.Now == "" && x.Status == "in_progress" {
			t.Now = x.ActiveForm
		}
	}
	return t
}

// What a tool call is doing, in two or three words that fit a key ("editing layout", "running gh").
var (
	reads     = set("cat", "sed", "head", "tail", "ls", "grep", "rg", "find", "wc", "less", "awk", "stat", "file", "du", "df")
	toolWords = map[string]string{"SendMessage": "messaging agent", "CronCreate": "scheduling", "CronDelete": "scheduling", "CronList": "scheduling", "ScheduleWakeup": "waiting", "TodoWrite": "planning", "ExitPlanMode": "planning", "EnterPlanMode": "planning", "AskUserQuestion": "asking you", "ToolSearch": "loading tools", "TaskStop": "stopping task", "Monitor": "watching", "LSP": "reading code"}
	cmdWords  = map[string]string{"gh": "gh", "git": "git", "node": "node", "npm": "npm", "npx": "npx", "terraform": "terraform", "aws": "aws", "python3": "python", "python": "python", "curl": "curl", "op": "1Password", "kubectl": "kubectl", "duckdb": "duckdb", "dbt": "dbt", "jq": "jq"}
	cmdPrefix = regexp.MustCompile(`^\s*(cd\s+\S+\s*&&\s*|\(cd\s+\S+\s*&&\s*|[A-Z_]+=\S+\s+)+`)
	extRx     = regexp.MustCompile(`\.[^.]+$`)
	sepRx     = regexp.MustCompile(`[-_.]+`)
	camelRx   = regexp.MustCompile(`([a-z])([A-Z])`)
	mcpPrefix = regexp.MustCompile(`^plugin_[a-z]+_|^claude_ai_`)
	dashRx    = regexp.MustCompile(`[-_]`)
)

func set(xs ...string) map[string]bool {
	m := map[string]bool{}
	for _, x := range xs {
		m[x] = true
	}
	return m
}

func base(p string) string {
	if i := strings.LastIndex(p, "/"); i >= 0 {
		p = p[i+1:]
	}
	p = strings.TrimSpace(sepRx.ReplaceAllString(extRx.ReplaceAllString(p, ""), " "))
	parts := strings.Split(p, " ")
	if len(parts) > 2 {
		parts = parts[:2]
	}
	return strings.Join(parts, " ")
}

func activity(n string, in map[string]json.RawMessage) string {
	switch n {
	case "Edit", "Write", "MultiEdit", "NotebookEdit":
		return "editing " + base(firstOf(str(in, "file_path"), str(in, "notebook_path")))
	case "Read":
		return "reading " + base(str(in, "file_path"))
	case "Grep", "Glob":
		return "searching"
	case "Bash":
		words := strings.Fields(cmdPrefix.ReplaceAllString(str(in, "command"), ""))
		w := ""
		if len(words) > 0 {
			w = words[0]
			if i := strings.LastIndex(w, "/"); i >= 0 {
				w = w[i+1:]
			}
		}
		if reads[w] {
			return "reading files"
		}
		if c, ok := cmdWords[w]; ok {
			return "running " + c
		}
		if r := []rune(w); len(r) > 12 {
			w = string(r[:12])
		}
		if w == "" {
			w = "shell"
		}
		return "running " + w
	case "Agent", "Task":
		d := strings.Fields(str(in, "description"))
		first := ""
		if len(d) > 0 {
			first = strings.ToLower(d[0])
		}
		return "agent " + first
	case "WebFetch", "WebSearch":
		return "web search"
	case "Skill":
		sk := str(in, "skill")
		if i := strings.LastIndex(sk, ":"); i >= 0 {
			sk = sk[i+1:]
		}
		return "skill " + sk
	}
	if strings.HasPrefix(n, "mcp__") {
		parts := strings.Split(n, "__")
		srv := ""
		if len(parts) > 1 {
			srv = parts[1]
		}
		srv = dashRx.ReplaceAllString(mcpPrefix.ReplaceAllString(srv, ""), " ")
		return "using " + strings.Split(srv, " ")[0]
	}
	if w, ok := toolWords[n]; ok {
		return w
	}
	return strings.ToLower(camelRx.ReplaceAllString(n, "$1 $2"))
}

var resetRx = regexp.MustCompile(`resets (?:([A-Z][a-z]{2}) (\d{1,2}) at )?(\d{1,2})(?::(\d{2}))?\s?([ap]m) \(([^)]+)\)`)

// ResetTime reads when a usage limit resets from its message ("resets 4:30pm (America/Los_Angeles)", "resets Sep 14
// at 9pm (America/Los_Angeles)"): the first such time after at, in the named zone. Zero when the text names none.
// Unlike the JavaScript engine, a time already past moves on by a calendar day, so a daylight-saving change does not
// move it an hour.
func ResetTime(text string, at time.Time) time.Time {
	m := resetRx.FindStringSubmatch(text)
	if m == nil || at.IsZero() {
		return time.Time{}
	}
	loc, err := time.LoadLocation(m[6])
	if err != nil {
		return time.Time{}
	}
	hour := atoi(m[3]) % 12
	if m[5] == "pm" {
		hour += 12
	}
	minute := atoi(m[4])
	y, mo, d := at.In(loc).Date()
	if m[1] != "" {
		idx := strings.Index("JanFebMarAprMayJunJulAugSepOctNovDec", m[1])
		if idx < 0 || idx%3 != 0 {
			return time.Time{}
		}
		mo, d = time.Month(idx/3+1), atoi(m[2])
	}
	t := time.Date(y, mo, d, hour, minute, 0, 0, loc)
	if !t.After(at) {
		if m[1] != "" {
			t = time.Date(y+1, mo, d, hour, minute, 0, 0, loc)
		} else {
			t = t.AddDate(0, 0, 1)
		}
	}
	return t
}
