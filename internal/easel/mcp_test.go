package easel

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"
)

const mcpInitLine = `{"jsonrpc":"2.0","method":"initialize","id":"init","params":{"protocolVersion":"2025-06-18","clientInfo":{"name":"unit","version":"1"},"capabilities":{}}}`
const mcpMeta = `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}`

type mcpReply struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Error   struct {
		Code int
		Data struct{ Supported []string }
	}
	Result struct {
		Instructions      string
		ProtocolVersion   string
		SupportedVersions []string
		ResultType        string
		Tools             []struct {
			Name        string
			Description string
			InputSchema struct {
				Properties           map[string]json.RawMessage
				AdditionalProperties *bool
			}
		}
		Content []struct {
			Type string
			Text string
		}
		IsError bool
	}
}

func mcpExchange(t *testing.T, source string, send func(Request) Response, lines ...string) []mcpReply {
	t.Helper()
	var out bytes.Buffer
	if err := ServeMCP(strings.NewReader(strings.Join(lines, "\n")), &out, source, send); err != nil {
		t.Fatal(err)
	}
	var replies []mcpReply
	for out.Len() > 0 {
		line, err := out.ReadBytes('\n')
		if err != nil {
			t.Fatal("missing response delimiter", err)
		}
		var r mcpReply
		if err := json.Unmarshal(line, &r); err != nil || r.JSONRPC != "2.0" {
			t.Fatalf("invalid JSON-RPC response %q: %v", line, err)
		}
		replies = append(replies, r)
	}
	return replies
}

func TestEaselMCPLegacyLifecycle(t *testing.T) {
	calls := []Request{}
	got := mcpExchange(t, "Claude", func(q Request) Response {
		calls = append(calls, q)
		return Response{OK: true, Connected: true, Ready: true, Revision: len(calls)}
	},
		mcpInitLine,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","method":"tools/list","id":9007199254740993}`,
		`{"jsonrpc":"2.0","method":"tools/call","id":2,"params":{"name":"deck_status"}}`,
		`{"jsonrpc":"2.0","method":"tools/call","id":3,"params":{"name":"deck_draw","arguments":{"id":"job-7","title":"Checkout","purpose":"Which step is next?","kind":"plan","nodes":[{"label":"Cart","state":"active"},{"label":"Ship","icon":"deploy"}]}}}`,
		`{"jsonrpc":"2.0","method":"tools/call","id":4,"params":{"name":"deck_draw","arguments":{"id":"job-7","title":"Checkout","purpose":"Which step is next?","kind":"plan","nodes":[{"label":"Cart","state":"done"},{"label":"Ship","state":"active"}]}}}`,
		`{"jsonrpc":"2.0","method":"tools/call","id":5,"params":{"name":"deck_clear","arguments":{"id":"job-7"}}}`,
		`{"jsonrpc":"2.0","method":"ping","id":6}`)
	if len(got) != 7 || len(calls) != 4 {
		t.Fatalf("got %d responses and %d device calls", len(got), len(calls))
	}
	if got[0].Result.ProtocolVersion != "2025-06-18" || !strings.Contains(got[0].Result.Instructions, "deck_status") || string(got[0].ID) != `"init"` {
		t.Fatal("missing negotiation or guidance")
	}
	if string(got[1].ID) != "9007199254740993" || len(got[1].Result.Tools) != 5 {
		t.Fatal("lost request id or tools")
	}
	for i, tool := range got[1].Result.Tools {
		schema := tool.InputSchema
		if tool.Name != []string{"deck_status", "deck_draw", "deck_patch", "deck_follow", "deck_clear"}[i] || schema.AdditionalProperties == nil || *schema.AdditionalProperties || schema.Properties == nil || schema.Properties["source"] != nil {
			t.Errorf("unexpected tool schema for %s", tool.Name)
		}
	}
	for i, q := range calls {
		if q.Source != "Claude" || q.Op != []string{"status", "draw", "draw", "clear"}[i] {
			t.Errorf("unexpected command %#v", q)
		}
		r := got[i+2].Result
		var status Response
		if r.IsError || len(r.Content) != 1 || r.Content[0].Type != "text" || json.Unmarshal([]byte(r.Content[0].Text), &status) != nil || !status.Ready || status.Revision != i+1 {
			t.Errorf("missing deck response %d", i)
		}
	}
	if calls[1].Board == nil || calls[2].Board == nil || calls[1].Board.Purpose != "Which step is next?" || calls[1].Board.Source != "Claude" || calls[1].Board.ID != "job-7" || calls[2].Board.Nodes[1].State != "active" || calls[3].ID != "job-7" {
		t.Fatal("lost board update or target")
	}
}

