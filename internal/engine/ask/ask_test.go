package ask

import "testing"

// Invented recaps shaped like the author's real ones (the same cases as test/ask.test.mjs).
func TestAsks(t *testing.T) {
	cases := []struct{ text, verb, obj string }{
		{"We are fixing the importer; PR #14 has its fixes staged but unsigned, so please approve the 1Password signing prompt. (turn off recaps in /config)", "APPROVE", "signing"},
		{"Next: rerun the merge script with --apply to merge #660.", "MERGE", "#660"},
		{"The plan is clean. Next, you run the atlantis apply on #531 for dev.", "APPLY", "#531"},
		{"Next: run aws sso login for the prod profile and give me the go.", "SIGN IN", ""},
		{"Next is your OK to download the 68 GB model once the PC is back.", "DECIDE", ""},
		{"Next: you publish the 2026.10.28 release with the command above.", "PUBLISH", "release"},
		{"Next: delete the two older Slack drafts and send the new one.", "SEND", "message"},
		{"Next: run /mcp to sign back in to Slack.", "SIGN IN", ""},
		{"Next is merging #216.", "MERGE", "#216"},
	}
	for _, c := range cases {
		a := Ask(c.text)
		if a == nil || a.Verb != c.verb || (c.verb != "SIGN IN" && a.Obj != c.obj) {
			t.Errorf("%q: got %+v, want %s %s", c.text, a, c.verb, c.obj)
		}
	}
}

func TestNotAsks(t *testing.T) {
	for _, s := range []string{"Next: I'll read the background scan and recommend what to clean.", "When queue 5 finishes, I will compare its two arms on the held-out tasks."} {
		if a := Ask(s); a != nil {
			t.Errorf("%q: %+v", s, a)
		}
	}
	if a := Ask("Shall I keep the old table or drop it?"); a == nil || a.Verb != "ANSWER" {
		t.Errorf("question: %+v", a)
	}
}

func TestParts(t *testing.T) {
	if p := NextPart("Done with A. Next: merge #3."); p != "merge #3." {
		t.Errorf("next %q", p)
	}
	if e := Ending("long history merge #1\n\nfinal ask: approve the signing prompt"); e != "final ask: approve the signing prompt" {
		t.Errorf("ending %q", e)
	}
}

func FuzzAsk(f *testing.F) {
	f.Add("Next: merge #12. Then apply #13 (turn off recaps in /config)")
	f.Add("2026.10.28 release?")
	f.Fuzz(func(t *testing.T, s string) {
		_ = Ask(s)
		_ = Ending(s)
	})
}

// A question above a closing status or evidence line is still the reply's ask: 53 of 3,065 real reply endings of two
// or more paragraphs had one there and none in the last, and the deck read "0 waiting" while docs-overhaul asked for
// an approval (audit 2026-12-08). Above the last paragraph only a direct question counts, two paragraphs up at most.
func TestAQuestionAboveAClosingLineIsTheAsk(t *testing.T) {
	text := "I checked the release.\n\nShould I post a short ask in Slack to the approvers?\n\nPR #11 is green and APPROVED. [VERIFIED: gh pr view 11]"
	if r := AskAtEnd(text); r == nil {
		t.Fatal("no ask, want the question's (the rules read it as SEND message)")
	}
	if r := Ask(Ending(text)); r != nil {
		t.Fatalf("the last paragraph alone asks %+v: the test text does not show the case", r)
	}
	for _, no := range []string{
		"Should I start?\n\nI started.\n\nStep one done.\n\nStep two done.",
		"Merged #12 and applied dev.\n\nAll checks green.",
		"Done.",
		"",
	} {
		if r := AskAtEnd(no); r != nil {
			t.Errorf("%q asks %+v, want nothing", no, r)
		}
	}
	if r := AskAtEnd("Report below.\n\nWant me to merge #12?"); r == nil || r.Obj != "#12" {
		t.Errorf("the last paragraph still reads first: %+v", r)
	}
}
