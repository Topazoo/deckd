// Package easel is the small, display-only language shared by local assistants.
// Its data contains no actions, paths, commands, image references or markup.
package easel

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const MaxMessage = 32 << 10

type Sample struct {
	Values []float64 `json:"values"`
	At     time.Time `json:"at"`
	Unit   string    `json:"unit,omitempty"`
	Label  string    `json:"label,omitempty"`
}
type Metric struct {
	Profile    string            `json:"profile"`
	Region     string            `json:"region"`
	Namespace  string            `json:"namespace"`
	Name       string            `json:"name"`
	Stat       string            `json:"stat"`
	Dimensions map[string]string `json:"dimensions,omitempty"`
}
type Reading struct {
	Series Series
	Until  time.Time
}
type Series struct {
	Values []float64
	At     time.Time
	Unit   string
	Status string
}
type Board struct {
	Trace   []string `json:"trace,omitempty"`
	Purpose string   `json:"purpose,omitempty"`
	ID      string   `json:"id"`
	Source  string   `json:"source,omitempty"`
	Title   string   `json:"title"`
	Kind    string   `json:"kind"`
	Nodes   []Node   `json:"nodes,omitempty"`
	Edges   []Edge   `json:"edges,omitempty"`
	Ink     []Mark   `json:"ink,omitempty"`
}
type Mark struct {
	Op     string `json:"op"`
	Points []int  `json:"points"`
	Color  string `json:"color,omitempty"`
	Text   string `json:"text,omitempty"`
	Width  int    `json:"width,omitempty"` // optional stroke, in pixels at the 72px key size
}
type Panel struct {
	Trace []string `json:"trace,omitempty"`
	Title string   `json:"title"`
	Kind  string   `json:"kind"`
	Nodes []Node   `json:"nodes,omitempty"`
	Edges []Edge   `json:"edges,omitempty"`
	Ink   []Mark   `json:"ink,omitempty"`
}

type Node struct {
	Sample *Sample `json:"sample,omitempty"`
	Value  string  `json:"value,omitempty"`
	Metric *Metric `json:"metric,omitempty"`
	Child  *Panel  `json:"child,omitempty"`
	ID     string  `json:"id,omitempty"`
	Label  string  `json:"label"`
	Detail string  `json:"detail,omitempty"`
	State  string  `json:"state,omitempty"`
	Icon   string  `json:"icon,omitempty"`
	X      *int    `json:"x,omitempty"`
	Y      *int    `json:"y,omitempty"`
}
type Edge struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Label string `json:"label,omitempty"`
}
type Patch struct {
	Sample   *Sample   `json:"sample,omitempty"`
	Value    *string   `json:"value,omitempty"`
	Metric   *Metric   `json:"metric,omitempty"`
	Trace    *[]string `json:"trace,omitempty"`
	Path     []string  `json:"path"`
	Revision int       `json:"revision,omitempty"`
	Label    *string   `json:"label,omitempty"`
	State    *string   `json:"state,omitempty"`
	Detail   *string   `json:"detail,omitempty"`
	Icon     *string   `json:"icon,omitempty"`
	Child    *Panel    `json:"child,omitempty"`
}
type Request struct {
	Patch   *Patch `json:"patch,omitempty"`
	After   int    `json:"after,omitempty"`
	Seconds int    `json:"seconds,omitempty"`
	Op      string `json:"op"`
	Source  string `json:"source"`
	ID      string `json:"id,omitempty"`
	Board   *Board `json:"board,omitempty"`
}

// MeetingPriority means the library is writable but the keys belong to a call.
const MeetingPriority = "meeting has priority"

type Response struct {
	Disposition string   `json:"disposition,omitempty"`
	Scene       string   `json:"scene,omitempty"`
	Advice      string   `json:"advice,omitempty"`
	Cursor      int      `json:"cursor,omitempty"`
	Changed     bool     `json:"changed,omitempty"`
	Selection   []string `json:"selection,omitempty"`
	OK          bool     `json:"ok"`
	Error       string   `json:"error,omitempty"`
	Connected   bool     `json:"connected"`
	Ready       bool     `json:"ready"`
	Visible     bool     `json:"visible"`
	Mode        string   `json:"mode,omitempty"`
	Reason      string   `json:"reason,omitempty"`
	ID          string   `json:"id,omitempty"`
	Queued      bool     `json:"queued,omitempty"`
	Revision    int      `json:"revision,omitempty"`
	Columns     int      `json:"columns,omitempty"`
	Rows        int      `json:"rows,omitempty"`
}