func TestEaselMCPModernStateless(t *testing.T) {
	var calls int
	got := mcpExchange(t, "Codex", func(q Request) Response {
		calls++
		if q.Source != "Codex" || q.Op != "draw" || q.Board == nil || len(q.Board.Edges) != 2 {
			t.Fatalf("missing board: %+v", q)
		}
		return Response{OK: true, Connected: true, Ready: true, Queued: true}
	},
		`{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{`+mcpMeta+`}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{`+mcpMeta+`,"name":"deck_draw","arguments":{"id":"cache","title":"Cache flow","kind":"flow","nodes":[{"id":"q","label":"Lookup","x":0,"y":0},{"id":"a","label":"Return","x":1,"y":0},{"id":"b","label":"Fetch","x":1,"y":1}],"edges":[{"from":"q","to":"a","label":"Hit"},{"from":"q","to":"b","label":"Miss"}]}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/list","params":{`+strings.Replace(mcpMeta, mcpModern, "2030-01-01", 1)+`}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/list"}`)
	if len(got) != 5 || calls != 1 {
		t.Fatal("unexpected calls")
	}
	if len(got[0].Result.SupportedVersions) < 2 || got[0].Result.SupportedVersions[0] != mcpModern || got[1].Result.ResultType != "complete" || got[1].Result.IsError || !strings.Contains(got[1].Result.Content[0].Text, `"queued":true`) {
		t.Fatalf("discovery or routing failed: %+v", got)
	}
	if got[2].Error.Code != -32022 || len(got[2].Error.Data.Supported) == 0 || got[3].Error.Code != -32602 || got[4].Error.Code != -32602 {
		t.Fatalf("protocol errors not reported: %+v", got)
	}
}

func TestEaselMCPBadDrawingsStayLocal(t *testing.T) {
	lines := []string{mcpInitLine}
	for i, params := range []string{
		`"deck_status","arguments":{"id":"../bad"}`,
		`"deck_status","arguments":{"id":null}`,
		`"deck_draw","arguments":{"id":"a","kind":"sketch","title":"A","ink":[{"op":"dot","points":[7,7,0]}]}`,
		`"deck_draw","arguments":{"id":"a","kind":"plan","title":"A","nodes":[{"label":"Page","child":{"source":"Local","kind":"flow","title":"Page","nodes":[{"label":"Read"}]}}]}`,
		`"deck_patch","arguments":{"id":"abc","path":[],"label":"A"}`,
		`"deck_patch","arguments":{"id":"abc","path":["a","b","c","d"],"state":"done"}`,
		`"deck_patch","arguments":{"id":"abc","path":["../bad"],"state":"done"}`,
		`"deck_patch","arguments":{"id":"abc","path":["ok"],"revision":-1,"label":"A"}`,
		`"deck_patch","arguments":{"id":"abc","path":["ok"],"action":"run"}`,
		`"deck_patch","arguments":{"id":"abc","path":["ok"]}`,
		`"deck_follow","arguments":{"id":"abc","after":-1}`,
		`"deck_follow","arguments":{"id":"abc"}`,
		`"deck_follow","arguments":{"id":"abc","after":2,"seconds":16}`,
		`"deck_draw","arguments":{"id":"a","kind":"list","title":"A","purpose":"","nodes":[{"label":"Item"}]}`,
		`"deck_draw","arguments":{"id":"a","kind":"list","title":"A","purpose":"bad\nline","nodes":[{"label":"Item"}]}`,
		`"deck_clear","arguments":{}`,
		`"deck_clear","arguments":{"id":"../other"}`,
		`"deck_status","arguments":{"source":"Local"}`,
		`"deck_draw","arguments":{"id":"a","source":"Claude","kind":"flow","title":"A","nodes":[{"label":"Page"}]}`,
		`"deck_draw","arguments":{"id":"a","kind":"system","title":"A","nodes":[{"label":"Page","exec":"concealed-value"}]}`,
		`"deck_draw","arguments":{"id":"a","kind":"plan","title":"A","nodes":[{"label":"Page","state":"concealed-value"}]}`,
		`"deck_draw","arguments":{"id":"a","kind":"flow","title":"A","nodes":[{"label":"Page"}],"edges":[{"from":"1","to":"absent"}]}`,
		`"deck_draw","arguments":{"id":"a","kind":"plan","title":"A","nodes":[{"label":"Page","x":1}]}`,
		`"deck_draw","arguments":null`,
	} {
		lines = append(lines, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":%s}}`, i, params))
	}
	got := mcpExchange(t, "ChatGPT", func(Request) Response { t.Fatal("invalid command reached device"); return Response{} }, lines...)
	if len(got) != len(lines) {
		t.Fatalf("missing responses %d", len(got))
	}
	for i, r := range got[1:] {
		if !r.Result.IsError || len(r.Result.Content) != 1 || strings.Contains(r.Result.Content[0].Text, "concealed-value") {
			t.Errorf("unsafe or missing error %d", i)
		}
	}
}

func TestEaselMCPFramingAndDisconnect(t *testing.T) {
	var calls int
	got := mcpExchange(t, "Local", func(q Request) Response {
		calls++
		if q.Op != "status" {
			t.Fatal("notification invoked an action")
		}
		return Response{OK: false, Error: "Deck offline"}
	},
		`{"bad"`,
		`{"jsonrpc":"2.0","id":null,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":3.5,"method":"ping"}`,
		mcpInitLine,
		`{"jsonrpc":"2.0","method":"tools/call","params":{"name":"deck_clear","arguments":{"id":"job"}}}`,
		strings.Repeat("x", MaxMessage*3)+`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"deck_clear","arguments":{"id":"job"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"deck_status"}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"unknown"}}`,
		`{"jsonrpc":"2.0","id":4,"method":"unknown"}`,
		`{"jsonrpc":"2.0","id":"ok","method":"ping"}`)
	if len(got) != 9 || calls != 1 {
		t.Fatal(len(got), calls)
	}
	for i, want := range []int{-32700, -32600, -32600, 0, -32700, 0, -32602, -32601, 0} {
		if got[i].Error.Code != want {
			t.Errorf("response %d error %d want %d", i, got[i].Error.Code, want)
		}
	}
	if !got[5].Result.IsError || !strings.Contains(got[5].Result.Content[0].Text, "Deck offline") || string(got[8].ID) != `"ok"` {
		t.Fatal("offline status or stream recovery failed")
	}
	if ServeMCP(strings.NewReader(""), io.Discard, "bad", nil) == nil {
		t.Fatal("invalid transport accepted")
	}
	if err := ServeMCP(mcpFailedIO{}, io.Discard, "Local", func(Request) Response { return Response{} }); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
	if err := ServeMCP(strings.NewReader(mcpInitLine), mcpFailedIO{}, "Local", func(Request) Response { return Response{} }); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal(err)
	}
}

