package easel

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"
)

// A client owns one stdio process. Its source comes from the command line.
// Chat text and account credentials are never needed on this channel.
const mcpPrivacy = "Keep reasoning, secrets, raw logs, customer identifiers and sensitive data private. "

const mcpInstructions = "Check deck_status unless a current hook says ready. For multi-step work or advice with ordered steps, call deck_draw before answering. Start a plan with only the current step active. " +
	"Draw explanations, flowcharts, dependencies, comparisons and changing evidence. Use sketch for bespoke visuals with live labels and tappable details. Skip trivial or duplicate updates. " +
	"At milestones keep IDs and purpose stable. Use deck_patch for one change or redraw once with the same ID for multiple nodes. Clear only on request. " +
	mcpPrivacy + "Taps only navigate. Keep answering in chat."

const mcpDrawDescription = "Draw early. Use plan for multi-step work with one active step. Use flow for decisions, system for dependencies, list for choices. For spatial ideas compose your own sketch. Layer ink back to front. Put tap targets on key cells. " + SceneGuide +
	" Aim for 2–6 distinct short labels and put details behind taps. Reuse board and node IDs. Show verified values or timestamped samples from authorized queries without polling again. " +
	mcpPrivacy + `Example {"id":"migration-7","title":"Schema migration","kind":"plan","purpose":"Which migration step is underway?","nodes":[{"id":"copy","label":"Back up","state":"active"},{"id":"move","label":"Migrate"},{"id":"check","label":"Verify"}]}`

const mcpInkDescription = "Sketch canvas x=0..99, y=0..39. Key centers at x=10/30/50/70/90, y=10/30. Layer up to 64 marks, 256 path vertices. " +
	"Line, arrow, rect (outline) and box (fill) take [x1,y1,x2,y2]. Path and filled polygon take 2–32 or 3–32 x,y pairs. Curve uses [x1,y1,cx1,cy1,cx2,cy2,x2,y2]. " +
	"Circle and dot take [x,y,radius] with radius 1–50. Arc adds start (0–359) and sweep (1–360) in degrees clockwise from right. Use width 1–6 on strokes and named or #RRGGBB colors. " +
	"For text, badge, station, glyph or value use [x,y]. Put the caption, icon name or local node id in text. A value mark follows the node's reading on every update. Give each sketch node x=0..4,y=0..1 and child or detail for a tap."

const (
	mcpModern        = "2026-07-28"
	mcpLegacy        = "2025-11-25"
	mcpVersionKey    = "io.modelcontextprotocol/protocolVersion"
	mcpClientCapsKey = "io.modelcontextprotocol/clientCapabilities"
)

type mcpObject = map[string]any

var mcpStats = []string{"Average", "Sum", "Minimum", "Maximum", "SampleCount"}

