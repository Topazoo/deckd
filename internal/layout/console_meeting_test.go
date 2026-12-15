package layout

import (
	"bytes"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/calendar"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/render"
)

func meetingsInput(t *testing.T) Input {
	t.Helper()
	in := inp(t, snapOf(), NewMemory())
	in.Cfg.Console = true
	in.View = View{Name: "consolemeeting"}
	in.Apps.MacMic = apps.MacMic{Known: true, GainWritable: true, DeviceID: "internal", Volume: 72, Observed: in.Now}
	return in
}

func TestConsoleMeetingProviderAndFixedControls(t *testing.T) {
	var baseline [N][]byte
	for i, app := range []string{"meet", "teams", "zoom"} {
		in := meetingsInput(t)
		c := apps.Call{App: app, Joined: true, Mic: "off", Cam: "on", Hand: "down", Share: "off", Leave: true, Since: in.Now.Add(-9 * time.Minute)}
		in.Apps.Call = c
		for _, name := range []string{"consolemeeting", "consolemic", "consolecamera"} {
			fn, ok := tile(name)
			if !ok {
				t.Fatalf("missing %s", name)
			}
			k := fn.Keys(in, 1)[0]
			if k.Tap == nil || k.Hold != nil || k.DoubleTap != nil {
				t.Fatalf("unexpected press for %s: %+v", name, k)
			}
			if name == "consolemeeting" && (k.Tap.View != "consolemeeting" || k.Face.Icon != app || k.Face.Name != "In call" || k.Face.State != "09:00") {
				t.Errorf("%s meeting tile: %+v", app, k)
			}
		}
		p := Layout(in)
		if p[0].Tap.Kind != "back" || p[1].Tap.Kind != "callfront" || p[1].Face.Icon != app || p[1].Tap.ID != c.ID() {
			t.Fatalf("top row: %+v", p[:5])
		}
		for j, k := range p {
			data, over := render.DrawAt(k.Face, 72)
			if len(over) != 0 {
				t.Fatal(over)
			}
			if i == 0 {
				baseline[j] = data
			} else if bytes.Equal(baseline[j], data) != (j != 1) {
				t.Fatalf("only key 2 should vary between providers, failed key %d in %s", j+1, app)
			}
			if k.Face.Kind == face.Blank || k.Face.Name == "" {
				t.Errorf("empty key %d in %s", j, app)
			}
			if k.Tap != nil && k.Tap.Kind == "leave" {
				t.Errorf("leaves on tap at %d", j)
			}
		}
		if k := p[10]; k.Tap.Kind != "say" || k.Hold == nil || k.Hold.Kind != "leave" || k.Hold.ID != c.ID() || k.HoldMs < 1000 {
			t.Fatalf("unsafe leave: %+v", k)
		}
		for j, want := range []string{"hand up", "share on", "cam off", "mic on"} {
			k := p[11+j]
			if k.Hold != nil || k.Tap == nil || k.Tap.Kind != "call" || k.Tap.ID != c.ID() || k.Tap.Text+" "+k.Tap.Want != want {
				t.Errorf("key %d, want %s: %+v", 11+j, want, k)
			}
		}
		in.Apps.Call.Share = "on"
		in.Apps.Call.Hand = "up"
		in.Apps.Call.Cam = "off"
		in.Apps.Call.Mic = "on"
		p = Layout(in)
		if p[11].Tap.Want != "down" || p[12].Tap.Want != "off" || p[13].Tap.Want != "on" || p[14].Tap.Want != "off" || consoleMeetingKey(in).Face.Name != "Sharing" {
			t.Errorf("%s: controls did not update", app)
		}
		in.Apps.Call.Share, in.Apps.Call.Hand, in.Apps.Call.Cam, in.Apps.Call.Mic, in.Apps.Call.Leave = "", "", "", "", false
		p = Layout(in)
		for _, j := range []int{10, 11, 12, 13, 14} {
			if p[j].Tap != nil || p[j].Hold != nil || p[j].Face.State != "Unavailable" {
				t.Errorf("unverified control must have no side effect at %d: %+v", j, p[j])
			}
		}
	}
}

