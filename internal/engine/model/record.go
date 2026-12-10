package model

import (
	"encoding/json"
	"strings"
	"time"
)

// record is the part of one transcript line the deck reads. Fields it does not name are skipped by the decoder.
type record struct {
	Type              string          `json:"type"`
	Subtype           string          `json:"subtype"`
	Timestamp         string          `json:"timestamp"`
	Cwd               string          `json:"cwd"`
	GitBranch         string          `json:"gitBranch"`
	IsSidechain       bool            `json:"isSidechain"`
	AgentID           string          `json:"agentId"`
	AITitle           string          `json:"aiTitle"`
	CustomTitle       string          `json:"customTitle"`
	PermissionMode    string          `json:"permissionMode"`
	PRNumber          int             `json:"prNumber"`
	PRRepository      string          `json:"prRepository"`
	PRURL             string          `json:"prUrl"`
	Content           json.RawMessage `json:"content"` // system records: a string
	IsAPIErrorMessage bool            `json:"isApiErrorMessage"`
	Error             json.RawMessage `json:"error"`
	IsCompactSummary  bool            `json:"isCompactSummary"`
	IsMeta            bool            `json:"isMeta"`
	TurnOrigin        string          `json:"turnOrigin"`
	Origin            *struct {
		Kind string `json:"kind"`
	} `json:"origin"`
	Message *message `json:"message"`
	// ToolUseResult is Claude Code's own note on a tool call's result: a background shell's task id, an async agent's.
	ToolUseResult json.RawMessage `json:"toolUseResult"`
	Attachment    *attachment     `json:"attachment"`
}

// attachment is what Claude Code adds into a running turn: a background task's state, or a queued prompt such as a
// task report.
type attachment struct {
	Type   string          `json:"type"`
	TaskID string          `json:"taskId"`
	Status string          `json:"status"`
	Prompt json.RawMessage `json:"prompt"` // a string or a list of blocks
}

type message struct {
	Model      string          `json:"model"`
	StopReason string          `json:"stop_reason"`
	Usage      *usage          `json:"usage"`
	Content    json.RawMessage `json:"content"` // a string or a list of blocks
}

type usage struct {
	Input       int `json:"input_tokens"`
	CacheRead   int `json:"cache_read_input_tokens"`
	CacheCreate int `json:"cache_creation_input_tokens"`
}

// block is one content block: text, tool_use or tool_result.
type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"` // tool_result: a string or a list of blocks
}

func parseTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// blocks decodes a content field that may be a string (one text block) or a list of blocks.
func blocks(raw json.RawMessage) []block {
	if len(raw) == 0 {
		return nil
	}
	if raw[0] == '"' {
		var s string
		if json.Unmarshal(raw, &s) == nil {
			return []block{{Type: "text", Text: s}}
		}
		return nil
	}
	var bs []block
	if json.Unmarshal(raw, &bs) != nil {
		return nil
	}
	return bs
}

// textOf joins the text blocks of a content field, as the JS textOf does.
func textOf(raw json.RawMessage) string {
	var parts []string
	for _, b := range blocks(raw) {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func stringOf(raw json.RawMessage) string {
	if len(raw) == 0 || raw[0] != '"' {
		return ""
	}
	var s string
	_ = json.Unmarshal(raw, &s)
	return s
}