// A Snapshot is read under the deck runtime's mutex. Once validated, boards
// and their slices are immutable and may be passed straight to the renderer.
type Entry struct {
	Board
	At       time.Time
	Revision int
	Cursor   int
	LastView string
	Hidden   bool
}
type Snapshot struct {
	CanPoll  bool
	Readings map[string]Reading
	Pinned   string
	Items    []Entry
	Mode     string
}

func (s Snapshot) Find(id string) (Entry, bool) {
	for _, item := range s.Items {
		if item.ID == id {
			return item, true
		}
	}
	return Entry{}, false
}

const ExtKey = "deckEasel"

var extensionSource = regexp.MustCompile(`^ext-[a-z][a-z0-9-]{0,31}$`)

func SourceOK(s string) bool {
	switch s {
	case "Claude", "Codex", "ChatGPT", "Local":
		return true
	}
	return extensionSource.MatchString(s)
}

var slug = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,40}$`)

func ValidID(id string) bool { return slug.MatchString(id) }

func Decode(raw []byte, dst any) error {
	if len(raw) > MaxMessage || !utf8.Valid(raw) {
		return errors.New("invalid or oversized drawing")
	}
	if !oneValue(json.NewDecoder(bytes.NewReader(raw))) {
		return errors.New("use one JSON object with distinct fields and no nulls")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("expected one JSON value")
	}
	return nil
}
func validText(s string, limit int) bool {
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) > limit || credentials.MatchString(s) {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.In(r, unicode.Zl, unicode.Zp) {
			return false
		}
	}
	return true
}
func Validate(b Board) (Board, error) {
	if !ValidID(b.ID) || credentials.MatchString(b.ID) {
		return Board{}, errors.New("id needs 1–40 letters, numbers, hyphens or underscores")
	}
	if !validText(b.Purpose, 80) {
		return Board{}, errors.New("use one purpose of at most 80 characters")
	}
	b.Purpose = strings.TrimSpace(b.Purpose)
	total := 0
	return validatePanel(b, 1, &total)
}
func validatePanel(b Board, depth int, total *int) (Board, error) {
	if depth > 3 {
		return Board{}, errors.New("maximum of three diagram levels")
	}
	*total += len(b.Nodes)
	if *total > 40 {
		return Board{}, errors.New("maximum of 40 nodes across all levels")
	}
	if b.Kind == "" || b.Kind == "auto" {
		b.Kind = autoKind(b)
	}
	switch b.Kind {
	case "sketch":
		if len(b.Ink) < 1 || len(b.Ink) > 64 || len(b.Edges) > 0 {
			return Board{}, errors.New("a sketch needs 1–64 marks and no edges")
		}
		b.Ink = append([]Mark(nil), b.Ink...)
		vertices, costs := 0, 0
		for i, m := range b.Ink {
			costs++
			switch m.Op {
			case "glyph":
				costs += 3
				vertices += 24
			case "badge", "station":
				costs += 2
			}
			if costs > 64 {
				return Board{}, errors.New("use fewer symbols, maximum 64 expanded marks")
			}
			if m.Op == "path" || m.Op == "polygon" || m.Op == "curve" {
				vertices += len(m.Points) / 2
			}
			if vertices > 256 {
				return Board{}, errors.New("use at most 256 path vertices per sketch")
			}
			if !validMark(m) {
				return Board{}, fmt.Errorf("invalid sketch mark %d", i+1)
			}
			b.Ink[i].Points = append([]int(nil), m.Points...)
		}
	case "list", "plan", "flow", "system", "metro", "orbit", "compare", "waterfall", "trend", "skyline", "spotlight":
		if len(b.Ink) > 0 || len(b.Nodes) == 0 {
			return Board{}, errors.New("use 1–10 nodes and reserve ink for sketches")
		}
		if b.Kind == "list" && len(b.Edges) != 0 {
			return Board{}, errors.New("a list has no edges")
		}
	default:
		return Board{}, errors.New("use auto, metro, orbit, spotlight, skyline, waterfall, compare, trend, plan, flow, system, list or sketch")
	}
	if !validText(b.Title, 28) || strings.TrimSpace(b.Title) == "" {
		return Board{}, errors.New("use a one-line title of 1–28 characters")
	}
	b.Title = strings.TrimSpace(b.Title)
	if len(b.Nodes) > 10 || len(b.Edges) > 14 {
		return Board{}, errors.New("use 1–10 nodes and at most 14 edges")
	}
	b.Nodes = append([]Node(nil), b.Nodes...)
	b.Edges = append([]Edge(nil), b.Edges...)
	ids := map[string]bool{}
	explicit := b.Kind == "sketch" || len(b.Nodes) > 0 && b.Nodes[0].X != nil
	var occupied [10]bool
	for i := range b.Nodes {
		n := &b.Nodes[i]
		if c := n.Child; c != nil {
			inner, err := validatePanel(Board{Trace: c.Trace, Title: c.Title, Kind: c.Kind, Nodes: c.Nodes, Edges: c.Edges, Ink: c.Ink}, depth+1, total)
			if err != nil {
				return Board{}, fmt.Errorf("inside node %d: %w", i+1, err)
			}
			n.Child = &Panel{Trace: inner.Trace, Title: inner.Title, Kind: inner.Kind, Nodes: inner.Nodes, Edges: inner.Edges, Ink: inner.Ink}
		}
		if n.ID == "" {
			n.ID = fmt.Sprint(i + 1)
		}
		if !ValidID(n.ID) || credentials.MatchString(n.ID) || len(n.ID) > 20 || ids[n.ID] {
			return Board{}, fmt.Errorf("node %d needs a unique short id", i+1)
		}
		ids[n.ID] = true
		if !validText(n.Label, 22) || strings.TrimSpace(n.Label) == "" || !validText(n.Detail, 180) {
			return Board{}, fmt.Errorf("node %d needs a 1–22 character label and at most 180 detail characters on one line", i+1)
		}
		n.Label = strings.TrimSpace(n.Label)
		if !validText(n.Value, 12) || n.Metric != nil && n.Value != "" {
			return Board{}, fmt.Errorf("node %d needs one value up to 12 characters or a metric", i+1)
		}
		if sample := n.Sample; sample != nil {
			if n.Value != "" || n.Metric != nil || sample.At.IsZero() || !validText(sample.Unit, 8) || !validText(sample.Label, 16) || len(sample.Values) == 0 || len(sample.Values) > 30 {
				return Board{}, errors.New("provide one timestamped sample of 1–30 numbers without a separate metric or value")
			}
			for _, v := range sample.Values {
				if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > 1e20 {
					return Board{}, errors.New("invalid sample value")
				}
			}
			copy := *sample
			copy.Values = append([]float64(nil), sample.Values...)
			n.Sample = &copy
		}
		if m := n.Metric; m != nil {
			if m.Profile == "" || m.Region == "" || m.Namespace == "" || m.Name == "" || m.Stat == "" || len(m.Dimensions) > 10 {
				return Board{}, errors.New("invalid metric fields")
			}
			for key, value := range m.Dimensions {
				if credentials.MatchString(key) || credentials.MatchString(value) {
					return Board{}, errors.New("omit secrets and links")
				}
			}
			copy := *m
			copy.Dimensions = maps.Clone(m.Dimensions)
			n.Metric = &copy
		}
		switch n.State {
		case "":
			n.State = "idle"
		case "idle", "active", "done", "blocked", "warning":
		default:
			return Board{}, fmt.Errorf("unknown state on node %d", i+1)
		}
		if !validIcon(n.Icon) {
			return Board{}, fmt.Errorf("unknown icon on node %d", i+1)
		}
		if (n.X != nil) != explicit || (n.Y != nil) != explicit {
			return Board{}, errors.New("supply x and y for every node or omit both")
		}
		if explicit {
			x, y := *n.X, *n.Y
			if x < 0 || x >= 5 || y < 0 || y >= 2 || occupied[y*5+x] {
				return Board{}, fmt.Errorf("node %d needs a distinct cell at x=0..4, y=0..1", i+1)
			}
			n.X, n.Y = &x, &y
			occupied[y*5+x] = true
		}
	}
	for i, m := range b.Ink {
		if m.Op == "value" && !ids[m.Text] {
			return Board{}, fmt.Errorf("sketch mark %d needs the id of a node in this panel", i+1)
		}
	}
	if len(b.Edges) == 0 && b.Kind == "orbit" {
		for _, n := range b.Nodes[1:] {
			b.Edges = append(b.Edges, Edge{From: b.Nodes[0].ID, To: n.ID})
		}
	}
	if len(b.Edges) == 0 && (b.Kind == "metro" || b.Kind == "flow" || b.Kind == "plan" || b.Kind == "system") {
		for i := 1; i < len(b.Nodes); i++ {
			b.Edges = append(b.Edges, Edge{From: b.Nodes[i-1].ID, To: b.Nodes[i].ID})
		}
	}
	seen := map[[2]string]bool{}
	for i, e := range b.Edges {
		pair := [2]string{e.From, e.To}
		if !ids[e.From] || !ids[e.To] || e.From == e.To || seen[pair] || !validText(e.Label, 8) {
			return Board{}, fmt.Errorf("edge %d needs valid distinct endpoints, a unique direction and at most 8 label characters", i+1)
		}
		seen[pair] = true
	}
	if len(b.Trace) > 10 {
		return Board{}, errors.New("maximum 10 route nodes")
	}
	b.Trace = append([]string(nil), b.Trace...)
	for i, id := range b.Trace {
		if !ids[id] || (i > 0 && b.Kind != "list" && !seen[[2]string{b.Trace[i-1], id}]) {
			return Board{}, errors.New("trace must follow the diagram edges")
		}
	}
	if err := validateScene(b); err != nil {
		return Board{}, err
	}
	return b, nil
}

var iconNames = []string{"code", "db", "cloud", "web", "agent", "file", "check", "branch", "user", "server", "queue", "lock", "test", "deploy", "api", "mail", "alert"}

func validIcon(s string) bool { return s == "" || slices.Contains(iconNames, s) }

const sketchColorPattern = `^(cyan|amber|violet|red|mint|white|blue|slate|black|orange|#[0-9a-fA-F]{6})$`

var sketchColor = regexp.MustCompile(sketchColorPattern)

func validMark(m Mark) bool {
	if m.Color != "" && !sketchColor.MatchString(m.Color) {
		return false
	}
	if m.Width != 0 {
		switch m.Op {
		case "line", "arrow", "rect", "circle", "path", "curve", "arc":
			if m.Width < 1 || m.Width > 6 {
				return false
			}
		default:
			return false
		}
	}
	if m.Op != "glyph" && m.Op != "badge" && m.Op != "text" && m.Op != "value" && m.Text != "" {
		return false
	}
	pts := m.Points
	switch m.Op {
	case "line", "arrow", "rect", "box":
		if len(pts) != 4 {
			return false
		}
	case "path", "polygon":
		if len(pts) < 4 || len(pts) > 64 || len(pts)%2 != 0 || m.Op == "polygon" && len(pts) < 6 {
			return false
		}
	case "curve":
		if len(pts) != 8 {
			return false
		}
	case "arc":
		if len(pts) != 5 || pts[2] < 1 || pts[2] > 50 || pts[3] < 0 || pts[3] >= 360 || pts[4] < 1 || pts[4] > 360 {
			return false
		}
		pts = pts[:2]
	case "circle", "dot":
		if len(pts) != 3 || pts[2] < 1 || pts[2] > 50 {
			return false
		}
		pts = pts[:2]
	case "badge", "glyph", "station":
		if len(pts) != 2 {
			return false
		}
		x, y := pts[0]%20, pts[1]%20
		switch m.Op {
		case "badge":
			if x != 10 || y < 5 || y > 14 || !validText(m.Text, 9) || strings.TrimSpace(m.Text) == "" {
				return false
			}
		case "station":
			if x < 4 || x > 15 || y < 4 || y > 15 {
				return false
			}
		case "glyph":
			if x < 5 || x > 14 || y < 5 || y > 14 || !validIcon(m.Text) || m.Text == "" {
				return false
			}
		}
	case "text":
		if len(pts) != 2 || !validText(m.Text, 24) || strings.TrimSpace(m.Text) == "" {
			return false
		}
	case "value":
		if len(pts) != 2 || !ValidID(m.Text) || len(m.Text) > 20 {
			return false
		}
	default:
		return false
	}
	for i, v := range pts {
		if v < 0 || v >= 100 || i%2 == 1 && v >= 40 {
			return false
		}
	}
	return true
}

// Resolve follows stable node IDs through a board. If an update removes a
// descendant it returns the closest surviving parent instead of a stale node.
func Resolve(b Board, path string) (Board, *Node) {
	if path == b.ID {
		return b, nil
	}
	rest, ok := strings.CutPrefix(path, b.ID+"/")
	if !ok {
		return b, nil
	}
	for _, id := range strings.Split(rest, "/") {
		var found *Node
		for i := range b.Nodes {
			if b.Nodes[i].ID == id {
				found = &b.Nodes[i]
				break
			}
		}
		if found == nil {
			return b, nil
		}
		c := found.Child
		if c == nil {
			return b, found
		}
		b = Board{Trace: c.Trace, ID: b.ID + "/" + id, Source: b.Source, Title: c.Title, Kind: c.Kind, Edges: c.Edges, Nodes: c.Nodes, Ink: c.Ink}
	}
	return b, nil
}

// Apply revalidates a private copy. A failed patch never changes a live node.
func Apply(entry Entry, p Patch) (Board, error) {
	if p.Revision < 0 || p.Revision != 0 && entry.Revision != p.Revision {
		return Board{}, errors.New("revision changed; read deck_status again")
	}
	fields := p.Sample != nil || p.Label != nil || p.State != nil || p.Detail != nil || p.Icon != nil || p.Child != nil || p.Value != nil || p.Metric != nil
	if p.Trace != nil && (fields || len(p.Path) > 2) {
		return Board{}, errors.New("edit a panel trace separately from a node")
	}
	if p.Trace == nil && (len(p.Path) < 1 || len(p.Path) > 3 || !fields) {
		return Board{}, errors.New("choose a node and one or more fields")
	}
	b := entry.Board
	_, b.ID, _ = strings.Cut(b.ID, ":")
	b, err := Validate(b)
	if err != nil {
		return Board{}, err
	}
	nodes := b.Nodes
	if p.Trace != nil && len(p.Path) == 0 {
		b.Trace = *p.Trace
		return Validate(b)
	}
	for i, id := range p.Path {
		var node *Node
		for j := range nodes {
			if nodes[j].ID == id {
				node = &nodes[j]
				break
			}
		}
		if node == nil {
			return Board{}, errors.New("node not found")
		}
		if i < len(p.Path)-1 {
			if node.Child == nil {
				return Board{}, errors.New("branch not found")
			}
			nodes = node.Child.Nodes
			continue
		}
		if p.Trace != nil {
			if node.Child == nil {
				return Board{}, errors.New("node has no child panel")
			}
			node.Child.Trace = *p.Trace
		}
		if p.Sample != nil {
			if p.Value != nil || p.Metric != nil {
				return Board{}, errors.New("choose one value, sample or metric")
			}
			node.Sample = p.Sample
			node.Value = ""
			node.Metric = nil
		}
		if p.Value != nil {
			node.Sample = nil
			node.Value = *p.Value
			node.Metric = nil
		}
		if p.Metric != nil {
			if p.Value != nil {
				return Board{}, errors.New("choose one value or a metric")
			}
			node.Sample = nil
			node.Metric = p.Metric
			node.Value = ""
		}
		if p.Label != nil {
			node.Label = *p.Label
		}
		if p.Detail != nil {
			node.Detail = *p.Detail
		}
		if p.State != nil {
			node.State = *p.State
		}
		if p.Icon != nil {
			node.Icon = *p.Icon
		}
		if p.Child != nil {
			node.Child = p.Child
		}
	}
	return Validate(b)
}