func TestConsoleMeetingIdleLobbyAndPairing(t *testing.T) {
	in := meetingsInput(t)
	for _, c := range []apps.Call{{}, {App: "meet", URL: "https://meet.google.com/abc-defg-hij", Mic: "off", Cam: "on"}, {App: "teams", Err: "ACCESSIBILITY"}, {App: "zoom", Err: "NO MENU"}} {
		in.Apps.Call = c
		h := consoleMeetingKey(in)
		if h.Face.Name != "No meeting" || h.Tap.View != "consolemeeting" || h.Hold != nil {
			t.Errorf("idle: %+v", h)
		}
		p := Layout(in)
		for j, k := range p {
			if k.Face.Kind == face.Blank || k.Face.Name == "" {
				t.Errorf("empty key %d: %+v", j, k)
			}
			if k.Tap != nil && (k.Tap.Kind == "leave" || k.Tap.Kind == "call") || k.Hold != nil && k.Hold.Kind == "leave" {
				t.Errorf("active call control at %d in a lobby", j)
			}
		}
		if c.Err == "ACCESSIBILITY" {
			if p[14].Tap != nil || p[14].Face.State != "Check setup" {
				t.Fatal("unverified call must not control system input")
			}
		} else if p[14].Tap.Kind != "macMic" || p[14].Hold != nil || p[13].Hold != nil {
			t.Errorf("bottom: %+v", p[13:])
		}
	}
	in.Apps.Call = apps.Call{}
	in.Apps.Pairing = apps.Pairing{Code: "123 456", Browser: "Test"}
	in.Apps.Granola = apps.Granola{Installed: true, Known: true, Observed: in.Now}
	in.Calendar = calendar.State{Enabled: true, Events: []calendar.Event{{UID: "m", Title: "Design review", Start: in.Now.Add(2 * time.Minute), End: in.Now.Add(time.Hour), Link: "https://meet.google.com/abc-defg-hij"}}}
	p := Layout(in)
	if p[1].Tap.URL != in.Calendar.Events[0].Link || p[4].Tap.View != "callsetup" || p[5].Tap.Kind != "granolaFront" || p[5].Hold != nil || p[6].Hold.Kind != "granola" || p[6].Hold.ID != "standalone" || p[6].Tap.Kind != "say" {
		t.Fatal("join, notes, or deliberate start missing")
	}
	in.View.Name = "callsetup"
	setup := Layout(in)
	if setup[6].Hold == nil || setup[6].Hold.Kind != "pairBrowser" {
		t.Fatal("pairing must be accessible from Setup")
	}
	in.View.Name = "consolemeeting"
	in.Apps.Call = apps.Call{App: "teams", Joined: true, Since: in.Now.Add(-9 * time.Minute)}
	if k := Layout(in)[6]; k.Hold == nil || k.Hold.ID != in.Apps.Call.ID() {
		t.Fatal("note unbound")
	}
	in.Apps.Granola.Recording = true
	in.Apps.Granola.Since = in.Now.Add(-78 * time.Second)
	p = Layout(in)
	if p[5].Tap.Kind != "granolaFront" || p[6].Tap != nil || p[6].Hold != nil || p[6].Face.Name != "Input active" || p[6].Face.State != "01:18" || !consoleMeetingKey(in).Face.Rec {
		t.Fatal("input not reflected truthfully")
	}
	in.Apps.Granola.Observed = in.Now.Add(-time.Minute)
	if k := Layout(in)[6]; k.Hold != nil || k.Tap.Kind != "granolaRefresh" || consoleMeetingKey(in).Face.Rec {
		t.Fatal("stale status must not allow capture")
	}
}

