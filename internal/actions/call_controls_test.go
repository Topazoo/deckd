package actions

import (
	"context"
	"testing"

	"github.com/topazoo/deckd/internal/layout"
)

func TestMeetingControlBoundToTheCallPeopleSaw(t *testing.T) {
	c := meetCall("off", "on", "down")
	c.Share, c.Focus = "off", true
	page := &meetPage{c: c, ignore: true}
	env, ctx := inMeet(t, page)
	for _, a := range []layout.Action{
		{Kind: "call", Text: "mic", Want: "on", ID: "older call"},
		{Kind: "call", Text: "share", Want: "on", ID: "older call"},
		{Kind: "callfront", ID: "older call"},
		{Kind: "leave", ID: "older call"},
	} {
		if got := env.Perform(ctx, a, a.Kind == "leave"); got.OK || got.Word != "CALL CHANGED" {
			t.Fatalf("%+v: %+v", a, got)
		}
	}
	id := env.Apps.State().Call.ID()
	if got := env.Perform(ctx, layout.Action{Kind: "leave", ID: id}, false); got.OK || page.presses() != 0 {
		t.Fatal("a tap reached leave")
	}
	if got := env.Perform(ctx, layout.Action{Kind: "call", Text: "share", Want: "on", ID: id}, false); !got.OK || got.Word != "CHECK MEET" || page.presses() != 1 {
		t.Fatalf("share picker request: %+v", got)
	}
	if got := env.Perform(ctx, layout.Action{Kind: "callfront", ID: id}, false); !got.OK || got.Word != "SENT" || page.presses() != 2 {
		t.Fatalf("focus through paired browser: %+v", got)
	}
}

func TestMeetingUtilitiesOnlyOpenFixedApplications(t *testing.T) {
	env, calls := testEnv(t)
	ctx := context.Background()
	for name, bundle := range map[string]string{"notes": "com.apple.Notes", "calendar": "com.apple.iCal", "zoom": "us.zoom.xos"} {
		a := layout.Action{Kind: "meetingApp", Text: name}
		*calls = nil
		env.DryRun = true
		if got := env.Perform(ctx, a, false); !got.OK || got.Word != "DRY RUN" || len(*calls) != 0 {
			t.Fatalf("preview fired: %+v", got)
		}
		env.DryRun = false
		if got := env.Perform(ctx, a, false); !got.OK || len(*calls) != 1 {
			t.Fatalf("open %s: %+v", name, got)
		}
		if got := (*calls)[0]; got.name != open || len(got.args) != 2 || got.args[0] != "-b" || got.args[1] != bundle {
			t.Fatalf("unexpected command: %+v", got)
		}
	}
	*calls = nil
	if got := env.Perform(ctx, layout.Action{Kind: "meetingApp", Text: "other"}, false); got.OK || len(*calls) != 0 {
		t.Fatal("an unlisted application ran")
	}
}
