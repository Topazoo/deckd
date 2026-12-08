package replay

import (
	"bytes"
	"strings"
	"testing"

	"github.com/topazoo/deckd/internal/engine/live"
)

// The exchange of tools/replay/ADAPTER.md on made-up records: answers in order, nothing for reset and feed, null for
// a session never fed, the view's shape as the harness reads it, and the stop at bye.
func TestServeSpeaksTheHarnessExchange(t *testing.T) {
	in := strings.Join([]string{
		`{"op":"hello"}`,
		`{"op":"feed","session":"a","record":{"type":"user","timestamp":"2026-12-01T10:00:00.000Z","turnOrigin":"human","message":{"content":"ship it"},"t":1796119200000}}`,
		`{"op":"feed","session":"a","record":{"type":"assistant","timestamp":"2026-12-01T10:01:00.000Z","message":{"id":"m1","model":"claude-x","stop_reason":"end_turn","content":[{"type":"text","text":"Done.\n\n! gh pr merge 12 --squash --repo acme/app"}]}}}`,
		`{"op":"view","session":"a","now":1796119320000,"agent":{"status":"idle"}}`,
		`{"op":"view","session":"nobody","now":1796119320000,"agent":null}`,
		`{"op":"feed","session":"b","record":{"type":"user","timestamp":"2026-12-01T10:00:00.000Z","turnOrigin":"human","message":{"content":"look"}}}`,
		`{"op":"feed","session":"b","record":{"type":"assistant","timestamp":"2026-12-01T10:00:30.000Z","message":{"id":"m2","stop_reason":"end_turn","content":[{"type":"text","text":"Found it. Should I merge #44?"}]}}}`,
		`{"op":"feed","session":"a","record":{"type":"user","timestamp":"2026-12-01T10:03:00.000Z","turnOrigin":"human","message":{"content":"and the next"}}}`,
		`{"op":"views","now":1796119440000,"items":[{"session":"a","agent":{"status":"busy"}},{"session":"nobody","agent":null},{"session":"b","agent":{"status":"idle"}}]}`,
		`not json`,
		`{"op":"dance"}`,
		`{"op":"reset"}`,
		`{"op":"view","session":"a","now":1796119440000,"agent":null}`,
		`{"op":"bye"}`,
		`{"op":"hello"}`,
	}, "\n") + "\n"
	var out bytes.Buffer
	r := live.NewReplay(-1)
	if err := Serve(strings.NewReader(in), &out, r); err != nil {
		t.Fatal(err)
	}
	want := []string{
		`{"ok":true,"engine":"go","protocol":1}`,
		`{"lane":"decide","state":"MERGE","since":1796119260000,"ask":null,"gates":[{"kind":"merge","verb":"MERGE","ref":"12","repo":"acme/app","cmd":"gh pr merge 12 --squash --repo acme/app"}]}`,
		`null`,
		`{"views":[{"lane":"work","state":"WORKING","since":1796119380000,"ask":null,"gates":[]},null,{"lane":"turn","state":"YOUR TURN","since":1796119230000,"ask":{"verb":"MERGE","obj":"#44"},"gates":[]}]}`,
		`{"error":"bad json"}`,
		`{"error":"unknown op dance"}`,
		`null`,
	}
	got := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
	if len(got) != len(want) {
		t.Fatalf("got %d answers, want %d:\n%s", len(got), len(want), out.String())
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("answer %d:\n got  %s\n want %s", i, got[i], want[i])
		}
	}
	if fed, bad := r.Lines(); fed != 5 || bad != 0 {
		t.Errorf("lines fed %d, unreadable %d; want 5 and 0", fed, bad)
	}
}

// A record the model cannot decode is counted, and the session carries on.
func TestServeCountsUnreadableRecords(t *testing.T) {
	in := `{"op":"feed","session":"a","record":{"type":"user","isMeta":"yes"}}` + "\n" +
		`{"op":"view","session":"a","now":0,"agent":null}` + "\n"
	var out bytes.Buffer
	r := live.NewReplay(-1)
	if err := Serve(strings.NewReader(in), &out, r); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(out.String()); got != `{"lane":"quiet","state":"IDLE","since":null,"ask":null,"gates":[]}` {
		t.Errorf("view after an unreadable record: %s", got)
	}
	if fed, bad := r.Lines(); fed != 1 || bad != 1 {
		t.Errorf("lines fed %d, unreadable %d; want 1 and 1", fed, bad)
	}
}
