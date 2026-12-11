package layout

import (
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/render"
)

// Home's MIC and CAMERA. Out of a call, MIC is the Mac's microphone and CAMERA a label saying there is no
// call. In a call, both are the call's, and the call takes one key, beside them, which opens its page: SLACK keeps its
// place, MORE keeps the corner, and the browsers, under the call's key, are first on MORE. A muted Mac shows on MIC,
// so MORE no longer needs a hold for it.
func TestMicAndCameraOnHome(t *testing.T) {
	x := inp(t, snapOf(), NewMemory())
	k := Layout(x)
	if k[12].Face.Name != "MIC" || k[12].Face.State != "NOT FOUND" || k[12].Face.Kind != face.Flat || k[12].Tap != nil {
		t.Fatalf("MIC with no input level read: %+v %+v", k[12].Face, k[12].Tap)
	}
	if k[13].Face.Name != "CAMERA" || k[13].Face.State != "NO CALL" || k[13].Face.Kind != face.Flat || k[13].Tap != nil {
		t.Fatalf("CAMERA with no call is a label: %+v %+v", k[13].Face, k[13].Tap)
	}

	x.Apps.MacMic = apps.MacMic{Known: true, Volume: 70}
	if k := Layout(x)[12]; k.Face.Name != "MAC MIC ON" || k.Tap == nil || k.Tap.Kind != "macMic" || k.Tap.Text != "off" || k.Ident != "mic:mac" {
		t.Fatalf("MIC with no call mutes the Mac: %+v %+v %s", k.Face, k.Tap, k.Ident)
	}
	x.Apps.MacMic.Volume = 0
	k = Layout(x)
	if k[12].Face.Name != "MAC MIC MUTED" || k[12].Face.Lane != face.Turn || k[12].Tap.Text != "on" || k[12].Ident != "mic:mac" {
		t.Fatalf("MIC with the Mac muted: %+v %+v %s", k[12].Face, k[12].Tap, k[12].Ident)
	}
	if k[14].Ident != "more" || k[14].Hold != nil || k[14].Face.State != "" {
		t.Fatalf("MORE needs no hold to unmute: MIC is on home: %+v hold %+v", k[14].Face, k[14].Hold)
	}
	x.View = View{Name: "more"}
	for _, key := range Layout(x) {
		if strings.HasPrefix(key.Ident, "more:macmic") {
			t.Fatalf("MORE repeats the Mac's mic that MIC shows: %+v", key.Face)
		}
	}
	x.View = View{}
	x.Apps.MacMic.Volume = 70

	x.Apps.Call = apps.Call{App: "zoom", Mic: "on", Cam: "on", Share: "off", Hand: "down", Leave: true, Since: x.Now.Add(-12 * time.Minute)}
	k = Layout(x)
	if k[10].Ident != "slack" || k[14].Ident != "more" {
		t.Fatalf("SLACK and MORE keep their places in a call: %s %s", k[10].Ident, k[14].Ident)
	}
	if k[12].Face.Name != "MIC ON" || k[12].Tap.Kind != "call" || k[12].Tap.Text != "mic" || k[12].Tap.Want != "off" || k[12].Ident != "call:mic" {
		t.Fatalf("MIC in a call is the call's: %+v %+v", k[12].Face, k[12].Tap)
	}
	if k[13].Face.Name != "CAMERA ON" || k[13].Tap.Text != "cam" || k[13].Tap.Want != "off" {
		t.Fatalf("CAMERA in a call is the call's: %+v %+v", k[13].Face, k[13].Tap)
	}
	if k[11].Face.Name != "ZOOM CALL" || k[11].Face.State != "IN CALL 12M" || k[11].Face.Mark != face.MarkPage || k[11].Tap.View != "call" || k[11].Ident != "call:page" {
		t.Fatalf("the call, in the browsers' place, opens its page: %+v %+v", k[11].Face, k[11].Tap)
	}
	x.View = View{Name: "more"}
	if p := Layout(x); p[2].Ident != "browser" || p[2].Tap == nil || p[2].Tap.View != "browser" {
		t.Fatalf("the browsers, under the call's key, are first on MORE: %s %+v", p[2].Ident, p[2].Face)
	}
	x.View = View{}

	x.Apps.Call.Mic, x.Apps.Call.Cam, x.Apps.Call.Share = "off", "off", "on"
	x.Apps.Call.Since = x.Now.Add(-14 * time.Minute)
	k = Layout(x)
	if k[12].Face.Name != "MUTED" || k[12].Tap.Want != "on" || k[13].Face.Name != "CAMERA OFF" || k[13].Tap.Want != "on" || k[11].Face.State != "SHARING · 14M" {
		t.Fatalf("muted, camera off, sharing: %+v / %+v / %+v", k[12].Face, k[13].Face, k[11].Face)
	}
	for i, key := range k[10:] {
		if _, over := render.Draw(key.Face); len(over) > 0 {
			t.Errorf("key %d draws with words left out: %+v", 10+i, over)
		}
	}

	// A call the deck cannot read: MIC falls back to the Mac's microphone, which mutes any app; CAMERA says what to
	// turn on; the call's key still opens its page.
	x.Apps.Call = apps.Call{App: "zoom", Err: "ACCESSIBILITY", Since: x.Now.Add(-time.Minute)}
	k = Layout(x)
	if k[12].Face.Name != "MAC MIC ON" || k[13].Tap == nil || k[13].Tap.Kind != "settings" || k[13].Tap.Text != "accessibility" || k[11].Ident != "call:page" {
		t.Fatalf("unreadable call: %+v / %+v / %+v", k[12].Face, k[13].Face, k[11].Face)
	}

	// A Meet meeting open in a tab the extension does not report: no call the deck can work, so MIC is the Mac's and
	// CAMERA cannot tell, and brings the tab forward like GO TO MEET, in the call's place.
	x.Apps.Call = apps.Call{}
	x.Apps.Browser.Tabs = []apps.Tab{{App: "Dia", Window: "w1", ID: "t9", Title: "Meet - abc-defg-hij", URL: "https://meet.google.com/abc-defg-hij", Opened: x.Now.Add(-2 * time.Minute)}}
	k = Layout(x)
	if k[12].Face.Name != "MAC MIC ON" || k[13].Face.Name != "CAMERA: CAN'T TELL" || k[13].Face.State != "TAP TO SEE MEET" ||
		k[13].Tap == nil || k[13].Tap.Kind != "tab" || k[13].Tap.ID != "Dia/w1/t9" || k[11].Ident != "call:meettab" || k[14].Ident != "more" {
		t.Fatalf("Meet tab without the extension: %+v %+v / %s %s", k[13].Face, k[13].Tap, k[11].Ident, k[14].Ident)
	}
}