func mcpTools() []mcpObject {
	object := func(properties mcpObject, required ...string) mcpObject {
		schema := mcpObject{"type": "object", "properties": properties, "additionalProperties": false}
		if len(required) > 0 {
			schema["required"] = required
		}
		return schema
	}
	id := mcpObject{"type": "string", "pattern": "^[a-zA-Z0-9_-]{1,40}$", "description": "Stable, thread-specific board id. Reuse it for updates. Avoid personal names or ticket text."}
	nodeID := mcpObject{"type": "string", "pattern": "^[a-zA-Z0-9_-]{1,20}$"}
	sample := object(mcpObject{
		"values": mcpObject{"type": "array", "minItems": 1, "maxItems": 30, "items": mcpObject{"type": "number"}},
		"unit":   mcpObject{"type": "string", "maxLength": 8},
		"at":     mcpObject{"type": "string", "format": "date-time", "description": "RFC 3339 in UTC, ending in Z."},
		"label":  mcpObject{"type": "string", "maxLength": 16},
	}, "values", "at")
	sample["description"] = "Readings from an authorized query. No second poll or approval."
	metricField := mcpObject{"type": "string", "minLength": 1}
	metric := object(mcpObject{
		"profile": metricField, "region": metricField, "namespace": metricField, "name": metricField,
		"stat": mcpObject{"type": "string", "enum": mcpStats},
		// Map keys are CloudWatch dimension names. Keep an explicit object
		// shape for clients that require properties on every object.
		"dimensions": mcpObject{
			"type": "object", "properties": mcpObject{}, "additionalProperties": metricField,
			"maxProperties": 10, "description": "Up to 10 dimension names mapped to non-sensitive string values.",
		},
	}, "profile", "region", "namespace", "name", "stat")
	metric["description"] = "CloudWatch source. Initially available. Fetching starts only on explicit deck activation and expires after 15 minutes."
	node := mcpObject{
		"value":  mcpObject{"type": "string", "maxLength": 12, "description": "Verified reading with units, e.g. 24 ms. Supply only one of value, sample or metric."},
		"sample": sample,
		"metric": metric,
		"id":     nodeID,
		"label":  mcpObject{"type": "string", "minLength": 1, "maxLength": 22, "description": "One or two words, ideally 14 characters or fewer."},
		"detail": mcpObject{"type": "string", "maxLength": 180, "description": "One line of detail for a leaf."},
		"state":  mcpObject{"type": "string", "enum": []string{"idle", "active", "done", "blocked", "warning"}},
		"icon":   mcpObject{"type": "string", "enum": iconNames},
		"x":      mcpObject{"type": "integer", "minimum": 0, "maximum": 4},
		"y":      mcpObject{"type": "integer", "minimum": 0, "maximum": 1},
	}
	edge := object(mcpObject{
		"from": nodeID, "to": nodeID,
		"label": mcpObject{"type": "string", "maxLength": 8, "description": "Short branch label, e.g. yes or retry."},
	}, "from", "to")
	mark := object(mcpObject{
		"op":     mcpObject{"type": "string", "enum": []string{"line", "arrow", "rect", "box", "circle", "dot", "text", "path", "glyph", "badge", "station", "polygon", "curve", "arc", "value"}},
		"points": mcpObject{"type": "array", "minItems": 2, "maxItems": 64, "items": mcpObject{"type": "integer", "minimum": 0, "maximum": 360}},
		"color":  mcpObject{"type": "string", "pattern": sketchColorPattern},
		"width":  mcpObject{"type": "integer", "minimum": 1, "maximum": 6},
		"text":   mcpObject{"type": "string", "maxLength": 24},
	}, "op", "points")
	// Build a finite schema inside out. Neither self-referencing $refs nor
	// arbitrary child payloads are required in the host's tool converter.
	var draw, child mcpObject
	for level := 3; level > 0; level-- {
		fields := maps.Clone(node)
		if draw != nil {
			fields["child"] = draw
		}
		panel := mcpObject{
			"trace": mcpObject{"type": "array", "minItems": 1, "maxItems": 10, "items": nodeID, "description": "Node IDs in directed order to highlight in this diagram."},
			"title": mcpObject{"type": "string", "minLength": 1, "maxLength": 28},
			"kind":  mcpObject{"type": "string", "enum": sceneKinds, "description": "Use plan for ordered steps. Omit for automatic scene selection."},
			"nodes": mcpObject{"type": "array", "maxItems": 10, "items": object(fields, "label"), "description": "IDs default to strings 1, 2, etc. Sketches require a unique key cell x,y per node. Omit coordinates for automatic layout."},
			"edges": mcpObject{"type": "array", "maxItems": 14, "items": edge, "description": "Directed links. Include all links for branches."},
			"ink":   mcpObject{"type": "array", "minItems": 1, "maxItems": 64, "items": mark},
		}
		if level == 1 {
			child = draw
			panel["id"] = id
			panel["purpose"] = mcpObject{"type": "string", "minLength": 1, "maxLength": 80, "description": "Required for automatic display. Keep one stable question per topic, at least three words. Put changing totals in node values."}
			panel["ink"].(mcpObject)["description"] = mcpInkDescription
			panel["preview"] = mcpObject{"type": "boolean", "description": "True returns an offline 72 px/key PNG without publishing. Optional for unusual sketches. Omit for a normal draw."}
			draw = object(panel, "id", "title")
		} else {
			draw = object(panel, "title")
			draw["description"] = "A tap opens this prebuilt diagram. Keep node IDs stable when updating."
		}
	}
	patch := object(mcpObject{
		"id": id, "path": mcpObject{"type": "array", "minItems": 0, "maxItems": 3, "items": nodeID},
		"value": node["value"], "metric": metric, "sample": sample,
		"trace":    mcpObject{"type": "array", "minItems": 0, "maxItems": 10, "items": nodeID, "description": "Replace the panel’s highlighted route. An empty array clears it."},
		"revision": mcpObject{"type": "integer", "minimum": 0},
		"label":    node["label"], "detail": node["detail"], "state": node["state"], "icon": node["icon"], "child": child,
	}, "id", "path")
	follow := object(mcpObject{
		"id": id, "after": mcpObject{"type": "integer", "minimum": 0},
		"seconds": mcpObject{"type": "integer", "minimum": 1, "maximum": 15, "default": 8},
	}, "id", "after")
	tool := func(name, title, description string, input mcpObject, readOnly, destructive bool) mcpObject {
		return mcpObject{
			"name": name, "title": title, "description": description, "inputSchema": input,
			"annotations": mcpObject{"readOnlyHint": readOnly, "destructiveHint": destructive, "openWorldHint": false},
		}
	}
	return []mcpObject{
		tool("deck_status", "Check Stream Deck", "Check readiness unless a current hook says ready. When ready, draw the plan or visual explanation now. During calls drawings update only in the library. Check visible before saying a drawing is on screen. Supply your board ID to read visibility and selection. If unavailable, continue in chat without polling.", object(mcpObject{"id": id}), true, false),
		tool("deck_draw", "Draw on Stream Deck", mcpDrawDescription, draw, false, false),
		tool("deck_patch", "Update a node or trace", "At a milestone update one node in place using its path of 1–3 IDs. For multiple nodes call deck_draw once with the same ID and purpose. Send only changes and the last revision. Use one of value, sample or metric. Strip customer identifiers. For trace alone use the panel path, e.g. [] for root or [\"service\"] for its child. An empty trace clears highlighting.", patch, false, false),
		tool("deck_follow", "Follow a deck selection", "Only for an interactive walkthrough. Wait once for a user selection on your own board. Set after to the cursor from deck_status or deck_draw. Inspect changed and selection, then explain or expand the chosen node. Stop on timeout. No polling loop.", follow, true, false),
		tool("deck_clear", "Clear one drawing", "Remove a specific board you drew, only on request. Do not clear boards belonging to other chats.", object(mcpObject{"id": id}, "id"), false, true),
	}
}

type mcpRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type mcpParams struct {
	Protocol string                     `json:"protocolVersion"`
	Meta     map[string]json.RawMessage `json:"_meta"`
	Name     string                     `json:"name"`
	Args     json.RawMessage            `json:"arguments"`
}

type mcpSession struct {
	source      string
	preview     PreviewFunc
	send        func(Request) Response
	initialized bool
	writer      *json.Encoder
	mu          sync.Mutex
	writeErr    error
	pending     string
	cancelled   bool
	waits       sync.WaitGroup
}

// A follow can wait up to 15 seconds. Leave the reader free to process a
// selection cancellation, ping or new drawing. Only one waiter is retained.
// A cancelled request occupies its slot until the bounded local read returns.
func (s *mcpSession) startFollow(id json.RawMessage, run func() mcpObject) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending != "" {
		return false
	}
	s.pending, s.cancelled = string(id), false
	s.waits.Add(1)
	go func() {
		defer s.waits.Done()
		result := run()
		s.mu.Lock()
		defer s.mu.Unlock()
		if !s.cancelled && s.writeErr == nil {
			s.writeErr = s.writer.Encode(result)
		}
		s.pending = ""
	}()
	return true
}

func (s *mcpSession) write(reply mcpObject) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if reply != nil && s.writeErr == nil {
		s.writeErr = s.writer.Encode(reply)
	}
	return s.writeErr
}

// ServeMCP accepts one JSON-RPC message per line. Writes run serially to
// preserve update ordering. A bounded follow can read concurrently with them.
// Only JSON-RPC reaches stdout, including when the deck is unplugged.
func ServeMCP(in io.Reader, out io.Writer, source string, send func(Request) Response) error {
	return ServeWithPreview(in, out, source, send, nil)
}

