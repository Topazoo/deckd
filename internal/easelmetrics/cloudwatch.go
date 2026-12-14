// Package easelmetrics reads one explicitly selected CloudWatch series.
// The plugin owns consent, profile selection, and scheduling. The only child
// process started here is the same local AWS CLI used by the deck's AWS page.
package easelmetrics

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/topazoo/deckd/internal/easel"
)

const (
	window      = 20 * time.Minute
	maxAge      = 6 * time.Minute
	readTimeout = 7 * time.Second
)

var (
	// Keep profile names consistent with config.SSOProfiles.
	profileName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,63}$`)
	regionName  = regexp.MustCompile(`^[a-z]{2,5}(-[a-z0-9]+){1,4}-[0-9]{1,2}$`)
)

func statistic(s string) string {
	for _, v := range []string{"Average", "Sum", "Minimum", "Maximum", "SampleCount"} {
		if strings.EqualFold(s, v) {
			return v
		}
	}
	return ""
}

// CloudWatch dimensions may include punctuation, e.g. an ALB resource
// path, ARN, or an API Gateway route. They never become CLI flags.
func field(s string, limit int) bool {
	if len(s) == 0 || len(s) > limit || strings.TrimSpace(s) == "" {
		return false
	}
	for _, r := range s {
		if r < ' ' || r > '~' {
			return false
		}
	}
	return true
}

// Validate checks syntax only. The caller must check the local allowlist.
func Validate(m easel.Metric) error {
	switch {
	case !profileName.MatchString(m.Profile):
		return errors.New("invalid AWS profile")
	case len(m.Region) > 48 || !regionName.MatchString(m.Region):
		return errors.New("invalid AWS region")
	case !field(m.Namespace, 255) || m.Namespace[0] == ':':
		return errors.New("invalid CloudWatch namespace")
	case !field(m.Name, 255):
		return errors.New("invalid CloudWatch metric name")
	case statistic(m.Stat) == "":
		return errors.New("use Average, Sum, Minimum, Maximum or SampleCount")
	case len(m.Dimensions) > 30:
		return errors.New("too many CloudWatch dimensions")
	}
	for k, v := range m.Dimensions {
		if !field(k, 255) || k[0] == ':' || !field(v, 1024) {
			return errors.New("invalid CloudWatch dimension")
		}
	}
	return nil
}

type dimension struct{ Name, Value string }
type query struct {
	Namespace, MetricName string
	Dimensions            []dimension `json:",omitempty"`
	Statistics            []string
	Period                int
	StartTime, EndTime    time.Time
}

func request(m easel.Metric, now time.Time) query {
	// EndTime is exclusive. Omit the incomplete current minute.
	end := now.UTC().Truncate(time.Minute)
	q := query{Namespace: m.Namespace, MetricName: m.Name, Statistics: []string{statistic(m.Stat)}, Period: 60, StartTime: end.Add(-window), EndTime: end}
	for _, k := range slices.Sorted(maps.Keys(m.Dimensions)) {
		q.Dimensions = append(q.Dimensions, dimension{k, m.Dimensions[k]})
	}
	return q
}

func failed(status string) (easel.Series, error) {
	return easel.Series{Status: status}, errors.New(status)
}

// Read makes exactly one statistics request. No SSO login is attempted.
// The returned errors are display safe and omit all provider diagnostics.
func Read(ctx context.Context, m easel.Metric, now time.Time) (easel.Series, error) {
	if Validate(m) != nil || now.IsZero() {
		return failed("Bad metric")
	}
	for _, path := range []string{"/opt/homebrew/bin/aws", "/usr/local/bin/aws"} {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0 {
			return readCLI(ctx, m, now, path)
		}
	}
	return failed("No AWS CLI")
}

// Drain stdout and stderr separately. A verbose credential helper must not
// exhaust memory or contaminate a successful JSON response.
type output struct {
	buf       bytes.Buffer
	truncated bool
}

func (b *output) Write(p []byte) (int, error) {
	n := min(len(p), 64*1024-b.buf.Len())
	if n < len(p) {
		b.truncated = true
	}
	b.buf.Write(p[:n])
	return len(p), nil
}

func readCLI(ctx context.Context, m easel.Metric, now time.Time, path string) (easel.Series, error) {
	q := request(m, now)
	raw, err := json.Marshal(q)
	if err != nil {
		return failed("Bad metric")
	}
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "cloudwatch", "get-metric-statistics", // #nosec G204 -- fixed absolute AWS CLI paths and operation, checked profile/region, JSON data.
		"--profile", m.Profile, "--region", m.Region, "--cli-input-json", string(raw), "--output", "json",
		"--cli-connect-timeout", "3", "--cli-read-timeout", "4")
	cmd.Env = append(os.Environ(), "AWS_PAGER=", "AWS_CLI_AUTO_PROMPT=off", "AWS_MAX_ATTEMPTS=1", "AWS_EC2_METADATA_DISABLED=true")
	cmd.WaitDelay = 300 * time.Millisecond
	var out, diag output
	cmd.Stdout, cmd.Stderr = &out, &diag
	err = cmd.Run()
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		return easel.Series{Status: "Canceled"}, context.Canceled
	case ctx.Err() != nil || errors.Is(err, exec.ErrWaitDelay):
		return failed("Timeout")
	case errors.Is(err, os.ErrNotExist):
		return failed("No AWS CLI")
	case err != nil:
		return failed(refusal(diag.buf.String()))
	case out.truncated:
		return failed("Bad data")
	}
	return decode(out.buf.Bytes(), q, now)
}

func refusal(message string) string {
	lower := strings.ToLower(message)
	contains := func(options ...string) bool {
		for _, key := range options {
			if strings.Contains(lower, key) {
				return true
			}
		}
		return false
	}
	switch {
	case contains("sso session", "error loading sso token", "expiredtoken", "token has expired", "token is expired", "token has been expired", "aws sso login", "token has been revoked"):
		return "Sign in"
	case contains("accessdenied", "not authorized", "forbidden", "unauthorizedoperation"):
		return "No access"
	case contains("config profile", "profile not found", "profilenotfound"):
		return "No profile"
	case contains("credential", "invalidclienttokenid", "unrecognizedclient", "invalidsecuritytoken", "security token included", "signaturedoesnotmatch"):
		return "Credentials"
	case contains("timed out", "timeout"):
		return "Timeout"
	}
	return "Read failed"
}

// CloudWatch returns unordered points. Preserve measured zeros and gaps,
// discard readings outside the requested buckets and reject conflicting
// samples instead of inventing a last value from arbitrary response order.
func decode(raw []byte, q query, now time.Time) (easel.Series, error) {
	var result struct{ Datapoints []map[string]json.RawMessage }
	if json.Unmarshal(raw, &result) != nil || result.Datapoints == nil {
		return failed("Bad data")
	}
	var s easel.Series
	byTime := map[time.Time]float64{}
	for _, p := range result.Datapoints {
		var at time.Time
		if json.Unmarshal(p["Timestamp"], &at) != nil || at.IsZero() {
			return failed("Bad data")
		}
		at = at.UTC()
		if at.Before(q.StartTime) || !at.Before(q.EndTime) {
			continue
		}
		var value *float64
		var unit string
		if json.Unmarshal(p[q.Statistics[0]], &value) != nil || value == nil {
			return failed("Bad data")
		}
		if u, ok := p["Unit"]; ok && (json.Unmarshal(u, &unit) != nil || !knownUnit(unit)) {
			return failed("Bad data")
		}
		if len(byTime) > 0 && unit != s.Unit {
			return failed("Mixed units")
		}
		if prev, ok := byTime[at]; ok && prev != *value {
			return failed("Bad data")
		}
		s.Unit = unit
		byTime[at] = *value
	}
	for _, at := range slices.SortedFunc(maps.Keys(byTime), time.Time.Compare) {
		s.At = at
		s.Values = append(s.Values, byTime[at])
	}
	switch {
	case len(s.Values) == 0:
		s.Status = "No data"
	case now.Sub(s.At) > maxAge:
		s.Status = "Stale"
	}
	return s, nil
}

func knownUnit(s string) bool {
	switch s {
	case "Seconds", "Microseconds", "Milliseconds", "Percent", "None":
		return true
	}
	switch strings.TrimSuffix(s, "/Second") {
	case "Bytes", "Kilobytes", "Megabytes", "Gigabytes", "Terabytes", "Bits", "Kilobits", "Megabits", "Gigabits", "Terabits", "Count":
		return true
	}
	return false
}