type mcpFailedIO struct{}

func (mcpFailedIO) Read([]byte) (int, error)  { return 0, io.ErrUnexpectedEOF }
func (mcpFailedIO) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestEaselMCPDrilldown(t *testing.T) {
	const child = `{"kind":"list","title":"Worker tasks","nodes":[{"label":"Queue","id":"q","child":{"kind":"sketch","title":"Backlog","ink":[{"op":"path","points":[0,6,20,8,99,39],"color":"mint"}],"nodes":[{"id":"max","x":4,"y":1,"label":"Peak","detail":"Peak load at noon"}]}}]}`
	var calls int
	got := mcpExchange(t, "Codex", func(q Request) Response {
		calls++
		switch q.Op {
		case "draw":
			if q.Board == nil || q.Board.ID != "system-1" {
				t.Fatal("wrong board")
			}
			if calls == 1 {
				n := q.Board.Nodes[0].Child.Nodes[0].Child
				if n.Ink[0].Color != "mint" || n.Nodes[0].ID != "max" {
					t.Fatal("lost sketch")
				}
			} else if len(q.Board.Ink) != 1 || len(q.Board.Nodes) > 0 {
				t.Fatal("shape-only sketch corrupted")
			}
			return Response{OK: true, Visible: true}
		case "status":
			if q.ID != "system-1" {
				t.Fatal("board id absent")
			}
			return Response{OK: true, Visible: true, Selection: []string{"worker", "q", "max"}}
		}
		t.Fatal("unexpected command")
		return Response{}
	}, mcpInitLine,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"deck_draw","arguments":{"id":"system-1","kind":"system","title":"API","nodes":[{"label":"Worker","id":"worker","child":`+child+`}]}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"deck_status","arguments":{"id":"system-1"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"deck_draw","arguments":{"id":"system-1","kind":"sketch","title":"Watch","ink":[{"op":"circle","points":[20,30,8]}]}}}`)
	if len(got) != 4 || calls != 3 {
		t.Fatalf("lost request: %d calls, %d replies", calls, len(got))
	}
	if got[2].Result.IsError || !strings.Contains(got[2].Result.Content[0].Text, `"selection":["worker","q","max"]`) {
		t.Fatalf("lost inspection path: %+v", got[2])
	}
}

func TestEaselMCPBoundedSchema(t *testing.T) {
	draw := mcpTools()[1]["inputSchema"].(mcpObject)
	for level := 1; level <= 3; level++ {
		props := draw["properties"].(mcpObject)
		if props["ink"] == nil || (level == 1) != (props["purpose"] != nil) || (level == 1) != (props["id"] != nil) || props["source"] != nil {
			t.Fatalf("invalid level %d", level)
		}
		mark := props["ink"].(mcpObject)["items"].(mcpObject)["properties"].(mcpObject)
		ops := mark["op"].(mcpObject)["enum"].([]string)
		if mark["width"] == nil || mark["color"].(mcpObject)["pattern"] != sketchColorPattern {
			t.Fatal("missing custom stroke or color")
		}
		for _, op := range []string{"arc", "polygon", "curve", "value"} {
			if !slices.Contains(ops, op) {
				t.Fatalf("drawing op %s missing at level %d", op, level)
			}
		}
		nodes := props["nodes"].(mcpObject)["items"].(mcpObject)["properties"].(mcpObject)
		child, ok := nodes["child"].(mcpObject)
		if ok != (level < 3) {
			t.Fatalf("invalid child at level %d", level)
		}
		draw = child
	}
}

func TestEaselMCPFollowPatch(t *testing.T) {
	b := sampleEaselBoard("api")
	b.Nodes[0].ID = "build"
	b.Nodes[0].Detail = "Retained"
	var store Store
	entry, _, err := store.Put("Claude", b, time.Unix(1, 0), "")
	if err != nil {
		t.Fatal(err)
	}
	got := mcpExchange(t, "Claude", func(q Request) Response {
		if q.ID != "api" || q.Source != "Claude" {
			t.Error("missing scoped identity", q)
		}
		switch q.Op {
		case "patch":
			if q.Patch == nil || q.Patch.Revision != 1 || q.Patch.Detail != nil {
				t.Error("incomplete patch", q)
				return Response{}
			}
			updated, err := Apply(entry, *q.Patch)
			if err != nil || updated.Nodes[0].Detail != "Retained" || updated.Nodes[0].Child == nil || updated.Nodes[0].State != "done" {
				t.Error("wrong patch", err)
			}
			return Response{OK: true, Revision: 2, Cursor: 21}
		case "follow":
			if q.Seconds != 8 || q.After != 21 {
				t.Errorf("wrong wait %+v", q)
			}
			return Response{OK: true, Changed: true, Selection: []string{"build"}, Cursor: 22}
		}
		t.Error("unexpected command")
		return Response{}
	}, mcpInitLine,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"deck_patch","arguments":{"id":"api","revision":1,"path":["build"],"state":"done","child":{"kind":"list","title":"Details","nodes":[{"label":"Cache"}]}}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"deck_follow","arguments":{"id":"api","after":21}}}`)
	if len(got) != 3 || got[1].Result.IsError || got[2].Result.IsError || !strings.Contains(got[2].Result.Content[0].Text, `"cursor":22`) {
		t.Fatal(got)
	}
}