type PreviewFunc func(Board) ([]byte, string, error)

func ServeWithPreview(in io.Reader, out io.Writer, source string, send func(Request) Response, preview PreviewFunc) error {
	if !SourceOK(source) || send == nil {
		return errors.New("invalid easel client configuration")
	}
	s := mcpSession{source: source, send: send, preview: preview, writer: json.NewEncoder(out)}
	reader := bufio.NewReaderSize(in, 2*MaxMessage)
	for {
		raw, err := reader.ReadSlice('\n')
		if err == bufio.ErrBufferFull {
			// Drain one oversize line without retaining it or mistaking its
			// tail for another request.
			for err == bufio.ErrBufferFull {
				_, err = reader.ReadSlice('\n')
			}
			raw = nil
		} else if err == io.EOF && len(raw) == 0 {
			break
		}
		if err != nil && err != io.EOF {
			s.waits.Wait()
			return err
		}
		if err := s.write(s.handle(raw)); err != nil {
			s.waits.Wait()
			return err
		}
		if err == io.EOF {
			break
		}
	}
	s.waits.Wait()
	return s.write(nil)
}

func (s *mcpSession) handle(raw []byte) mcpObject {
	var q mcpRequest
	fail := func(code int, msg string) mcpObject {
		return mcpObject{"jsonrpc": "2.0", "id": q.ID, "error": mcpObject{"code": code, "message": msg}}
	}
	if !utf8.Valid(raw) || !json.Valid(raw) {
		return fail(-32700, "Malformed or oversized JSON-RPC message")
	}
	if json.Unmarshal(raw, &q) != nil || q.JSONRPC != "2.0" || q.Method == "" {
		q.ID = nil
		return fail(-32600, "Invalid JSON-RPC request")
	}
	// Notifications never invoke tools or get responses.
	if len(q.ID) == 0 {
		if q.Method == "notifications/cancelled" {
			var cancel struct {
				RequestID json.RawMessage `json:"requestId"`
			}
			if json.Unmarshal(q.Params, &cancel) == nil {
				s.mu.Lock()
				if s.pending == string(cancel.RequestID) {
					s.cancelled = true
				}
				s.mu.Unlock()
			}
		}
		return nil
	}
	// Valid JSON restricted to a string or an integer. Preserve the original
	// numeric representation, including IDs larger than a float can hold.
	if q.ID[0] != '"' && len(bytes.Trim(q.ID, "-0123456789")) != 0 {
		q.ID = nil
		return fail(-32600, "Request id must be an integer or string")
	}
	var p mcpParams
	if len(q.Params) > 0 && (q.Params[0] != '{' || json.Unmarshal(q.Params, &p) != nil) {
		return fail(-32602, "Expected an object of request parameters")
	}

	// Legacy clients negotiate once. Modern requests are independent even
	// if a legacy handshake happened earlier on this connection.
	server := mcpObject{"name": "deckd-easel", "version": "1.0.0"}
	caps := mcpObject{"tools": mcpObject{}}
	versions := []string{mcpModern, mcpLegacy, "2025-06-18", "2025-03-26", "2024-11-05"}
	version, modern := p.Meta[mcpVersionKey]
	if modern {
		var v string
		cc := p.Meta[mcpClientCapsKey]
		if json.Unmarshal(version, &v) != nil || v == "" || len(cc) == 0 || cc[0] != '{' {
			return fail(-32602, "Expected protocolVersion and clientCapabilities in MCP request metadata")
		}
		if v != mcpModern {
			r := fail(-32022, "Unsupported protocol version")
			r["error"].(mcpObject)["data"] = mcpObject{"requested": v, "supported": versions}
			return r
		}
	}
	result := func(data mcpObject) mcpObject {
		if modern {
			data["resultType"] = "complete"
			data["_meta"] = mcpObject{"io.modelcontextprotocol/serverInfo": server}
		}
		return mcpObject{"jsonrpc": "2.0", "id": q.ID, "result": data}
	}
	switch q.Method {
	case "initialize":
		if modern || p.Protocol == "" {
			return fail(-32602, "Use initialize with a legacy protocolVersion or use server/discover")
		}
		chosen := mcpLegacy
		for _, v := range versions[1:] {
			if p.Protocol == v {
				chosen = v
			}
		}
		s.initialized = true
		return result(mcpObject{"protocolVersion": chosen, "serverInfo": server, "capabilities": caps, "instructions": mcpInstructions})
	case "server/discover":
		if !modern {
			return fail(-32602, "Missing per-request MCP metadata")
		}
		// The bundled ChatGPT desktop/Codex host (CLI 0.177) probes
		// server/discover but cannot decode its response. A standard
		// method-not-found reply negotiates its supported initialize path.
		if s.source == "ChatGPT" {
			return fail(-32601, "Use initialize on this stdio endpoint")
		}
		return result(mcpObject{"supportedVersions": versions, "capabilities": caps, "instructions": mcpInstructions})
	case "ping":
		return result(mcpObject{})
	case "tools/list", "tools/call":
		if !modern && !s.initialized {
			return fail(-32602, "Send initialize first or provide per-request MCP metadata")
		}
		if q.Method == "tools/list" {
			return result(mcpObject{"tools": mcpTools()})
		}
		switch p.Name {
		case "deck_follow":
			if !s.startFollow(q.ID, func() mcpObject { return result(s.call(p)) }) {
				return result(mcpContent("A single follow is already pending", true))
			}
			return nil
		case "deck_status", "deck_draw", "deck_clear", "deck_patch":
			return result(s.call(p))
		default:
			return fail(-32602, "Unknown easel tool")
		}
	default:
		return fail(-32601, "Method not found")
	}
}

