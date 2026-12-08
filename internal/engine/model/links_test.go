package model

import (
	"testing"
	"time"
)

// Team sites, docs and ticket projects come from the settings, so the code names no one's company.
func TestLinkHostsAndTicketsComeFromTheSettings(t *testing.T) {
	defer SetLinkHosts(nil, nil)
	defer SetJiraKeys(nil)
	at := time.Date(2026, 12, 7, 15, 0, 0, 0, time.UTC)
	text := "Published https://sites.example.com/plans/q4.html and https://docs.example.com/reference/cards#errors, " +
		"see https://other.example.org/page and https://claude.ai/artifact/abc-123 for ABC-1234 (also UTF-8)."

	s := New("t1")
	s.harvest(text, at, fromChat)
	if len(s.Jira) != 0 {
		t.Errorf("no ticket projects set, found %v", s.Jira)
	}
	if _, ok := s.Links["https://sites.example.com/plans/q4.html"]; ok || len(s.Links) != 1 {
		t.Errorf("no hosts set: only the artifact counts, got %v", s.Links)
	}

	SetLinkHosts([]string{"Sites.Example.com"}, []string{"docs.example.com"})
	SetJiraKeys([]string{"ABC", "bad key", "utf"})
	s = New("t2")
	s.harvest(text, at, fromChat)
	want := map[string]string{
		"https://sites.example.com/plans/q4.html":         "site",
		"https://docs.example.com/reference/cards#errors": "docs",
		"https://claude.ai/artifact/abc-123":              "artifact",
	}
	if len(s.Links) != len(want) {
		t.Errorf("links %v, want %v", s.Links, want)
	}
	for u, k := range want {
		if l, ok := s.Links[u]; !ok || l.Kind != k {
			t.Errorf("%s: %+v, want kind %s", u, l, k)
		}
	}
	if _, ok := s.Jira["ABC-1234"]; !ok || len(s.Jira) != 1 {
		t.Errorf("tickets %v, want ABC-1234 alone", s.Jira)
	}
}