func TestEaselMCPFollowCancellation(t *testing.T) {
	release := make(chan struct{})
	got := mcpExchange(t, "Codex", func(q Request) Response {
		switch q.Op {
		case "follow":
			if q.Seconds != 15 || q.After != 0 {
				t.Errorf("wrong explicit wait %+v", q)
			}
			select {
			case <-release:
			case <-time.After(time.Second):
				t.Error("follow blocked later request")
			}
		case "status":
			close(release)
		default:
			t.Error("unexpected command")
		}
		return Response{OK: true}
	}, mcpInitLine,
		`{"jsonrpc":"2.0","id":"wait","method":"tools/call","params":{"name":"deck_follow","arguments":{"id":"abc","after":0,"seconds":15}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"deck_follow","arguments":{"id":"abc","after":1}}}`,
		`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":"wait"}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"deck_status"}}`)
	if len(got) != 3 || !got[1].Result.IsError || string(got[2].ID) != "3" || got[2].Result.IsError {
		t.Fatalf("cancelled or overlapping follow leaked %+v", got)
	}
}

func TestEaselMCPTraceAndEvidence(t *testing.T) {
	const metric = `{"profile":"sandbox","region":"us-west-2","namespace":"AWS/Lambda","name":"Errors","stat":"Sum","dimensions":{"FunctionName":"worker"}}`
	const sample = `{"values":[2,4.5,1],"unit":"ms","at":"2026-12-13T04:00:00Z","label":"Latency"}`
	var history Store
	var entry Entry
	calls := 0
	replies := mcpExchange(t, "Codex", func(q Request) Response {
		calls++
		var b Board
		switch q.Op {
		case "draw":
			b = *q.Board
		case "patch":
			if q.ID != "writes" || q.Patch == nil {
				t.Fatal("missing target")
			}
			var err error
			b, err = Apply(entry, *q.Patch)
			if err != nil {
				t.Fatal(err)
			}
		default:
			t.Fatal("unexpected external request")
		}
		var err error
		entry, _, err = history.Put(q.Source, b, time.Unix(int64(calls), 0), "")
		if err != nil {
			t.Fatal(err)
		}
		inner := entry.Nodes[1].Child
		n := inner.Nodes[0]
		switch calls {
		case 1:
			if len(entry.Trace) != 2 || len(inner.Trace) != 2 || n.Value != "12 ms" || entry.Nodes[0].Metric.Dimensions["FunctionName"] != "worker" {
				t.Fatal("missing evidence or highlight")
			}
		case 2:
			if len(entry.Trace) != 1 || entry.Trace[0] != "db" || len(inner.Trace) != 2 {
				t.Fatal("wrong root trace")
			}
		case 3:
			if len(inner.Trace) != 0 || len(entry.Trace) != 1 {
				t.Fatal("did not clear only the child trace")
			}
		case 4:
			if n.Sample == nil || n.Sample.Values[1] != 4.5 || n.Sample.Label != "Latency" || n.Value != "" || n.Metric != nil {
				t.Fatal("sample patch corrupted")
			}
		case 5:
			if n.Metric == nil || n.Metric.Stat != "Sum" || n.Sample != nil {
				t.Fatal("metric patch corrupted")
			}
		case 6:
			if n.Value != "25 ms" || n.Metric != nil {
				t.Fatal("value patch corrupted")
			}
		}
		return Response{OK: true, Revision: entry.Revision}
	}, mcpInitLine,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"deck_draw","arguments":{"id":"writes","title":"Write path","kind":"system","purpose":"Which stage takes longer?","trace":["fn","db"],"nodes":[{"id":"fn","label":"Worker","metric":`+metric+`},{"id":"db","label":"Database","child":{"title":"Storage","kind":"flow","trace":["read","flush"],"nodes":[{"id":"read","label":"Read","value":"12 ms"},{"id":"flush","label":"Flush","sample":`+sample+`}]}}]}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"deck_patch","arguments":{"id":"writes","path":[],"trace":["db"]}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"deck_patch","arguments":{"id":"writes","path":["db"],"trace":[]}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"deck_patch","arguments":{"id":"writes","path":["db","read"],"sample":`+sample+`}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"deck_patch","arguments":{"id":"writes","path":["db","read"],"metric":`+metric+`}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"deck_patch","arguments":{"id":"writes","path":["db","read"],"value":"25 ms"}}}`)
	if len(replies) != 7 || calls != 6 {
		t.Fatalf("got %d replies, %d commands", len(replies), calls)
	}
}

func TestEaselMCPEvidenceBounds(t *testing.T) {
	lines := []string{mcpInitLine}
	for i, args := range []string{
		`"path":[],"trace":["x"],"state":"done"`,
		`"trace":[]`,
		`"path":["a","b","c"],"trace":["x"]`,
		`"path":[],"trace":["a","b","c","d","e","f","g","h","i","j","k"]`,
		`"path":["a"],"value":"1234567890123"`,
		`"path":["a"],"value":"1 ms","sample":{"at":"2026-12-13T04:00:00Z","values":[1]}`,
		`"path":["a"],"sample":{"at":"2026-12-13T04:00:00-08:00","values":[1]}`,
		`"path":["a"],"sample":{"at":"2026-12-13T04:00:00Z","values":[1,null,2]}`,
		`"path":["a"],"metric":{"profile":"sandbox","region":"us-west-2","namespace":"AWS/Lambda","name":"Errors","stat":"unknown"}`,
		`"path":["a"],"metric":{"profile":"sandbox","region":"us-west-2","namespace":"AWS/Lambda","name":"Errors","stat":"Sum","dimensions":{"Work":2}}`,
	} {
		lines = append(lines, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":"deck_patch","arguments":{"id":"trace",%s}}}`, i, args))
	}
	replies := mcpExchange(t, "Claude", func(q Request) Response { t.Fatalf("unsafe evidence passed to IPC %+v", q); return Response{} }, lines...)
	for i, r := range replies[1:] {
		if !r.Result.IsError {
			t.Errorf("patch %d unexpectedly accepted", i)
		}
	}
}