func mcpContent(text string, bad bool) mcpObject {
	return mcpObject{"content": []mcpObject{{"type": "text", "text": text}}, "isError": bad}
}

func (s *mcpSession) call(p mcpParams) mcpObject {
	if len(p.Args) == 0 {
		p.Args = json.RawMessage("{}")
	}
	if p.Args[0] != '{' {
		return mcpContent("Tool arguments must be an object", true)
	}
	q := Request{Source: s.source}
	switch p.Name {
	case "deck_status":
		var args struct {
			ID json.RawMessage `json:"id"`
		}
		if Decode(p.Args, &args) != nil || len(args.ID) > 0 && (json.Unmarshal(args.ID, &q.ID) != nil || !ValidID(q.ID)) {
			return mcpContent("Omit arguments or supply only the id of your own board", true)
		}
		q.Op = "status"
	case "deck_follow":
		var args struct {
			ID      string `json:"id"`
			After   *int   `json:"after"`
			Seconds int    `json:"seconds"`
		}
		args.Seconds = 8
		if Decode(p.Args, &args) != nil || !ValidID(args.ID) || args.After == nil || *args.After < 0 || args.Seconds < 1 || args.Seconds > 15 {
			return mcpContent("Supply your board id, a nonnegative after cursor and optional seconds from 1 to 15", true)
		}
		q.Op, q.ID, q.After, q.Seconds = "follow", args.ID, *args.After, args.Seconds
	case "deck_patch":
		var args struct {
			ID string `json:"id"`
			Patch
		}
		if Decode(p.Args, &args) != nil || !ValidID(args.ID) || args.Path == nil || len(args.Path) > 3 || args.Revision < 0 {
			return mcpContent("Supply board id, explicit path, optional revision and changed fields", true)
		}
		for _, id := range args.Path {
			if !ValidID(id) || len(id) > 20 {
				return mcpContent("Each path element must be a node id with 1–20 characters", true)
			}
		}
		fields := args.Label != nil || args.State != nil || args.Icon != nil || args.Detail != nil || args.Child != nil || args.Value != nil || args.Metric != nil || args.Sample != nil
		if args.Trace != nil {
			if fields || len(args.Path) > 2 || len(*args.Trace) > 10 {
				return mcpContent("Edit the panel trace alone. Give its path ([] for root) and up to 10 route ids.", true)
			}
			for _, id := range *args.Trace {
				if !ValidID(id) || len(id) > 20 {
					return mcpContent("Use node ids of 1–20 characters in trace", true)
				}
			}
		} else if !fields || len(args.Path) == 0 {
			return mcpContent("Choose a node and at least one changed field", true)
		}
		if args.Value != nil && (args.Metric != nil || args.Sample != nil || !validText(*args.Value, 12)) || args.Metric != nil && args.Sample != nil {
			return mcpContent("Supply one of value (at most 12 characters), sample or metric", true)
		}
		if err := mcpEvidenceFields(args.Metric, args.Sample, args.Child); err != nil {
			return mcpContent(err.Error(), true)
		}
		q.Op, q.ID, q.Patch = "patch", args.ID, &args.Patch
	case "deck_clear":
		var args struct {
			ID string `json:"id"`
		}
		if Decode(p.Args, &args) != nil || !ValidID(args.ID) {
			return mcpContent("Supply only the board id of 1–40 letters, digits, hyphens or underscores", true)
		}
		q.Op, q.ID = "clear", args.ID
	case "deck_draw":
		// Explicitly omit Source. Neither the client identity nor the
		// transport envelope can be specified in a drawing.
		var args struct {
			ID      string          `json:"id"`
			Purpose json.RawMessage `json:"purpose"`
			Preview bool            `json:"preview"`
			Panel
		}
		if Decode(p.Args, &args) != nil {
			return mcpContent("Check field names and types. Supply id, title, optional kind, purpose and drawing fields nodes, edges, trace or ink. Omit source and action fields.", true)
		}
		b := Board{ID: args.ID, Source: s.source, Kind: args.Kind, Title: args.Title, Nodes: args.Nodes, Edges: args.Edges, Ink: args.Ink, Trace: args.Trace}
		if len(args.Purpose) > 0 && (json.Unmarshal(args.Purpose, &b.Purpose) != nil || !validText(b.Purpose, 80) || strings.TrimSpace(b.Purpose) == "") {
			return mcpContent("Use a short purpose question of 1–80 characters on one line", true)
		}
		if _, err := Validate(b); err != nil {
			return mcpContent(err.Error(), true)
		}
		if err := mcpEvidenceFields(nil, nil, &args.Panel); err != nil {
			return mcpContent(err.Error(), true)
		}
		if args.Preview {
			if s.preview == nil {
				return mcpContent("Preview unavailable on this host", true)
			}
			pic, note, err := s.preview(b)
			if err != nil {
				return mcpContent(err.Error(), true)
			}
			return mcpObject{"content": []mcpObject{{"type": "text", "text": note}, {"type": "image", "mimeType": "image/png", "data": base64.StdEncoding.EncodeToString(pic)}}}
		}
		q.Op, q.Board = "draw", &b
	}
	r := s.send(q)
	text, err := json.Marshal(r)
	if err != nil {
		return mcpContent("Could not encode the local deck response", true)
	}
	return mcpContent(string(text), !r.OK)
}

