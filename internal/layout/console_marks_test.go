package layout

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/config"
)

func markInput() Input {
	in := Input{Mem: NewMemory(), Now: t0, Cfg: &config.Config{Console: true}}
	in.Apps.Call = apps.Call{App: "meet", Joined: true, Since: t0.Add(-time.Hour - 7*time.Second), URL: "https://example.invalid/private-meeting"}
	return in
}

func TestMeetingMarksRecapUsesOnlyElapsedTimesAndKinds(t *testing.T) {
	in := markInput()
	d, a, recap := meetingMarks(in)
	if d.Tap == nil || a.Tap == nil || recap.Tap != nil {
		t.Fatal("empty active call should offer only the two marks")
	}
	if !in.Mem.MarkMeeting(in.Apps, a.Tap.ID, a.Tap.Text, t0, t0) ||
		!in.Mem.MarkMeeting(in.Apps, d.Tap.ID, d.Tap.Text, in.Apps.Call.Since.Add(63*time.Second), t0) {
		t.Fatal("mark refused")
	}
	d, a, recap = meetingMarks(in)
	const want = "## Meeting markers\n\n- `00:01:03` **Decision**\n- [ ] `01:00:07` **Action**\n"
	if d.Face.State != "1 marked" || a.Face.State != "1 marked" || recap.Tap == nil || recap.Tap.Kind != "copy" || recap.Tap.Text != want {
		t.Fatalf("unexpected recap %+v", recap.Tap)
	}
	path := filepath.Join(t.TempDir(), "spots.json")
	if err := in.Mem.Save(path); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != `{"chats":{},"seen":{},"later":{}}` {
		t.Fatalf("unexpected persistent data %s (%v)", data, err)
	}
}

func TestMeetingRecapEndsOffPageAndExpires(t *testing.T) {
	in := markInput()
	id := in.Apps.Call.ID()
	in.Mem.MarkMeeting(in.Apps, id, "Action", in.Now, in.Now)
	in.Apps.Call = apps.Call{}
	in.View.Name = "home"
	in.Mem.observe(in)
	in.Now = t0.Add(time.Hour - time.Second)
	d, a, recap := meetingMarks(in)
	if d.Tap != nil || a.Tap != nil || recap.Tap == nil || !strings.HasPrefix(recap.Face.State, "Last") {
		t.Fatal("ended meeting should retain only its recap")
	}
	in.Now = t0.Add(time.Hour)
	in.Mem.observe(in)
	_, _, recap = meetingMarks(in)
	if recap.Tap != nil || in.Mem.marks.id != "" {
		t.Fatal("ended recap outlived one hour")
	}
}

func TestMeetingMarksRejectChangedAmbiguousAndMissingTimers(t *testing.T) {
	in := markInput()
	id := in.Apps.Call.ID()
	in.Mem.MarkMeeting(in.Apps, id, "Decision", t0, t0)
	in.Apps.Granola = apps.Granola{Known: true, Recording: true, Since: t0.Add(-time.Minute), Observed: t0}
	in.Apps.Call.Ambiguous = true
	for _, err := range []string{"", "MULTIPLE CALLS"} {
		in.Apps.Call.Err = err
		d, a, r := meetingMarks(in)
		if d.Tap != nil || a.Tap != nil || r.Tap != nil || in.Mem.MarkMeeting(in.Apps, id, "Decision", t0, t0) {
			t.Fatal("ambiguous call accepted a mark or copy")
		}
		in.Apps.Call.Ambiguous = false
	}
	in.Apps.Call.Err = ""
	in.Apps.Call.URL = "https://example.invalid/new"
	in.Mem.observe(in)
	if in.Mem.marks.id != "" || in.Mem.MarkMeeting(in.Apps, id, "Decision", t0, t0) {
		t.Fatal("markers crossed calls")
	}
	in.Apps.Call.Since = time.Time{}
	d, a, _ := meetingMarks(in)
	if d.Tap != nil || a.Tap != nil || d.Face.State != "No timer" {
		t.Fatal("invented a clock for a call")
	}
}

func TestMeetingMarksStandaloneUsesFreshIndependentInputClock(t *testing.T) {
	in := markInput()
	in.Mem.MarkMeeting(in.Apps, in.Apps.Call.ID(), "Decision", t0, t0)
	in.Apps.Call = apps.Call{}
	in.Apps.Granola = apps.Granola{Known: true, Recording: true, Observed: t0, Since: t0.Add(-43 * time.Second)}
	d, a, r := meetingMarks(in)
	if d.Face.State != "Tap to mark" || r.Tap == nil || !strings.HasPrefix(r.Face.State, "Last") {
		t.Fatal("ongoing Granola replaced a call recap prematurely")
	}
	if !in.Mem.MarkMeeting(in.Apps, a.Tap.ID, "Action", t0, t0) {
		t.Fatal("standalone input mark refused")
	}
	_, _, r = meetingMarks(in)
	if !strings.Contains(r.Tap.Text, "00:00:43") || strings.Contains(r.Tap.Text, "Decision") {
		t.Fatal("call and standalone activity mixed")
	}
	in.Now = t0.Add(time.Minute)
	d, a, _ = meetingMarks(in)
	if d.Tap != nil || a.Tap != nil {
		t.Fatal("stale input accepted marks")
	}
}

func TestMeetingMarksNewStandaloneSessionSupersedesOldCall(t *testing.T) {
	in := markInput()
	in.Mem.MarkMeeting(in.Apps, in.Apps.Call.ID(), "Action", t0, t0)
	in.Apps.Call = apps.Call{}
	in.Now = t0.Add(time.Minute)
	in.Apps.Granola = apps.Granola{Known: true, Recording: true, Observed: in.Now, Since: in.Now.Add(-time.Second)}
	d, _, r := meetingMarks(in)
	if d.Tap == nil || r.Tap != nil {
		t.Fatal("new standalone input inherited the last call")
	}
}
