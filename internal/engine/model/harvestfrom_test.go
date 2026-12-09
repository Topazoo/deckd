package model

import (
	"testing"
	"time"
)

// call is a tool call Claude made; result is what came back.
func call(d time.Duration, id, name string, in map[string]any) map[string]any {
	return map[string]any{"type": "assistant", "timestamp": at(d), "message": map[string]any{"model": "claude-test", "stop_reason": "tool_use",
		"content": []any{map[string]any{"type": "tool_use", "id": id, "name": name, "input": in}}}}
}

func result(d time.Duration, id, text string) map[string]any {
	return map[string]any{"type": "user", "timestamp": at(d), "message": map[string]any{"role": "user",
		"content": []any{map[string]any{"type": "tool_result", "tool_use_id": id, "content": text}}}}
}

// A script that prints clipped text or fixed-width columns cuts a site link short; TEAM SITES listed the stub, which
// opens a missing page (14 of 63 chat site links in a week, all from command output; audit 2026-12-08). In command
// output, a site link whose last part has no file extension and no closing slash is left out. The chat's own words
// are taken as written.
func TestACutSiteLinkInCommandOutputIsNotListed(t *testing.T) {
	SetLinkHosts([]string{"sites.example.dev"}, nil)
	defer SetLinkHosts(nil, nil)
	s := New("cut")
	feedAll(t, s, prompt(0, "publish it"),
		call(time.Second, "b1", "Bash", map[string]any{"command": "./publish.sh"}),
		result(2*time.Second, "b1", "uploaded https://sites.example.dev/team/smores/standards/in\n"+
			"| https://sites.example.dev/team/smores/report.html | ok |\n"+
			"index https://sites.example.dev/team/smores/standards/\n"),
		reply(3*time.Second, "It is up at https://sites.example.dev/team/smores/plan"))
	for u, want := range map[string]bool{
		"https://sites.example.dev/team/smores/standards/in": false,
		"https://sites.example.dev/team/smores/report.html":  true,
		"https://sites.example.dev/team/smores/standards/":   true,
		"https://sites.example.dev/team/smores/plan":         true,
	} {
		if _, got := s.Links[u]; got != want {
			t.Errorf("%s: listed %v, want %v", u, got, want)
		}
	}
}

// ARTIFACTS lists what a chat published or opened: one listing of every artifact added 62 keys, and links in test code
// being written showed as the newest artifacts (audit 2026-12-08). A listing and a file's contents add none.
func TestOnlyPublishedOrOpenedArtifactsAreListed(t *testing.T) {
	s := New("arts")
	feedAll(t, s, prompt(0, "make the page"),
		call(time.Second, "l1", "mcp__claude-artifacts__list_artifacts", map[string]any{}),
		result(2*time.Second, "l1", `[{"title":"Old one","url":"https://claude.ai/artifact/aaaaaaaaaaaaaaaaaaaaa1"},`+
			`{"title":"Older","url":"https://claude.ai/artifact/aaaaaaaaaaaaaaaaaaaaa2"}]`),
		call(3*time.Second, "w1", "Write", map[string]any{"file_path": "/tmp/x/sheet_test.go",
			"content": `url := "https://claude.ai/artifact/0b8e5d9e"`}),
		result(4*time.Second, "w1", "File created"),
		call(5*time.Second, "e1", "Edit", map[string]any{"file_path": "/tmp/x/a_test.go",
			"old_string": "x", "new_string": `"https://claude.ai/artifact/5c1d2e3f"`}),
		result(6*time.Second, "e1", "ok"),
		call(7*time.Second, "p1", "mcp__claude-artifacts__publish_version", map[string]any{"title": "Q4 plan", "content": "<!DOCTYPE html>"}),
		result(8*time.Second, "p1", `{"slug":"s1","url":"https://claude.ai/artifact/bbbbbbbbbbbbbbbbbbbbb1"}`),
		call(9*time.Second, "r1", "mcp__claude-artifacts__read_artifact", map[string]any{"slug": "s2"}),
		result(10*time.Second, "r1", `{"title":"Their page","url":"https://claude.ai/artifact/ccccccccccccccccccccc1"}`))
	want := map[string]string{
		"https://claude.ai/artifact/bbbbbbbbbbbbbbbbbbbbb1": "Q4 plan",
		"https://claude.ai/artifact/ccccccccccccccccccccc1": "Their page",
	}
	if len(s.Links) != len(want) {
		t.Errorf("links %v, want only the published and the opened one", s.Links)
	}
	for u, title := range want {
		if _, ok := s.Links[u]; !ok || s.Titles[u] != title {
			t.Errorf("%s: listed %v, title %q, want %q", u, ok, s.Titles[u], title)
		}
	}
}
