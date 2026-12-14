package layout

import (
	"bytes"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/render"
)

// Inspect the same encoded pixels sent to an MK.2. Preview.Grid normally
// renders at twice the physical resolution, which hides small-type problems.
func TestConsoleDeviceTypography(t *testing.T) {
	in := inboxInput(t, 106)
	in.Cfg.Grid = proofGrid
	in.View = View{Name: "home"}
	in.Apps.Slack = apps.Slack{Badge: "89", Running: true, Observed: t0}
	in.Apps.MacMic = apps.MacMic{Known: true, DeviceID: "default", MuteWritable: true, GainWritable: true, InputMute: "on", Observed: t0}
	in.Apps.Granola = apps.Granola{Installed: true, Known: true, Observed: t0}
	dir := os.Getenv("DECKD_REVIEW_DIR")
	if dir != "" {
		render.LoadBrowserIcons([]string{"Dia", "Google Chrome", "Safari", "Docker"})
	}
	check := func(name string, keys [N]Key) {
		t.Helper()
		const side = render.DevicePixels
		const pitch = side + 10
		sheet := image.NewRGBA(image.Rect(0, 0, 5*pitch+10, 3*pitch+10))
		draw.Draw(sheet, sheet.Bounds(), image.Black, image.Point{}, draw.Src)
		for i, k := range keys {
			data, of := render.DrawAt(k.Face, side)
			if len(of) > 0 || k.Face.Kind == face.Blank {
				t.Fatalf("key %d on %s: %+v", i+1, name, of)
			}
			im, err := png.Decode(bytes.NewReader(data))
			if err != nil || im.Bounds().Dx() != side {
				t.Fatalf("key %d: %v", i+1, err)
			}
			at := image.Pt(10+i%5*pitch, 10+i/5*pitch)
			draw.Draw(sheet, im.Bounds().Add(at), im, image.Point{}, draw.Src)
		}
		if dir != "" {
			var buf bytes.Buffer
			if err := png.Encode(&buf, sheet); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, name+"-72.png"), buf.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	k := Layout(in)
	for _, i := range []int{0, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 14} {
		if !k[i].Face.Overview {
			t.Errorf("home presentation missing at key %d (%s)", i+1, k[i].Ident)
		}
	}
	k[0].Face.Name = "2"
	k[0].Face.State = "5 Claude"
	k[0].Face.Lane = face.Turn
	k[1].Face = face.Key{Kind: face.Chat, Console: true, Overview: true, Head: "Claude", Icon: "agent-claude", Name: "ledger export review", State: "LIMIT TILL MON", Lane: face.Stall}
	k[2].Face = face.Key{Kind: face.Chat, Console: true, Overview: true, Head: "Codex", Icon: "agent-codex", Name: "Design control panel", State: "5m"}
	k[3].Face.State = "0 commands"
	k[4].Face.Bars = []face.Bar{{Label: "Claude", Pct: 100, Reading: "100%"}, {Label: "Codex", Pct: 15, Reading: "15%"}}
	k[8].Face.Stack = []string{"Dia", "Google Chrome", "Safari"}
	k[8].Face.State = "60 tabs"
	k[9].Face.State = "Logs clear"
	k[10].Face.State = "5/11 active"
	k[11].Face.State = "7 running"
	check("home", k)
	in.View = View{Name: "consolemeeting"}
	check("idle", Layout(in))
	in.Apps.Call = apps.Call{App: "meet", Joined: true, Mic: "off", Cam: "off", Hand: "down", Share: "off", Leave: true, Since: t0}
	check("call", Layout(in))
}
