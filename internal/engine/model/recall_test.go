package model

import (
	"strings"
	"testing"
	"time"
)

// Links kept by an earlier run come from a file, so each is checked as if new: an https link, its kind worked out
// again, a short title, a newer sighting kept, and no more than a chat keeps.
func TestRecalledLinksAreCheckedAsIfNew(t *testing.T) {
	t0 := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	s := New("r")
	s.Links["https://claude.ai/artifact/aaaaaaaaaaaaaaaaaaaaaa"] = Link{URL: "https://claude.ai/artifact/aaaaaaaaaaaaaaaaaaaaaa", Kind: "artifact", At: t0}
	s.Recall([]Link{
		{URL: "https://claude.ai/artifact/aaaaaaaaaaaaaaaaaaaaaa", Kind: "link", At: t0.Add(-time.Hour)}, // older: the transcript's stands
		{URL: "https://claude.ai/artifact/bbbbbbbbbbbbbbbbbbbbbb", Kind: "site", At: t0.Add(-time.Hour)}, // kind worked out again
		{URL: "http://claude.ai/artifact/cccccccccccccccccccccc", At: t0},
		{URL: "javascript:alert(1)", At: t0},
		{URL: "https://claude.ai/artifact/dd dd", At: t0},
		{URL: "https://claude.ai/artifact/" + strings.Repeat("e", 3000), At: t0},
	}, map[string]string{
		"https://claude.ai/artifact/bbbbbbbbbbbbbbbbbbbbbb": strings.Repeat("T", 200),
		"https://not.kept.example/x":                        "no link, no title",
	})
	if len(s.Links) != 2 {
		t.Fatalf("links %v, want the two https artifact links", s.Links)
	}
	if l := s.Links["https://claude.ai/artifact/aaaaaaaaaaaaaaaaaaaaaa"]; !l.At.Equal(t0) {
		t.Errorf("an older kept sighting replaced the transcript's: %+v", l)
	}
	if l := s.Links["https://claude.ai/artifact/bbbbbbbbbbbbbbbbbbbbbb"]; l.Kind != "artifact" {
		t.Errorf("kind taken from the file: %+v", l)
	}
	if n := len(s.Titles["https://claude.ai/artifact/bbbbbbbbbbbbbbbbbbbbbb"]); n != 80 || len(s.Titles) != 1 {
		t.Errorf("titles %v", s.Titles)
	}
	many := make([]Link, 0, 300)
	for i := range 300 {
		many = append(many, Link{URL: "https://claude.ai/artifact/x" + strings.Repeat("y", i%7) + strings.Repeat("z", i/7+1), At: t0.Add(time.Duration(i) * time.Second)})
	}
	s.Recall(many, nil)
	if len(s.Links) > maxPerMap {
		t.Errorf("%d links kept, more than a chat keeps (%d)", len(s.Links), maxPerMap)
	}
}
