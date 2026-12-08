package live

import (
	"errors"
	"testing"
	"time"
)

func TestSSOCheckTiming(t *testing.T) {
	now := time.Date(2026, 12, 7, 22, 40, 0, 0, time.UTC)
	cases := []struct {
		exp, last time.Time
		want      bool
		why       string
	}{
		{time.Time{}, time.Time{}, false, "never signed in: nothing to check"},
		{now.Add(30 * time.Minute), time.Time{}, false, "the cached token is good for a while"},
		{now.Add(90 * time.Second), time.Time{}, true, "the token ends within two minutes"},
		{now.Add(-time.Hour), time.Time{}, true, "the token ended"},
		{now.Add(-time.Hour), now.Add(-5 * time.Minute), false, "asked five minutes ago"},
		{now.Add(-time.Hour), now.Add(-SSOCheckEvery), true, "asked a full interval ago"},
	}
	for _, c := range cases {
		if got := ssoDue(c.exp, c.last, now); got != c.want {
			t.Errorf("%s: want %v, got %v", c.why, c.want, got)
		}
	}
}

func TestSSOCheckAnswers(t *testing.T) {
	now := time.Date(2026, 12, 7, 22, 40, 0, 0, time.UTC)
	h := &Hub{cfg: Config{Home: t.TempDir(), Now: func() time.Time { return now }, Log: func(string, ...any) {}}, sources: map[string]*Source{}}
	for _, n := range sourceNames {
		h.sources[n] = &Source{}
	}
	// AWS says the sign-in works but the cache did not move: good until the next check.
	h.ssoChecked(now, true, nil)
	if !h.desk.SSOExpires.After(now) || h.desk.SSOUnsure {
		t.Fatalf("a confirmed sign-in still reads expired: %v unsure %v", h.desk.SSOExpires, h.desk.SSOUnsure)
	}
	// AWS says the session ended.
	h.desk = Desk{}
	h.ssoChecked(now, false, nil)
	if h.desk.SSOExpires.After(now) || h.desk.SSOUnsure {
		t.Fatalf("an ended session reads signed in or unsure: %v %v", h.desk.SSOExpires, h.desk.SSOUnsure)
	}
	// No answer (offline): unsure, not expired.
	h.ssoChecked(now, false, errors.New("Could not connect to the endpoint URL"))
	if !h.desk.SSOUnsure {
		t.Fatal("no answer from AWS reads as a definite expiry")
	}
}