func TestConsoleMeetingMicNamesItsTarget(t *testing.T) {
	in := meetingsInput(t)
	in.Apps.Call = apps.Call{App: "meet", Joined: true, Mic: "on"}
	in.Apps.MacMic.Volume = 0
	for _, mic := range []string{"on", "off"} {
		in.Apps.Call.Mic = mic
		p := Layout(in)
		if p[14].Tap == nil || p[14].Tap.Kind != "call" || p[14].Tap.ID != in.Apps.Call.ID() || p[14].Tap.Want == mic || p[14].Face.State != "Mac muted" || p[2].Face.Name != "Mac muted" || p[14].Hold != nil {
			t.Fatal("system mute must never repurpose call mic")
		}
	}
	in.Apps.Call = apps.MultipleCalls()
	in.Apps.Granola = apps.Granola{Installed: true, Known: true, Observed: in.Now}
	p := Layout(in)
	if p[1].Tap.Kind != "refresh" || p[6].Hold != nil {
		t.Fatal("multiple calls have no target")
	}
	for _, j := range []int{7, 8, 10, 11, 12, 13, 14} {
		if p[j].Tap != nil || p[j].Hold != nil {
			t.Fatalf("action on ambiguous call at %d", j)
		}
	}
	in.Apps.Call = apps.Call{}
	p = Layout(in)
	if p[14].Tap == nil || p[14].Tap.Kind != "macMic" || p[14].Tap.ID != "no-call" || p[14].Tap.Text != "on" || p[14].Hold != nil {
		t.Fatal("no call must explicitly label and control Mac input")
	}
}

func TestMeetingSystemMicIsIndependent(t *testing.T) {
	for _, c := range []apps.Call{
		{App: "meet", Joined: true, Mic: "on"},
		{App: "zoom", Joined: true, Mic: "off"},
		{App: "teams", Joined: true},
		{App: "meet", Joined: true, Err: apps.ReloadExtension},
		{App: "teams", Joined: true, Err: apps.ReloadTab},
		{App: "zoom", Joined: true, Err: "ACCESSIBILITY"},
		apps.MultipleCalls(),
		{Err: apps.ReloadExtension},
	} {
		in := meetingsInput(t)
		in.Apps.Call = c
		m := &in.Apps.MacMic
		m.InputMute, m.MuteWritable, m.Volume = "on", true, 8
		m.OutputKnown, m.OutputVolume = true, 63
		p := Layout(in)
		mac := p[2]
		if mac.Face.Name != "Mac muted" || mac.Face.State != "Tap to unmute" || mac.Tap == nil || mac.Tap.Kind != "macMic" || mac.Tap.InputTarget != m.DeviceID || mac.Tap.Text != "on" || mac.Tap.ID == "no-call" || mac.Hold != nil || mac.DoubleTap != nil {
			t.Fatalf("cannot restore input during %+v: %+v", c, mac)
		}
		if p[3].Tap == nil || p[3].Tap.View != "consoleaudio" || p[3].Face.State != "Output 63%" {
			t.Fatal("unrelated audio controls lost")
		}
		if p[14].Tap != nil && (p[14].Tap.Kind != "call" || p[14].Tap.Text != "mic") {
			t.Fatal("system action leaked to call key")
		}
		for _, i := range []int{2, 14} {
			if _, over := render.DrawAt(p[i].Face, 72); len(over) > 0 {
				t.Fatal(over)
			}
		}
		m.InputMute = "off"
		after := Layout(in)
		if after[2].Face.Name != "Mac mic on" || after[2].Tap == nil || after[2].Tap.Text != "off" || after[2].Ident == mac.Ident {
			t.Fatal("unmute readback not reflected")
		}
		m.Volume = 0
		if muted := Layout(in)[2]; muted.Tap == nil || muted.Tap.Text != "on" {
			t.Fatal("zero gain not recoverable")
		}
		m.GainWritable = false
		if locked := Layout(in)[2]; locked.Tap != nil || locked.Face.Name != "Mac muted" || locked.Face.State != "Read only" {
			t.Fatalf("read-only gain: %+v", locked)
		}
		m.Observed = in.Now.Add(-15 * time.Second)
		if stale := Layout(in)[2]; stale.Tap == nil || stale.Tap.Kind != "refresh" {
			t.Fatal("stale control wrote to audio")
		}
	}
}