// The call's page: mic, camera and sharing the screen first, then the hand, leaving on a hold and the call
// itself, with MORE in the corner it has on home. Sharing in Zoom is read from its menu, and CAN'T TELL when the menu
// shows no item the deck knows; Meet and Teams have no share key, as the deck cannot share there.
func TestTheCallPage(t *testing.T) {
	x := inp(t, snapOf(), NewMemory())
	x.Apps.MacMic = apps.MacMic{Known: true, Volume: 70}
	x.Apps.Call = apps.Call{App: "zoom", Mic: "on", Cam: "on", Share: "off", Hand: "down", Leave: true, Since: x.Now.Add(-12 * time.Minute)}
	x.View = View{Name: "call"}
	p := Layout(x)
	names := func(p [N]Key) string {
		var out []string
		for _, k := range p[2:] {
			if k.Face.Name != "" {
				out = append(out, k.Face.Name+" / "+k.Face.State)
			}
		}
		return strings.Join(out, "\n")
	}
	want := "MIC ON / TAP TO MUTE\nCAMERA ON / TAP TO STOP\nSHARE SCREEN / PICK WHAT TO SHOW\nRAISE HAND / \nLEAVE CALL / HOLD 1 SECOND\nGO TO ZOOM / IN CALL 12M\nMORE / "
	if p[1].Face.Name != "ZOOM CALL" || p[1].Face.State != "IN CALL 12M" || names(p) != want {
		t.Fatalf("the page: %+v\n%s\nwant\n%s", p[1].Face, names(p), want)
	}
	if share := p[4]; share.Tap == nil || share.Tap.Kind != "call" || share.Tap.Text != "share" || share.Tap.Want != "on" || share.Face.Mark != face.MarkOut {
		t.Fatalf("SHARE SCREEN opens Zoom's picker: %+v %+v", share.Face, share.Tap)
	}
	if leave := p[6]; leave.Hold == nil || leave.Hold.Kind != "leave" || leave.Tap == nil || leave.Tap.Kind != "say" {
		t.Fatalf("leaving takes a hold: %+v", leave)
	}
	if more := p[14]; more.Ident != "more" || more.Tap == nil || more.Tap.View != "more" {
		t.Fatalf("MORE keeps its corner: %+v", more)
	}
	for i, k := range p {
		if _, over := render.Draw(k.Face); len(over) > 0 {
			t.Errorf("key %d draws with words left out: %+v", i, over)
		}
	}

	x.Apps.Call.Share, x.Apps.Call.Since = "on", x.Now.Add(-14*time.Minute)
	p = Layout(x)
	if p[1].Face.State != "SHARING · 14M" || p[4].Face.Name != "SHARING" || p[4].Face.State != "TAP TO STOP" || p[4].Tap.Want != "off" || p[4].Ident != "call:share" {
		t.Fatalf("sharing: %+v / %+v %+v", p[1].Face, p[4].Face, p[4].Tap)
	}

	x.Apps.Call.Share = "" // Zoom's menu showed no sharing item
	if k := Layout(x)[4]; k.Face.Name != "SHARE: CAN'T TELL" || k.Face.State != "TAP TO SEE ZOOM" || k.Tap.Kind != "callfront" {
		t.Fatalf("sharing the deck cannot read: %+v %+v", k.Face, k.Tap)
	}

	x.Apps.Call = apps.Call{App: "meet", URL: "https://meet.google.com/abc-defg-hij", Joined: true, Mic: "off", Cam: "on", Since: x.Now.Add(-3 * time.Minute)}
	p = Layout(x)
	want = "MUTED / TAP TO UNMUTE\nCAMERA ON / TAP TO STOP\nGO TO MEET / IN CALL 3M\nMORE / "
	if p[1].Face.Name != "MEET CALL" || names(p) != want || p[4].Face.Name != "GO TO MEET" {
		t.Fatalf("a Meet call without hand or leave: %+v\n%s\nwant\n%s", p[1].Face, names(p), want)
	}

	x.Apps.Call = apps.Call{}
	if p := Layout(x); p[1].Face.Name != "CALL" || p[1].Face.State != "ENDED" || p[14].Ident != "more" {
		t.Fatalf("after the call: %+v / %+v", p[1].Face, p[14].Face)
	}

	// With no call row on home, the call's page is first on MORE, so share, hand and leave stay in reach.
	x.Cfg = testCfg(t, config.Config{CallRow: -1})
	x.Apps.Call = apps.Call{App: "zoom", Mic: "on", Cam: "on", Hand: "down", Leave: true, Since: x.Now.Add(-time.Minute)}
	x.View = View{}
	if k := Layout(x); k[14].Ident != "more" || k[12].Ident != "call:mic" {
		t.Fatalf("callRow -1: MORE stays on home, MIC follows the call: %s %s", k[14].Ident, k[12].Ident)
	}
	x.View = View{Name: "more"}
	if k := Layout(x)[2]; k.Ident != "call:page" || k.Tap == nil || k.Tap.View != "call" {
		t.Fatalf("callRow -1: MORE opens the call's page first: %+v", k.Face)
	}
	x.Cfg = testCfg(t, config.Config{})
	if k := Layout(x)[2]; k.Ident == "call:page" {
		t.Fatalf("with the call's key on home, MORE does not repeat it: %+v", k.Face)
	}
}
