package easelmetrics

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/easel"
)

func testMetric() easel.Metric {
	return easel.Metric{Profile: "dev-read", Region: "us-west-2", Namespace: "AWS/ApiGateway", Name: "4XXError", Stat: "sum", Dimensions: map[string]string{"ApiName": "service", "Resource": "/items/{order+}"}}
}

var at = time.Date(2026, 12, 13, 4, 38, 25, 0, time.FixedZone("PST", -8*3600))

func TestCloudWatchValidate(t *testing.T) {
	for _, stat := range []string{"Sum", "average", "samplecount", "Maximum", "MINIMUM"} {
		m := testMetric()
		m.Stat = stat
		m.Region = "us-gov-west-1"
		if err := Validate(m); err != nil {
			t.Fatal(stat, err)
		}
	}
	for _, invalid := range []func(*easel.Metric){
		func(m *easel.Metric) { m.Profile = "--profile" },
		func(m *easel.Metric) { m.Profile = "$(date)" },
		func(m *easel.Metric) { m.Region = "us-west-2 --debug" },
		func(m *easel.Metric) { m.Region = "file:///tmp/params" },
		func(m *easel.Metric) { m.Namespace = ":namespace" },
		func(m *easel.Metric) { m.Name = "      " },
		func(m *easel.Metric) { m.Stat = "p99" },
		func(m *easel.Metric) { m.Dimensions[":secret"] = "40" },
		func(m *easel.Metric) { m.Dimensions["Item"] = "\t" },
		func(m *easel.Metric) { m.Dimensions["Task"] = strings.Repeat("a", 1025) },
	} {
		m := testMetric()
		invalid(&m)
		if Validate(m) == nil {
			t.Fatal("invalid request accepted")
		}
		// Public Read must reject these before even looking for a CLI.
		if r, err := Read(t.Context(), m, at); err == nil || r.Status != "Bad metric" {
			t.Fatal(r, err)
		}
	}
}

