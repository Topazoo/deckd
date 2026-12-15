package device

import (
	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/layout"
	"path/filepath"
	"testing"
	"time"
)

func TestConsoleFastNavigation(t *testing.T) {
	k := layout.Key{Face: face.Key{Console: true}, Tap: &layout.Action{Kind: "view"}}
	for _, kind := range []string{"back", "page", "view", "call", "macMic", "url", "run", "raise", "tab", "spectrum", "gate"} {
		k.Tap.Kind = kind
		if safeMenuPress(k) != (kind == "back" || kind == "page" || kind == "view") {
			t.Fatal(kind)
		}
	}
	k.Tap.Kind = "view"
	k.Hold = &layout.Action{Kind: "gate"}
	if safeMenuPress(k) {
		t.Fatal("protected hold guard lost")
	}
}

func TestConsoleHomeSwitchWithDevicePress(t *testing.T) {
	g := newRig(t)
	press := func(i int, k layout.Key) {
		g.set(i, k)
		g.wait(2 * time.Second)
		g.down(i)
		g.up(i)
	}
	press(9, layout.Key{Ident: "tools", Face: face.Key{Kind: face.Tile, Console: true}, Tap: &layout.Action{Kind: "view", View: "consolesystem"}})
	in := layout.Input{Cfg: &config.Config{Console: true}, View: g.r.View(), Mem: g.r.cfg.Memory, Now: g.now}
	if in.View.Name != "consolesystem" {
		t.Fatal(in.View)
	}
	button := layout.Layout(in)[2]
	if button.Tap == nil || button.Tap.Kind != "homeMode" || button.Tap.ID != "reduced" {
		t.Fatal("Tools missing switch")
	}
	press(2, button)
	if g.r.View().Name != "home" || !in.Mem.ReducedHome {
		t.Fatal("reduced home did not activate")
	}
	path := filepath.Join(t.TempDir(), "spots.json")
	g.r.SaveMemory(path)
	if !layout.Load(path).ReducedHome {
		t.Fatal("mode lost on restart")
	}
	in.View = g.r.View()
	strip := layout.Layout(in)
	press(8, strip[8])
	if g.r.View().Name != "home" || in.Mem.ReducedHome {
		t.Fatal("full home did not return")
	}
	g.r.SaveMemory(path)
	if layout.Load(path).ReducedHome {
		t.Fatal("full mode lost on restart")
	}
	press(0, layout.Key{Ident: "back", Face: face.Key{Kind: face.Tile, Console: true}, Tap: &layout.Action{Kind: "back"}})
	if g.r.View().Name != "home" {
		t.Fatal("old stack leaked through switch")
	}
}

func TestConsoleMacroHintsDoNotBypassHoldGuard(t *testing.T) {
	g := newRig(t)
	k := layout.Key{Ident: "recipe", Face: face.Key{Kind: face.Tile, Console: true, HoldHint: true}, Tap: &layout.Action{Kind: "say", Lines: []string{"Copy prompt", "Open PR", "Hold 1s"}}, Hold: &layout.Action{Kind: "macro", Want: "ci"}, HoldMs: 1000}
	g.set(5, k)
	g.wait(80 * time.Millisecond)
	if g.r.faceStill(5, g.now).HoldHint {
		t.Fatal("hold advertised before guard elapsed")
	}
	g.down(5)
	g.up(5)
	if f := g.r.faceStill(5, g.now); f.Icon != "macro-hint" || len(f.Lines) != 3 {
		t.Fatal("missing early tap hint")
	}
	g.down(5)
	g.wait(1100 * time.Millisecond)
	g.up(5)
	g.expect("")
	f := g.r.faceStill(5, g.now)
	if f.Icon != "macro-hint" || len(f.Lines) != 3 || f.Lines[1] != "Try again" {
		t.Fatal("missing retry explanation")
	}
	g.wait(2 * time.Second)
	if !g.r.faceStill(5, g.now).HoldHint {
		t.Fatal("ready hold missing")
	}
	g.down(5)
	g.wait(1100 * time.Millisecond)
	g.up(5)
	g.expect("macro hold=true")
}
