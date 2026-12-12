package layout

import (
	"fmt"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/engine/gates"
)

// What an extension reads of the chats' commands says what each COMMANDS key says, newest chat first: a run waiting
// for approval that a hold would approve is ready; a merge whose PR is not read yet is not, and says why; a command
// whose kind of hold is off in the settings is not, with nothing to say (its key only copies it).
func TestCommandsAreAsTheirKeysSay(t *testing.T) {
	a := withRun(ready(chat("aa01", "release", "decide", "APPROVE", 3*time.Minute)), waitingFor("production"))
	a.Tty = ""
	b := withGate(chat("bb02", "widgets", "decide", "MERGE?", time.Minute), "gh pr merge 12 --repo acme/widgets --squash", nil)
	c := withGate(chat("cc03", "tidy", "turn", "YOUR TURN", 2*time.Minute), "ls -la", nil)
	x := gatesOn(t, snapOf(a, b, c), "deploy", "merge")
	got := Commands(x)
	if len(got) != 3 || got[0].Chat != "bb02" || got[1].Chat != "cc03" || got[2].Chat != "aa01" {
		t.Fatalf("commands %+v: want all three, newest chat first", got)
	}
	if d := got[2]; !d.Ready || d.Why != "" || d.Kind != "deployment" || d.Verb != "APPROVE" {
		t.Errorf("a run to approve: %+v", d)
	}
	if m := got[0]; m.Ready || m.Why != "PR NOT READ YET" || m.Kind != gates.Merge || m.Verb != "MERGE" ||
		m.Text != "gh pr merge 12 --repo acme/widgets --squash" {
		t.Errorf("a merge whose PR is not read: %+v", m)
	}
	if r := got[1]; r.Ready || r.Why != "" || r.Text != "ls -la" || r.Verb != "RUN" || r.Kind != "command" {
		t.Errorf("a command with running off: %+v", r)
	}

	x.Apps.Call = apps.Call{App: "meet"} // its waiting room
	if InCall(x) {
		t.Error("a Meet waiting room is not a call yet")
	}
	x.Apps.Call.Joined = true
	if !InCall(x) {
		t.Error("in a Meet call")
	}
}

// An extension reads each command's kind as the chat offered it, one meaning for each word the protocol lists, never
// the engine's own gate kinds (raw).
func TestCommandKindsAreWhatTheChatOffered(t *testing.T) {
	for i, c := range []struct{ cmd, want string }{
		{"gh pr merge 12 --repo acme/widgets --squash", "merge"},
		{"gh pr comment 31 --repo acme/infra --body 'atlantis apply -d stacks/web'", "apply"},
		{"gh pr review 12 --repo acme/widgets --approve", "approve"},
		{"gh workflow run deploy.yml --repo acme/widgets", "deploy"},
		{"gh release create v1.4.0 --repo acme/widgets", "release"},
		{"aws sso login --profile staging", "sso"},
		{"bash scripts/ship.sh --release", "script"},
		{"npm test", "command"},
		{"gh pr merge 11 -R acme/widgets --squash && gh pr merge 12 -R acme/widgets --squash", "batch"},
	} {
		s := withGate(chat(fmt.Sprintf("c%02d", i), "work", "decide", "RUN", time.Minute), c.cmd, nil)
		got := Commands(gatesOn(t, snapOf(s), "merge"))
		if len(got) != 1 || got[0].Kind != c.want {
			t.Errorf("%s: %+v, want kind %s", c.cmd, got, c.want)
		}
	}
	a := withRun(ready(chat("dd04", "release", "decide", "APPROVE", time.Minute)), waitingFor("production"))
	if got := Commands(gatesOn(t, snapOf(a), "deploy")); len(got) != 1 || got[0].Kind != "deployment" {
		t.Errorf("a run waiting for approval: %+v", got)
	}
}