// The live model rechecks the complete drawing after any patch. Check the
// additional tool constraints here as well, including nested tap targets.
func mcpEvidenceFields(metric *Metric, sample *Sample, panel *Panel) error {
	if metric != nil {
		if !slices.Contains(mcpStats, metric.Stat) || metric.Profile == "" || metric.Region == "" || metric.Namespace == "" || metric.Name == "" || len(metric.Dimensions) > 10 {
			return errors.New("provide a CloudWatch profile, region, namespace, name, supported stat and up to 10 dimensions")
		}
		for k, v := range metric.Dimensions {
			if k == "" || v == "" {
				return errors.New("dimension names and values must be nonempty strings")
			}
		}
	}
	if sample != nil {
		if _, offset := sample.At.Zone(); offset != 0 || sample.At.IsZero() || len(sample.Values) == 0 || len(sample.Values) > 30 {
			return errors.New("supply a UTC timestamp and 1–30 readings")
		}
	}
	if panel != nil {
		if panel.Trace != nil && len(panel.Trace) == 0 {
			return errors.New("omit trace when drawing an unhighlighted panel")
		}
		for _, n := range panel.Nodes {
			if err := mcpEvidenceFields(n.Metric, n.Sample, n.Child); err != nil {
				return err
			}
		}
	}
	return nil
}