// This executable records argv and returns fixed fixture data. It never
// invokes AWS, opens a socket, or loads a profile.
func fakeCLI(t *testing.T, body string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "aws")
	if err := os.WriteFile(file, []byte("#!/bin/sh\n"+body+"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestCloudWatchFakeCLI(t *testing.T) {
	m := testMetric()
	m.Dimensions["Resource"] = "--endpoint-url '/item$one' ; \"quoted\""
	path := fakeCLI(t, `
        test "$AWS_CLI_AUTO_PROMPT" = off && test "$AWS_PAGER" = '' && test "$AWS_MAX_ATTEMPTS" = 1 || exit 2
        printf '%s\n' "$@" > "$0.args"
        echo "warning that should stay out of JSON" >&2
        echo '{"Datapoints":[
          {"Timestamp":"2026-12-13T12:37:00Z","Sum":3.5,"Unit":"Count"},
          {"Timestamp":"2026-12-13T12:18:00+00:00","Sum":0,"Unit":"Count"},
          {"Timestamp":"2026-12-13T04:21:00-08:00","Sum":1,"Unit":"Count"},
          {"Timestamp":"2026-12-13T12:21:00Z","Sum":1,"Unit":"Count"},
          {"Timestamp":"2026-12-13T12:17:00Z","Sum":888,"Unit":"Count"},
          {"Timestamp":"2026-12-13T12:38:00Z","Sum":999,"Unit":"Count"}
        ]}'
    `)
	got, err := readCLI(t.Context(), m, at, path)
	if err != nil || !slices.Equal(got.Values, []float64{0, 1, 3.5}) || got.Status != "" || got.Unit != "Count" || !got.At.Equal(at.Truncate(time.Minute).Add(-time.Minute)) {
		t.Fatal(got, err)
	}
	raw, err := os.ReadFile(path + ".args")
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(args) != 14 {
		t.Fatalf("unexpected argv size %d", len(args))
	}
	var q query
	if err := json.Unmarshal([]byte(args[7]), &q); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(args, []string{"cloudwatch", "get-metric-statistics", "--profile", "dev-read", "--region", "us-west-2", "--cli-input-json", args[7], "--output", "json", "--cli-connect-timeout", "3", "--cli-read-timeout", "4"}) {
		t.Fatal("unexpected operation or flags")
	}
	if q.Namespace != m.Namespace || q.MetricName != m.Name || !slices.Equal(q.Statistics, []string{"Sum"}) || q.Period != 60 || q.EndTime.Format(time.RFC3339) != "2026-12-13T12:38:00Z" || q.EndTime.Sub(q.StartTime) != 20*time.Minute || !slices.Equal(q.Dimensions, []dimension{{"ApiName", "service"}, {"Resource", m.Dimensions["Resource"]}}) {
		t.Fatalf("incorrect query %+v", q)
	}
}

func TestCloudWatchNoFabricatedValues(t *testing.T) {
	q := request(testMetric(), at)
	for _, tc := range []struct{ data, status string }{
		{`{"Datapoints":[]}`, "No data"},
		{`{"Datapoints":[{"Timestamp":"2026-12-13T12:20:00Z","Sum":-1}]}`, "Stale"},
		{`{"Datapoints":[{"Timestamp":"2026-12-13T12:37:00Z","Sum":null}]}`, "Bad data"},
		{`{"Datapoints":[{"Timestamp":"2026-12-13T12:37:00Z","Maximum":9}]}`, "Bad data"},
		{`{"Datapoints":[{"Timestamp":"2026-12-13T12:37:00Z","Sum":1},{"Timestamp":"2026-12-13T12:37:00Z","Sum":2}]}`, "Bad data"},
		{`{"Datapoints":[{"Timestamp":"2026-12-13T12:37:00Z","Sum":1,"Unit":"Bytes"},{"Timestamp":"2026-12-13T12:36:00Z","Sum":2,"Unit":"Count"}]}`, "Mixed units"},
		{`{"Datapoints":null}`, "Bad data"},
		{`{"Datapoints":[{"Timestamp":"2026-12-13T12:37:00Z","Sum":1,"Unit":"private"}]}`, "Bad data"},
		{`{}`, "Bad data"},
	} {
		got, err := decode([]byte(tc.data), q, at)
		if tc.status != got.Status {
			t.Fatal(got, tc.status)
		}
		if tc.status == "Stale" {
			if err != nil || !slices.Equal(got.Values, []float64{-1}) || got.At.IsZero() {
				t.Fatal("lost stale observation")
			}
		} else if len(got.Values) != 0 || !got.At.IsZero() {
			t.Fatal("fabricated or leaked samples")
		}
	}
}

func TestCloudWatchSanitizedFailures(t *testing.T) {
	for msg, want := range map[string]string{
		"The SSO session has expired or is invalid":    "Sign in",
		"Token has expired and refresh failed":         "Sign in",
		"Unable to locate credentials.":                "Credentials",
		"The config profile (test) could not be found": "No profile",
		"AccessDeniedException":                        "No access",
		"Unknown failure with account details":         "Read failed",
	} {
		path := fakeCLI(t, "echo 'private "+msg+"' >&2; exit 2")
		got, err := readCLI(t.Context(), testMetric(), at, path)
		if err == nil || err.Error() != want || got.Status != want || len(got.Values) > 0 {
			t.Fatal(got, err)
		}
	}
	path := fakeCLI(t, "exec /bin/sleep 10")
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if s, err := readCLI(ctx, testMetric(), at, path); err == nil || s.Status != "Timeout" {
		t.Fatal(s, err)
	}
	ctx, cancel = context.WithCancel(t.Context())
	cancel()
	if _, err := readCLI(ctx, testMetric(), at, path); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	path = fakeCLI(t, "printf '%80000s' x")
	if s, err := readCLI(t.Context(), testMetric(), at, path); err == nil || s.Status != "Bad data" {
		t.Fatal(s, err)
	}
}
