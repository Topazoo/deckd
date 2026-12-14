package layout

import (
	"bytes"
	"image"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/easel"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/render"
)

func measurementFixture(t *testing.T) (Input, easel.Snapshot, easel.Node, string) {
	conf := filepath.Join(t.TempDir(), "awsconfig")
	if err := os.WriteFile(conf, []byte("[profile sandbox]\nsso_session = test\nsso_account_id = 000000000001\nsso_role_name = ReadOnly\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AWS_CONFIG_FILE", conf)
	p := "Codex:perf/edge/api"
	in := Input{Now: time.Date(2026, 12, 13, 12, 45, 0, 0, time.UTC), View: View{Name: "consoleeaseldetail", ID: p}, Cfg: &config.Config{Console: true, SSOSession: "test"}}
	n := easel.Node{Label: "API latency", ID: "api", Metric: &easel.Metric{Profile: "sandbox", Region: "us-west-2", Namespace: "AWS/ApiGateway", Name: "Latency", Stat: "Average", Dimensions: map[string]string{"ApiName": "sample-service", "Stage": "canary"}}}
	s := easel.Snapshot{CanPoll: true, Readings: map[string]easel.Reading{}}
	return in, s, n, p
}
func proofMetric(t *testing.T, in Input, keys [N]Key, name string) {
	t.Helper()
	consoleFinish(in, &keys)
	sheet := image.NewRGBA(image.Rect(0, 0, Cols*81+9, Rows*81+9))
	draw.Draw(sheet, sheet.Bounds(), image.Black, image.Point{}, draw.Src)
	for i, k := range keys {
		if k.Face.Kind == face.Blank || k.Ident == "" {
			t.Fatalf("%s: empty key %d", name, i+1)
		}
		data, overflow := render.DrawAt(k.Face, render.DevicePixels)
		if len(overflow) > 0 {
			t.Fatal(overflow)
		}
		im, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		off := image.Pt(i%Cols*81+9, i/Cols*81+9)
		draw.Draw(sheet, im.Bounds().Add(off), im, image.Point{}, draw.Src)
	}
	if dir := os.Getenv("DECKD_MEASUREMENT_DIR"); dir != "" {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if err := png.Encode(&out, sheet); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name+".png"), out.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
}
func TestEaselMetricConsent(t *testing.T) {
	in, s, n, path := measurementFixture(t)
	data := measurementPage(in, s, n, path)
	k := data[4]
	if k.Hold == nil || k.Hold.Kind != "easelMetric" || k.Hold.Text != "start" || k.Hold.ID != easel.MetricKey(path, *n.Metric) || k.HoldMs != 1000 || k.Tap.Kind != "say" {
		t.Fatalf("start %+v", k)
	}
	if got := easelValue(n, path, s, in.Now); got != "Live data" {
		t.Fatal(got)
	}
	proofMetric(t, in, data, "confirm")
	raw := ""
	for _, key := range data {
		raw += strings.Join(key.Face.Lines, "")
	}
	for _, f := range []string{"sandbox", "us-west-2", "AWS/ApiGateway", "Latency", "Average", "ApiName", "sample-service", "Stage", "canary"} {
		if !strings.Contains(raw, f) {
			t.Error("missing query field", f)
		}
	}
	n.Metric.Profile = "absent"
	denied := measurementPage(in, s, n, path)
	if denied[4].Tap != nil || denied[4].Hold != nil || denied[4].Ident != "metric:unknown-profile" {
		t.Fatal("unknown profile offered")
	}
	proofMetric(t, in, denied, "unknown")
	n.Metric.Profile = "sandbox"
	s.CanPoll = false
	preview := measurementPage(in, s, n, path)
	for _, key := range preview {
		if key.Hold != nil || key.Tap != nil && key.Tap.Kind == "easelMetric" {
			t.Fatal("preview activation")
		}
	}
	proofMetric(t, in, preview, "preview")
	s.CanPoll = true
	s.Readings[easel.MetricKey(path, *n.Metric)] = easel.Reading{Series: easel.Series{Status: "Limit 3"}}
	if easelValue(n, path, s, in.Now) != "Limit 3" {
		t.Fatal("refusal hidden")
	}
}
func TestEaselMetricLongFields(t *testing.T) {
	in, s, n, path := measurementFixture(t)
	n.Metric.Dimensions["Resource"] = strings.Repeat("abcDE/", 60) + "role-A"
	ks := measurementPage(in, s, n, path)
	saw := ""
	for i := 0; ; i++ {
		if i > 15 {
			t.Fatal("paging loop")
		}
		for _, k := range ks {
			saw += strings.Join(k.Face.Lines, "")
		}
		if ks[4].Hold != nil {
			break
		}
		if ks[4].Tap == nil || ks[4].Tap.Kind != "page" {
			t.Fatal("more disclosure required")
		}
		in.View.Page = ks[4].Tap.Page
		ks = measurementPage(in, s, n, path)
	}
	if !strings.Contains(saw, "role-A") {
		t.Fatal("dimension suffix clipped")
	}
	n.Metric.Dimensions["Resource"] = strings.Repeat("abcDE/", 60) + "role-B"
	fresh := measurementPage(in, s, n, path)
	if fresh[4].Hold != nil || fresh[4].Ident == ks[4].Ident {
		t.Fatal("new query inherited old disclosure")
	}
}
func TestEaselMetricPlot(t *testing.T) {
	in, s, n, path := measurementFixture(t)
	id := easel.MetricKey(path, *n.Metric)
	values := []float64{10, 20, 18, 29, 23, 45, 46, 55, 66, 74, 110, 86, 73, 55, 60, 58, 39, 23, 30, 25}
	reading := easel.Reading{Series: easel.Series{At: in.Now.Add(-time.Minute), Unit: "Milliseconds", Values: values}, Until: in.Now.Add(10 * time.Minute)}
	s.Readings[id] = reading
	ks := measurementPage(in, s, n, path)
	if k := ks[4]; k.Hold != nil || k.Tap == nil || k.Tap.Kind != "easelMetric" || k.Tap.Text != "stop" || k.Tap.ID != id {
		t.Fatal("bad stop")
	}
	if easelValue(n, path, s, in.Now) != "25 ms" {
		t.Fatal("latest value missing")
	}
	proofMetric(t, in, ks, "active")
	if easelValue(n, path, s, in.Now.Add(6*time.Minute)) != "Stale" {
		t.Fatal("stale value trusted")
	}
	if easelValue(n, path, s, reading.Until) != "Live data" {
		t.Fatal("subscription survived expiry")
	}
	reading.Series.Status = "internal debug string"
	s.Readings[id] = reading
	if easelValue(n, path, s, in.Now) != "Read failed" {
		t.Fatal("raw error")
	}
	proofMetric(t, in, measurementPage(in, s, n, path), "error")
	n.Metric = nil
	s.CanPoll = false
	n.Sample = &easel.Sample{At: in.Now, Unit: "ms", Label: "Tail latency", Values: values}
	for _, d := range []struct {
		offset      time.Duration
		value, name string
	}{{0, "25 ms", "sample"}, {16 * time.Minute, "Stale", "stale"}, {-time.Second, "Future time", "future"}} {
		in.Now = n.Sample.At.Add(d.offset)
		ks = measurementPage(in, s, n, path)
		if got := easelValue(n, path, s, in.Now); got != d.value {
			t.Errorf("%s got %q", d.name, got)
		}
		for _, k := range ks {
			if k.Hold != nil || k.Tap != nil && k.Tap.Kind != "back" {
				t.Fatal("chat sample requires action")
			}
		}
		proofMetric(t, in, ks, d.name)
	}
}
func TestEaselMetricDataBoundaries(t *testing.T) {
	now := time.Now()
	for _, v := range [][]float64{{0}, {-1, -1}, {-26, 0, 30}, make([]float64, 30)} {
		b := easel.Board{ID: "trend", Kind: "sketch", Title: "Example", Ink: measurementInk(easel.Series{At: now, Values: v}, false)}
		if _, err := easel.Validate(b); err != nil {
			t.Fatal(err)
		}
	}
	if measurementStatus(easel.Series{At: now, Values: []float64{math.Inf(1)}}, now, false) != "Bad data" {
		t.Fatal("infinite value")
	}
}