func TestEaselMCPSerializedMetricSchema(t *testing.T) {
	raw, err := json.Marshal(mcpTools())
	if err != nil {
		t.Fatal(err)
	}
	var decoded []mcpObject
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	root := decoded[1]["inputSchema"].(mcpObject)["properties"].(mcpObject)
	nodes := root["nodes"].(mcpObject)["items"].(mcpObject)["properties"].(mcpObject)
	patch := decoded[2]["inputSchema"].(mcpObject)["properties"].(mcpObject)
	for _, fields := range []mcpObject{nodes, patch} {
		dims := fields["metric"].(mcpObject)["properties"].(mcpObject)["dimensions"].(mcpObject)
		if dims["type"] != "object" || dims["properties"] == nil || dims["additionalProperties"].(mcpObject)["type"] != "string" || dims["maxProperties"] != float64(10) {
			t.Fatal("missing typed dimensions map", dims)
		}
		if fields["value"] == nil || fields["sample"] == nil {
			t.Fatal("missing evidence alternatives")
		}
	}
	if root["trace"] == nil || patch["trace"] == nil {
		t.Fatal("missing trace fields")
	}
	t.Logf("%d bytes in local tool catalog", len(raw))
}

func TestEaselMCPFirstTurnGuidance(t *testing.T) {
	for _, client := range []struct{ source, handshake, list string }{
		{"ChatGPT", mcpInitLine, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`},
		{"Claude", `{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{` + mcpMeta + `}}`, `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{` + mcpMeta + `}}`},
	} {
		t.Run(client.source, func(t *testing.T) {
			got := mcpExchange(t, client.source, func(Request) Response {
				t.Fatal("discovery contacted the deck")
				return Response{}
			}, client.handshake, client.list)
			if len(got) != 2 || len(got[1].Result.Tools) != 5 {
				t.Fatal("missing tool catalog")
			}
			guide := got[0].Result.Instructions
			if len(strings.Fields(guide)) > 110 {
				t.Error("keep the first-turn guidance brief")
			}
			for _, phrase := range []string{"deck_draw", "multi-step", "ordered steps", "plan", "current step active", "deck_patch", "same ID", "only on request", "reasoning", "sensitive data"} {
				if !strings.Contains(guide, phrase) {
					t.Errorf("missing first-turn guidance for %q", phrase)
				}
			}
			tools := got[1].Result.Tools
			if !strings.Contains(tools[1].Description, "plan") || !strings.Contains(tools[2].Description, "deck_draw once") {
				t.Error("clients reading tools alone should find the plan and redraw guidance")
			}
		})
	}
}

func TestEaselMCPExampleIsDisplayable(t *testing.T) {
	_, raw, found := strings.Cut(mcpDrawDescription, "Example ")
	if !found {
		t.Fatal("missing draw example")
	}
	sent := false
	replies := mcpExchange(t, "Codex", func(q Request) Response {
		sent = true
		b, err := Validate(*q.Board)
		if err != nil {
			t.Fatal(err)
		}
		if why := ManualReason(b); why != "" {
			t.Fatal(why)
		}
		active := 0
		for _, node := range b.Nodes {
			if node.State == "active" {
				active++
			}
		}
		if b.Kind != "plan" || active != 1 {
			t.Fatal("the example should teach a plan with one current step")
		}
		return Response{OK: true}
	}, mcpInitLine, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"deck_draw","arguments":`+raw+`}}`)
	if !sent || len(replies) != 2 || replies[1].Result.IsError {
		t.Fatal("invalid published example")
	}
}

func TestEaselChatGPTLocalHandshake(t *testing.T) {
	got := mcpExchange(t, "ChatGPT", func(q Request) Response { return Response{OK: true, Ready: true} },
		`{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{`+mcpMeta+`}}`,
		`{"jsonrpc":"2.0","id":2,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1.0"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/list"}`)
	if len(got) != 3 || got[0].Error.Code != -32601 || got[1].Error.Code != 0 || len(got[2].Result.Tools) != 5 {
		t.Fatal("desktop fallback handshake failed")
	}
}
