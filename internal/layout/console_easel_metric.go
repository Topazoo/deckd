package layout

import (
	"crypto/sha256"
	"encoding/binary"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/topazoo/deckd/internal/easel"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/render"
)

// Measurements from a chat are point-in-time samples. Only an unexpired
// subscription for this exact node and query may supply a live reading.
func easelValue(n easel.Node, path string, s easel.Snapshot, now time.Time) string {
	if n.Metric == nil && n.Sample == nil {
		return n.Value
	}
	r := metricReading(n, path, s)
	if n.Metric != nil && !r.Until.After(now) {
		if r.Until.IsZero() && r.Series.Status != "" {
			return metricStatus(r.Series.Status)
		}
		if !s.CanPoll {
			return "Preview"
		}
		return "Live data"
	}
	series := r.Series
	if status := measurementStatus(series, now, n.Metric != nil); status != "" {
		return status
	}
	return metricNumber(series.Values[len(series.Values)-1], series.Unit)
}
func metricReading(n easel.Node, path string, s easel.Snapshot) easel.Reading {
	if n.Metric != nil {
		return s.Readings[easel.MetricKey(path, *n.Metric)]
	}
	if v := n.Sample; v != nil {
		return easel.Reading{Series: easel.Series{At: v.At, Unit: v.Unit, Values: v.Values}}
	}
	return easel.Reading{}
}
func metricStatus(s string) string {
	switch s {
	case "Reading", "Read failed", "No data", "Stale", "Bad metric", "Bad data", "Limit 3", "No AWS CLI", "Canceled", "Timeout", "Sign in", "No access", "No profile", "Credentials", "Mixed units":
		return s
	}
	return "Read failed"
}
func measurementStatus(v easel.Series, now time.Time, poll bool) string {
	if v.At.After(now) {
		return "Future time"
	}
	if v.Status != "" && v.Status != "Stale" {
		return metricStatus(v.Status)
	}
	if len(v.Values) == 0 {
		return "No data"
	}
	if v.At.IsZero() {
		return "No time"
	}
	for _, y := range v.Values {
		if math.IsNaN(y) || math.IsInf(y, 0) {
			return "Bad data"
		}
	}
	limit := 15 * time.Minute
	if poll {
		limit = 6 * time.Minute
	}
	if v.Status == "Stale" || now.Sub(v.At) > limit {
		return "Stale"
	}
	return ""
}

func metricUnit(unit string) string {
	if prefix, ok := strings.CutSuffix(unit, "/Second"); ok {
		return metricUnit(prefix) + "/s"
	}
	switch unit {
	case "Seconds":
		return "s"
	case "Milliseconds":
		return "ms"
	case "Microseconds":
		return "us"
	case "Percent":
		return "%"
	case "None", "Count":
		return ""
	case "Bytes", "Kilobytes", "Megabytes", "Gigabytes", "Terabytes":
		if unit == "Bytes" {
			return "B"
		}
		return unit[:1] + "B"
	case "Bits", "Kilobits", "Megabits", "Gigabits", "Terabits":
		if unit == "Bits" {
			return "bit"
		}
		return unit[:1] + "bit"
	}
	return unit
}
func metricNumber(n float64, unit string) string {
	x := math.Abs(n)
	s := strconv.FormatFloat(n, 'g', 3, 64)
	if math.Trunc(n) == n && x < 1e6 {
		s = strconv.FormatFloat(n, 'f', 0, 64)
	}
	u := metricUnit(unit)
	if u != "" && u != "%" && !strings.HasPrefix(u, "/") {
		u = " " + u
	}
	return s + u
}

func measurementPage(in Input, s easel.Snapshot, n easel.Node, path string) [N]Key {
	r := metricReading(n, path, s)
	if n.Metric != nil && !r.Until.After(in.Now) {
		return metricConsent(in, s, *n.Metric, path, r)
	}
	return metricPlot(in, n, path, r)
}

