package model

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func runRefs(os []Offer) []string {
	var out []string
	for _, o := range os {
		out = append(out, o.Kind+" "+o.Verb+" "+o.Repo+" "+o.Ref+" "+o.Cmd)
	}
	return out
}

// Note 96: a reply that says a deployment waits for your approval, with the run's link, offers that run; whether it
// really waits is GitHub's to say, so any run link counts.
func TestARunLinkInAReplyIsOffered(t *testing.T) {
	text := "widgets #31 is merged. The release workflow built the package, and its publish job now waits for a " +
		"production approval.\n\nApprove it here: https://github.com/acme/widgets/actions/runs/9100200300"
	got := runRefs(RunLinksIn(text))
	want := []string{"deployment APPROVE acme/widgets 9100200300 https://github.com/acme/widgets/actions/runs/9100200300"}
	if !slices.Equal(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestRunLinksAreReadOnceInEachForm(t *testing.T) {
	text := "See https://github.com/acme/widgets/actions/runs/123/job/456, or (https://github.com/acme/widgets/actions/runs/123). " +
		"Bold: **https://github.com/acme/widgets/actions/runs/123**, linked: [the run](https://github.com/acme/widgets/actions/runs/123). " +
		"Attempt: https://github.com/acme/widgets/actions/runs/123/attempts/2. Also https://github.com/acme/gadgets.js/actions/runs/9?pr=4#summary"
	got := runRefs(RunLinksIn(text))
	want := []string{
		"deployment APPROVE acme/widgets 123 https://github.com/acme/widgets/actions/runs/123",
		"deployment APPROVE acme/gadgets.js 9 https://github.com/acme/gadgets.js/actions/runs/9",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestLinksThatAreNotRunsAreNotOffered(t *testing.T) {
	for _, text := range []string{
		"http://github.com/acme/widgets/actions/runs/123",
		"https://github.example.com/acme/widgets/actions/runs/123",
		"https://github.com/acme/widgets/pull/123",
		"https://github.com/acme/widgets/actions/runs/abc",
		"https://github.com/acme/widgets/actions/runs/123/usage",
		"https://github.com/acme/widgets/actions/runs/1234567890123456789",
		"https://github.com/acme/widgets/actions/workflows/publish.yml",
		"https://github.com.example.net/acme/widgets/actions/runs/123",
		"https://user@github.com/acme/widgets/actions/runs/123",
	} {
		if got := RunLinksIn(text); len(got) != 0 {
			t.Errorf("%s offered %q", text, runRefs(got))
		}
	}
}

// The link reader checks each link itself too, not only the pattern that finds it in a reply.
func TestTheLinkReaderTakesOnlyGitHubRunPages(t *testing.T) {
	for _, link := range []string{"http://github.com/acme/widgets/actions/runs/1", "https://github.example.com/acme/widgets/actions/runs/1",
		"https://user@github.com/acme/widgets/actions/runs/1", "https://github.com/acme/widgets/actions/runs/1/logs"} {
		if o, ok := runOffer(link); ok {
			t.Errorf("%s read as %+v", link, o)
		}
	}
	if o, ok := runOffer("https://github.com/acme/widgets/actions/runs/1/attempts/2"); !ok || o.Cmd != "https://github.com/acme/widgets/actions/runs/1" {
		t.Fatalf("an attempt's page: %+v %v", o, ok)
	}
}

// A CI report can list many runs: the last three are kept, where a reply puts what it asks of you.
func TestAReplyOffersItsLastThreeRuns(t *testing.T) {
	var b strings.Builder
	for _, id := range []string{"1", "2", "3", "4", "5"} {
		b.WriteString("run https://github.com/acme/widgets/actions/runs/" + id + "\n")
	}
	var ids []string
	for _, o := range RunLinksIn(b.String()) {
		ids = append(ids, o.Ref)
	}
	if !slices.Equal(ids, []string{"3", "4", "5"}) {
		t.Fatalf("kept %v", ids)
	}
}

// The run is offered at the turn's end, with the reply's commands, and goes when you next prompt the chat.
func TestARunLinkIsOfferedWhenTheTurnEnds(t *testing.T) {
	s := New("x")
	reply := "Publish waits for your production approval.\n\nApprove it here: https://github.com/acme/widgets/actions/runs/77"
	s.Feed([]byte(`{"type":"user","timestamp":"2026-12-10T09:00:00Z","message":{"role":"user","content":"publish it"}}`))
	s.Feed(assistantLine(t, "2026-12-10T09:14:05Z", reply))
	if len(s.Offers) != 1 || s.Offers[0].Kind != "deployment" || s.Offers[0].Ref != "77" {
		t.Fatalf("offers %+v", s.Offers)
	}
	if v := s.View("idle", s.EndedAt); v.Lane != LaneDecide || v.State != "APPROVE" {
		t.Fatalf("view %+v: the engine offers it; live leaves it out until GitHub says it waits on you", v)
	}
	s.Feed([]byte(`{"type":"user","timestamp":"2026-12-10T09:20:00Z","message":{"role":"user","content":"thanks"}}`))
	if len(s.Offers) != 0 {
		t.Fatalf("offers after your prompt: %+v", s.Offers)
	}
}

func assistantLine(t *testing.T, at, text string) []byte {
	t.Helper()
	b, err := json.Marshal(map[string]any{"type": "assistant", "timestamp": at, "message": map[string]any{"role": "assistant",
		"stop_reason": "end_turn", "content": []map[string]any{{"type": "text", "text": text}}}})
	if err != nil {
		t.Fatal(err)
	}
	return b
}
