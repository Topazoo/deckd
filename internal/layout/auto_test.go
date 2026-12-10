package layout

import (
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/auto"
	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/face"
)

// Auto-approve: a MORE key when the settings name a colleague; its page shows the switch (a hold) and their pull
// requests with what it makes of each, the ones it would approve first, before it is ever turned on.
func TestAutoApprovePage(t *testing.T) {
	x := inp(t, snapOf(), NewMemory())
	x.View = View{Name: "more"}
	for _, k := range Layout(x) {
		if k.Ident == "more:auto" {
			t.Fatal("an auto-approve key with no colleague in the settings")
		}
	}
	x.Auto = auto.State{Enabled: true, Name: "SAM", Hours: 5, At: x.Now, PRs: []auto.PR{
		{Key: "acme/service-api#7", Repo: "acme/service-api", Number: 7, URL: "https://github.com/acme/service-api/pull/7", Status: auto.Approve},
		{Key: "acme/web#9", Repo: "acme/web", Number: 9, URL: "https://github.com/acme/web/pull/9", Status: auto.Comment},
		{Key: "acme/web#3", Repo: "acme/web", Number: 3, Status: auto.Approved},
		{Key: "acme/web#4", Repo: "acme/web", Number: 4, Status: auto.Mine},
	}, Search: "is:pr is:open author:sam-dev org:acme"}
	var more Key
	for _, k := range Layout(x) {
		if k.Ident == "more:auto" {
			more = k
		}
	}
	if more.Face.Name != "AUTO-APPROVE SAM" || more.Face.State != "OFF" || more.Tap == nil || more.Tap.View != "autoapprove" {
		t.Fatalf("the MORE key: %+v %+v", more.Face, more.Tap)
	}
	x.View = View{Name: "autoapprove"}
	k := Layout(x)
	if k[1].Face.Name != "AUTO-APPROVE SAM" || k[1].Face.State != "OFF" {
		t.Fatalf("title: %+v", k[1].Face)
	}
	if sw := k[2]; sw.Hold == nil || sw.Hold.Kind != "autoApprove" || sw.HoldMs != int(DoHold.Milliseconds()) || sw.Face.State != "HOLD 1 SECOND" || sw.Tap.Kind != "say" {
		t.Fatalf("the switch turns on with a hold and says so on a tap: %+v %+v %+v", sw.Face, sw.Hold, sw.Tap)
	}
	if p := k[3]; p.Face.State != "WOULD APPROVE" || p.Tap == nil || p.Tap.Kind != "url" || p.Tap.URL != "https://github.com/acme/service-api/pull/7" {
		t.Fatalf("a PR it would approve: %+v %+v", p.Face, p.Tap)
	}
	if p := k[4]; p.Face.State != "BOT: COMMENT" {
		t.Fatalf("a PR the bot commented on: %+v", p.Face)
	}
	if d := k[5]; d.Face.Name != "2 ALREADY APPROVED" || d.Tap == nil || d.Tap.URL != "https://github.com/pulls?q=is%3Apr+is%3Aopen+author%3Asam-dev+org%3Aacme" {
		t.Fatalf("approved ones fold into one key that opens them all: %+v %+v", d.Face, d.Tap)
	}

	// On: the page says till when and how many; the switch turns it off; home's MORE key says it is on.
	x.Auto.On, x.Auto.Until = true, x.Now.Add(5*time.Hour)
	x.Auto.Approved = []auto.Approval{{PR: "acme/api#1", SHA: "a", At: x.Now}}
	k = Layout(x)
	if k[1].Face.State != "ON TILL "+clock(x.Auto.Until)+", 1 DONE" || k[2].Hold.Kind != "autoApproveStop" || k[3].Face.State != "APPROVING" {
		t.Fatalf("on: %+v / %+v / %+v", k[1].Face, k[2].Hold, k[3].Face)
	}
	x.View = View{}
	for _, k := range Layout(x) {
		if k.Ident == "more" && (k.Face.State != "APPROVING SAM" || k.Face.StateLane != face.Work) {
			t.Fatalf("home's MORE key while approving: %+v", k.Face)
		}
	}
}

// A place the home grid leaves out is on MORE, so a grid can never put a page out of reach.
func TestMoreHasWhatHomeLeavesOut(t *testing.T) {
	x := inp(t, snapOf(), NewMemory())
	x.View = View{Name: "more"}
	found := map[string]bool{}
	for _, k := range Layout(x) {
		found[k.Ident] = true
	}
	if !found["artifacts"] || found["docs"] {
		t.Fatalf("the default home has no artifacts key, so MORE has one; docs is on home: %v", found)
	}
}

// The Mac's own microphone in a grid without MIC: a key on MORE once its level is read; muted, home's MORE key and a
// call's mic key say so. (With MIC on home, see TestMicAndCameraOnHome.)
func TestMacMicKeys(t *testing.T) {
	x := inp(t, snapOf(), NewMemory())
	x.Cfg = testCfg(t, config.Config{Grid: gridWithoutMic})
	x.View = View{Name: "more"}
	for _, k := range Layout(x) {
		if strings.HasPrefix(k.Ident, "more:macmic") {
			t.Fatal("a mic key before the level was read")
		}
	}
	x.Apps.MacMic = apps.MacMic{Volume: 27, Known: true}
	var on Key
	for _, k := range Layout(x) {
		if k.Ident == "more:macmic:on" {
			on = k
		}
	}
	if on.Face.Name != "MAC MIC ON" || on.Tap == nil || on.Tap.Kind != "macMic" || on.Tap.Text != "off" {
		t.Fatalf("the mic key: %+v %+v", on.Face, on.Tap)
	}
	x.Apps.MacMic.Volume = 0
	x.View = View{}
	for _, k := range Layout(x) {
		// MORE keeps its tap, the page, and says what a hold does: unmute the Mac. It used to say MAC MIC MUTED with
		// no way to act on it, so a press meant to unmute opened MORE (note 58).
		if k.Ident == "more" && (k.Face.Name != "MORE" || k.Face.State != "HOLD TO UNMUTE MIC" || k.Tap == nil || k.Tap.View != "more" ||
			k.Hold == nil || k.Hold.Kind != "macMic" || k.Hold.Text != "on" || k.HoldMs != 1000) {
			t.Fatalf("home's MORE key with the Mac muted: %+v tap %+v hold %+v %d ms", k.Face, k.Tap, k.Hold, k.HoldMs)
		}
	}
	// In a call whose mic is on, with the Mac muted, the call's mic key unmutes the Mac: MORE is out of reach while
	// the call holds the bottom row, and being heard is what the key is for.
	x.Apps.Call = apps.Call{App: "zoom", Mic: "on", Cam: "on"}
	found := false
	for _, k := range Layout(x) {
		if k.Ident == "call:mic:macmuted" {
			found = true
			if k.Face.Name != "MAC MIC MUTED" || k.Tap == nil || k.Tap.Kind != "macMic" || k.Tap.Text != "on" {
				t.Fatalf("the call's mic is on but the Mac is muted: %+v %+v", k.Face, k.Tap)
			}
		}
	}
	if !found {
		t.Fatal("no call mic key for a muted Mac")
	}
	x.Apps.MacMic.Volume = 40
	for _, k := range Layout(x) {
		if k.Ident == "call:mic" && (k.Tap == nil || k.Tap.Kind != "call") {
			t.Fatalf("with the Mac on, the call's mic key works the call: %+v", k.Tap)
		}
	}
}
