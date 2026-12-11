package layout

import (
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
	if d := got[2]; !d.Ready || d.Why != "" || d.Kind != gates.Deploy || d.Verb != "APPROVE" {
		t.Errorf("a run to approve: %+v", d)
	}
	if m := got[0]; m.Ready || m.Why != "PR NOT READ YET" || m.Kind != gates.Merge || m.Verb != "MERGE" ||
		m.Text != "gh pr merge 12 --repo acme/widgets --squash" {
		t.Errorf("a merge whose PR is not read: %+v", m)
	}
	if r := got[1]; r.Ready || r.Why != "" || r.Text != "ls -la" || r.Verb != "RUN" {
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