func TestHomeRoutesToSystemMicWhenBrowserNeedsReload(t *testing.T) {
	in := meetingsInput(t)
	in.Cfg.Grid = proofGrid
	in.Cfg.CallRow = -1
	in.View = View{Name: "home"}
	in.Apps.MacMic.InputMute = "on"
	in.Apps.MacMic.MuteWritable = true
	in.Apps.MacMic.Volume = 8
	for _, reduced := range []bool{true, false} {
		in.Mem.ReducedHome = reduced
		in.Apps.Call = apps.Call{App: "meet", Joined: true, Err: apps.ReloadExtension}
		h := Layout(in)
		hub := h[6]
		if reduced {
			hub = h[7]
		}
		if hub.Face.Name != "Mac muted" || hub.Tap == nil || hub.Tap.View != "consolemeeting" || h[14].Tap != nil {
			t.Fatalf("missing Mac input route (reduced=%v): %+v", reduced, hub)
		}
		in.Apps.Call = apps.Call{Err: apps.ReloadExtension}
		k := Layout(in)[14]
		if k.Tap == nil || k.Tap.Kind != "macMic" || k.Tap.Text != "on" || k.Tap.ID != "no-call" {
			t.Fatalf("idle worker disabled Mac mic: %+v", k)
		}
	}
}

func TestConsoleMeetingRendersAtKeySize(t *testing.T) {
	in := meetingsInput(t)
	for _, c := range []apps.Call{
		{}, {App: "zoom", Joined: true, Err: "ACCESSIBILITY"},
		{App: "meet", Joined: true, Cam: "on", Mic: "off", Hand: "up", Share: "on", Leave: true},
		{App: "teams", Joined: true, Cam: "off", Mic: "on", Hand: "down", Share: "off", Leave: true},
	} {
		in.Apps.Call = c
		p := Layout(in)
		for i, k := range p {
			for _, size := range []int{72, 144} {
				if data, over := render.DrawAt(k.Face, size); len(data) == 0 || len(over) != 0 {
					t.Errorf("%s, key %d, %dpx: %d bytes, overflow %v", c.App, i, size, len(data), over)
				}
			}
		}
	}
}

func TestConsoleMeetingReloadHintsLockEveryCallTarget(t *testing.T) {
	for err, hint := range map[string]string{apps.ReloadExtension: "Reload ext", apps.ReloadTab: "Reload tab"} {
		for _, c := range []apps.Call{{Err: err}, {App: "meet", Joined: true, Err: err, Mic: "on", Cam: "off", Share: "on", Leave: true, Hand: "up"}} {
			in := meetingsInput(t)
			in.Apps.Extension = true
			in.Apps.Call = c
			in.Apps.Granola = apps.Granola{Installed: true, Known: true, Observed: in.Now}
			h := consoleMeetingKey(in)
			page := Layout(in)
			_, _, setup := callSetup(in)
			if h.Face.State != hint || page[1].Face.Name != hint || page[1].Tap == nil || page[1].Tap.Kind != "refresh" || page[4].Face.State != hint || setup[4].Face.State != hint || apps.GranolaTarget(c) != "" {
				t.Fatalf("incorrect reload state %s", err)
			}
			for _, j := range []int{6, 10, 11, 12, 13, 14} {
				if page[j].Tap != nil || page[j].Hold != nil || page[j].Face.State != hint {
					t.Fatalf("key %d available with old extension: %+v", j+1, page[j])
				}
			}
		}
	}
}
