package layout

import (
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/render"
)

func pastMeeting(t *testing.T, kinds ...string) Input {
	t.Helper()
	in := markInput()
	in.View.Name = "consolemeeting"
	for i, kind := range kinds {
		if !in.Mem.MarkMeeting(in.Apps, in.Apps.Call.ID(), kind, in.Apps.Call.Since.Add(time.Duration(i+1)*time.Minute), in.Now) {
			t.Fatalf("could not mark %s", kind)
		}
	}
	if _, ok := meetingReviewKey(in); ok {
		t.Fatal("review visible in a live call")
	}
	in.Apps.Call = apps.Call{}
	in.Mem.observe(in)
	in.Now = in.Now.Add(3 * time.Minute)
	k, ok := meetingReviewKey(in)
	if !ok || k.Tap == nil || k.Tap.View != "consolemeeting" || k.Face.State != "3m ago" {
		t.Fatalf("missing after-call review %+v", k)
	}
	in.View.ID = k.Tap.ID
	return in
}

func TestMeetingReviewUniversalPageAndLobby(t *testing.T) {
	in := pastMeeting(t, "Decision", "Action", "Action")
	id := in.View.ID
	in.View.ID = ""
	menu := Layout(in)
	if k := menu[1]; k.Tap == nil || k.Tap.View != "consolemeeting" || k.Tap.ID != id || menu[9].Tap.Kind != "copy" {
		t.Fatal("review must replace Rescan while keeping one-tap recap")
	}
	in.Apps.Call = apps.Call{App: "meet", URL: "https://example.invalid/lobby"}
	menu = Layout(in)
	if menu[1].Tap == nil || menu[1].Tap.Kind != "callfront" || menu[10].Tap == nil || menu[10].Tap.ID != id {
		t.Fatal("review displaced lobby access")
	}
	in.View.ID = id
	in.View.Page = 1
	keys := Layout(in)
	if keys[0].Tap.Kind != "back" || keys[7].Face.Name != "Timeline" || keys[12].Face.State != "00:02:00" {
		t.Fatal("meeting page did not route to timeline")
	}
	for i, k := range keys {
		if _, over := render.DrawAt(k.Face, 72); len(over) > 0 {
			t.Errorf("key %d: %v", i, over)
		}
	}
	in.Apps.Call = apps.Call{App: "teams", Joined: true, Since: in.Now, Mic: "on"}
	live := Layout(in)
	if live[1].Tap == nil || live[1].Tap.Kind != "callfront" || live[7].Tap.Kind != "meetingMark" || live[14].Tap.Kind != "call" {
		t.Fatal("new meeting did not immediately restore fixed live controls")
	}
}

func TestMeetingReviewCopiesOnlyLocalMarkedData(t *testing.T) {
	in := pastMeeting(t, "Decision", "Action", "Action")
	keys, ok := meetingReviewPage(in)
	if !ok {
		t.Fatal("missing review page")
	}
	_, _, original := meetingMarks(in)
	if original.Tap == nil || keys[2].Tap.Text != original.Tap.Text {
		t.Fatal("one-tap recap changed")
	}
	for i, k := range keys {
		if k.Face.Kind == face.Blank || k.Hold != nil || k.DoubleTap != nil {
			t.Fatalf("unexpected control at %d", i)
		}
		if k.Tap == nil {
			continue
		}
		switch k.Tap.Kind {
		case "back", "page":
		case "copy":
			if !strings.HasPrefix(k.Ident, "meeting:recap:") || k.Tap.Text == "" ||
				in.Mem.MeetingRecap(in.Apps, k.Tap.ID, in.Now) != k.Tap.Text {
				t.Fatalf("copy bypasses revalidation at %d", i)
			}
			for _, private := range []string{"example.invalid", "private-meeting", in.Mem.marks.id} {
				if strings.Contains(k.Tap.Text, private) {
					t.Errorf("private target in copy at %d", i)
				}
			}
		default:
			t.Fatalf("external action on review: %s", k.Tap.Kind)
		}
	}
	for _, i := range []int{3, 4} {
		if !strings.Contains(keys[i].Tap.Text, original.Tap.Text) || !strings.Contains(keys[i].Tap.Text, "ask me to paste") {
			t.Errorf("incomplete follow-up prompt at %d", i)
		}
	}
	if keys[3].Tap.Text == keys[4].Tap.Text || strings.Contains(keys[5].Tap.Text, "Action") || strings.Contains(keys[6].Tap.Text, "Decision") {
		t.Fatal("follow-up choices not distinct")
	}
}

func TestMeetingReviewTimelineAndBoundaries(t *testing.T) {
	in := pastMeeting(t, "Decision", "Action", "Decision")
	first, _ := meetingReviewPage(in)
	if first[10].Tap != nil || first[11].Face.Name != "Start" || first[12].Face.State != "00:01:00" || first[14].Tap.Page != 1 {
		t.Fatal("missing start boundary or initial selection")
	}
	in.View.Page = first[14].Tap.Page
	middle, _ := meetingReviewPage(in)
	if middle[10].Tap.Page != 0 || middle[14].Tap.Page != 2 || middle[12].Face.Name != "Action" ||
		middle[12].Tap.Text != "- [ ] `00:02:00` **Action**\n" {
		t.Fatal("wrong selected mark")
	}
	in.View.Page = middle[14].Tap.Page
	last, _ := meetingReviewPage(in)
	if last[14].Tap != nil || last[13].Face.Name != "End" || last[13].Face.State != "01:00:07" {
		t.Fatal("missing end boundary")
	}
	single := pastMeeting(t, "Decision")
	keys, _ := meetingReviewPage(single)
	if keys[6].Tap != nil || keys[10].Tap != nil || keys[14].Tap != nil {
		t.Fatal("single mark exposes empty copies or steps")
	}
}

func TestMeetingReviewRefusesStaleTargetsAndCopies(t *testing.T) {
	for _, scenario := range []string{"expired", "multiple", "new call", "new input"} {
		t.Run(scenario, func(t *testing.T) {
			in := pastMeeting(t, "Decision")
			keys, _ := meetingReviewPage(in)
			switch scenario {
			case "expired":
				in.Now = t0.Add(time.Hour)
			case "multiple":
				in.Apps.Call = apps.MultipleCalls()
			case "new call":
				in.Apps.Call = apps.Call{App: "zoom", Joined: true, Since: in.Now}
			case "new input":
				in.Apps.Granola = apps.Granola{Known: true, Recording: true, Observed: in.Now, Since: in.Now}
			}
			if _, ok := meetingReviewPage(in); ok {
				t.Fatal("continued showing a stale review")
			}
			for _, i := range []int{2, 3, 4, 5, 12} {
				if text := in.Mem.MeetingRecap(in.Apps, keys[i].Tap.ID, in.Now); text != "" {
					t.Errorf("stale copy %d accepted", i)
				}
			}
		})
	}
}

func TestMeetingReviewOnHome(t *testing.T) {
	in := pastMeeting(t, "Decision", "Action", "Action")
	in.View = View{Name: "home"}
	k := consoleMeetingKey(in)
	if k.Face.Name != "Last call" || k.Face.State != "3 marks" || k.Tap == nil || k.Tap.View != "consolemeeting" {
		t.Fatalf("review is undiscoverable: %+v", k)
	}
	in.Now = in.Now.Add(time.Hour)
	if consoleMeetingKey(in).Face.Name != "No meeting" {
		t.Fatal("retained expired timeline on Home")
	}
}