// Wrap all query fields into stable, ordered chunks. The key renderer
// receives explicit lines and never needs to elide a suffix of an ID.
func metricFields(m easel.Metric) []Key {
	var fields []Key
	add := func(label, text string) {
		if strings.Contains(text, " ") {
			text = strconv.QuoteToASCII(text)
		}
		lines := []string{label}
		for text != "" {
			n := 1
			for n < len(text) && render.Advance(text[:n+1], 24, 700) <= 126 {
				n++
			}
			if n < len(text) {
				if sep := strings.LastIndexAny(text[:n], "/:._-"); sep >= 3 {
					n = sep + 1
				}
			}
			lines = append(lines, text[:n])
			text = text[n:]
		}
		for len(lines) > 0 {
			n := min(4, len(lines))
			fields = append(fields, Key{Ident: "metric:field:" + itoa(len(fields)), Face: face.Key{Kind: face.Flat, Icon: "easel-text", Name: label, Lines: lines[:n]}})
			lines = lines[n:]
		}
	}
	add("Profile", m.Profile)
	add("Region", m.Region)
	add("Namespace", m.Namespace)
	add("Metric", m.Name)
	add("Statistic", m.Stat)
	if len(m.Dimensions) == 0 {
		add("Filters", "None")
	}
	for i, k := range slices.Sorted(maps.Keys(m.Dimensions)) {
		add("Filter "+itoa(i+1), k)
		add("Value "+itoa(i+1), m.Dimensions[k])
	}
	if len(fields)%10 != 0 {
		fields = append(fields, flatKey("gauge", "Window", "20 min", face.Quiet, "metric:window"))
	}
	return fields
}

// A replacement query cannot inherit a previous request's last page.
// The hold also carries the full digest and gets a fresh identity whenever
// any field or the selected board path changes.
func metricConsent(in Input, s easel.Snapshot, m easel.Metric, path string, r easel.Reading) [N]Key {
	var k [N]Key
	id := easel.MetricKey(path, m)
	fields := metricFields(m)
	count := (len(fields) + 9) / 10
	h := sha256.Sum256([]byte(id))
	base := int(binary.BigEndian.Uint64(h[:]) & 0x7fffffffffff0000)
	p := in.View.Page - base
	if p < 0 || p >= count {
		p = 0
	}
	nav := func(dest int, name, icon string) Key {
		return Key{Ident: "metric:nav:" + id + ":" + itoa(dest), Face: face.Key{Kind: face.Tile, Icon: icon, Name: name, State: itoa(dest+1) + " of " + itoa(count)}, Tap: &Action{Kind: "page", Page: base + dest, Label: name}}
	}
	k[0] = backKey()
	k[1] = titleKey("CloudWatch", "AWS read")
	k[2] = flatKey("clock-counter-clockwise", "Every 1m", "For 15m", face.Work, "metric:cadence")
	k[3] = flatKey("list-checks", "Filters", itoa(len(m.Dimensions)), face.Quiet, "metric:filters")
	if p > 0 {
		k[3] = nav(p-1, "Previous", "arrow-left")
	}
	switch {
	case p+1 < count:
		k[4] = nav(p+1, "Next", "caret-double-right")
	case !s.CanPoll:
		k[4] = flatKey("lock-key", "Preview", "Use deck", face.Quiet, "metric:preview")
	case in.Cfg == nil || !slices.Contains(in.Cfg.AWSRoleProfiles(), m.Profile):
		k[4] = flatKey("lock-key", "Unknown", "Profile", face.Warn, "metric:unknown-profile")
	case InCall(in):
		k[4] = flatKey("lock-key", "In call", "Try later", face.Warn, "metric:meeting")
	default:
		k[4] = Key{Ident: "metric:start:" + id, Face: face.Key{Kind: face.Tile, Icon: "cloud", Name: "Start read", State: "Hold 1s", Lane: face.Turn, HoldWord: "START"},
			Tap:  &Action{Kind: "say", Lines: []string{"AWS READ", "EVERY MIN", "FOR 15 MIN"}},
			Hold: &Action{Kind: "easelMetric", ID: id, Text: "start", Label: "start CloudWatch reading"}, HoldMs: int(DoHold.Milliseconds())}
	}
	if r.Until.IsZero() && r.Series.Status != "" {
		k[1].Face.State = metricStatus(r.Series.Status)
		k[1].Face.Lane = face.Warn
	}
	for i := range 10 {
		if at := p*10 + i; at < len(fields) {
			k[5+i] = fields[at]
		} else {
			k[5+i] = flatKey("scenery", "", "", face.Quiet, "metric:sky:"+itoa(i))
			f := &k[5+i].Face
			f.Head, f.Col, f.Row, f.Tall = "idle", i%Cols, 1-i/Cols, 1
		}
	}
	return k
}

func metricPlot(in Input, n easel.Node, path string, r easel.Reading) [N]Key {
	var k [N]Key
	series := r.Series
	poll := n.Metric != nil
	state := measurementStatus(series, in.Now, poll)
	source := "Snapshot"
	if poll {
		source = "CloudWatch"
	}
	unit := metricUnit(series.Unit)
	title := n.Label
	if n.Sample != nil {
		title = firstNonEmpty(n.Sample.Label, title)
	}
	k[0] = backKey()
	k[1] = titleKey(title, source)
	ok := state == ""
	if ok {
		value := metricNumber(series.Values[len(series.Values)-1], "")
		k[2] = Key{Ident: "metric:latest", Face: face.Key{Kind: face.Count, Lane: face.Work, Name: value, State: unit, Lines: []string{"Latest"}}}
		if len(value) > 5 {
			k[2] = flatKey("", value, unit, face.Work, "metric:latest")
			k[2].Face.Head = "Latest"
		}
	} else {
		note := "No reading"
		if state == "Stale" {
			note = "Past data"
		}
		k[2] = flatKey("warning", state, note, face.Warn, "metric:latest")
	}
	at, age := "No time", "Unavailable"
	if !series.At.IsZero() {
		at = series.At.Local().Format("15:04:05")
		age = Age(in.Now.Sub(series.At))
		if age != "now" {
			age += " ago"
		}
		if series.At.After(in.Now) {
			age = "Check clock"
		}
	}
	k[3] = flatKey("clock-counter-clockwise", at, age, face.Quiet, "metric:age")
	if poll {
		id := easel.MetricKey(path, *n.Metric)
		k[4] = Key{Ident: "metric:stop:" + id, Face: face.Key{Kind: face.Tile, Icon: "x-circle", Name: "Stop", State: "Till " + r.Until.Local().Format("15:04"), Lane: face.Work},
			Tap: &Action{Kind: "easelMetric", ID: id, Text: "stop", Label: "stop CloudWatch reading"}}
	} else {
		k[4] = flatKey("calendar-day", series.At.Local().Format("Jan 2"), series.At.Local().Format("2006"), face.Quiet, "metric:date")
	}
	if ok || (state == "Stale" && len(series.Values) > 0) {
		marks := measurementInk(series, state == "Stale")
		for i := range 10 {
			k[i+5] = Key{Ident: "metric:plot:" + itoa(i), Face: face.Key{Kind: face.Flat, Icon: "easel-sketch", Ink: marks, Col: i % Cols, Row: i / Cols}}
		}
	} else {
		for i := range 10 {
			f := face.Key{Kind: face.Flat, Icon: "scenery", Col: i % Cols, Row: 1 - i/Cols, Tall: 1, Head: "idle"}
			k[i+5] = Key{Ident: "metric:none:" + itoa(i), Face: f}
		}
	}
	return k
}

// X is sample order. Missing observations stay missing. A single value
// produces a dot and a constant series stays flat at mid-height.
func measurementInk(v easel.Series, stale bool) []easel.Mark {
	var marks []easel.Mark
	color := "cyan"
	note := itoa(len(v.Values)) + plural(len(v.Values), " point", " points")
	if stale {
		color = "slate"
		note = "Historical"
	}
	low, high := slices.Min(v.Values), slices.Max(v.Values)
	lowColor, highColor := "mint", "amber"
	if stale || low == high {
		lowColor, highColor = "slate", "slate"
	}
	var points []int
	for i, y := range v.Values {
		x := 50
		if len(v.Values) > 1 {
			x = 3 + int(math.Round(float64(i)*94/float64(len(v.Values)-1)))
		}
		row := 15
		if low < high {
			row = 3 + int(math.Round(24*(high-y)/(high-low)))
		}
		points = append(points, x, row)
	}
	if len(points) > 2 {
		marks = append(marks, easel.Mark{Op: "path", Points: points, Color: color})
	}
	if low < high {
		for _, idx := range []int{slices.Index(v.Values, low), slices.Index(v.Values, high)} {
			tint := lowColor
			if v.Values[idx] == high {
				tint = highColor
			}
			marks = append(marks, easel.Mark{Op: "circle", Color: tint, Points: []int{points[2*idx], points[2*idx+1], 2}})
		}
	}
	marks = append(marks, easel.Mark{Op: "dot", Points: []int{points[len(points)-2], points[len(points)-1], 1}, Color: color})
	for i, label := range []string{"Low", metricNumber(low, v.Unit), note, metricNumber(high, v.Unit), "High"} {
		tint := []string{lowColor, lowColor, "white", highColor, highColor}[i]
		marks = append(marks, easel.Mark{Op: "text", Points: []int{10 + 20*i, 35}, Text: label, Color: tint})
	}
	return marks
}
