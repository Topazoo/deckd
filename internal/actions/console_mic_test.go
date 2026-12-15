package actions

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/layout"
)

// A real mute switch can be closed even with nonzero input gain. Exercise
// the actual meeting tile and the same device-bound handler used by the app.
func TestMeetingUnmuteWithLegacyBrowser(t *testing.T) {
	now := time.Now()
	f := fakeInput{m: apps.MacMic{Observed: now, DeviceID: "built-in", Known: true, Volume: 8, InputMute: "on", MuteWritable: true, GainWritable: true}}
	in := layout.Input{Now: now, Cfg: &config.Config{Console: true, CallRow: -1}, Mem: layout.NewMemory(), View: layout.View{Name: "consolemeeting"}, Apps: apps.State{MacMic: f.m, Call: apps.Call{App: "meet", Joined: true, Err: apps.ReloadExtension}}}
	p := layout.Layout(in)
	if p[2].Tap == nil || p[2].Tap.Kind != "macMic" || p[14].Tap != nil {
		t.Fatal("wrong target")
	}
	e := &Env{Cfg: in.Cfg, AwakePath: filepath.Join(t.TempDir(), "awake.json")}
	for range 2 {
		if got := e.consoleMic(*p[2].Tap, f.run); !got.OK {
			t.Fatal(got)
		}
	}
	if f.m.Volume != 8 || f.m.InputMute != "off" || !reflect.DeepEqual(f.writes, []string{"unmute"}) {
		t.Fatalf("expected only one unmute: %+v", f)
	}
	in.Apps.MacMic = f.m
	if layout.Layout(in)[2].Face.Name != "Mac mic on" {
		t.Fatal("missing state feedback")
	}
}

type fakeInput struct {
	m      apps.MacMic
	writes []string
	after  func(*apps.MacMic) error
}

func (f *fakeInput) run(id, op string, n int) (apps.MacMic, error) {
	if op == "" {
		return f.m, nil
	}
	if id != f.m.DeviceID || id == "" {
		return apps.MacMic{}, errors.New("INPUT CHANGED")
	}
	f.writes = append(f.writes, op)
	switch op {
	case "mute":
		f.m.InputMute = "on"
	case "unmute":
		f.m.InputMute = "off"
	case "restore", "on", "off":
		f.m.Volume = n
	default:
		return apps.MacMic{}, errors.New("UNKNOWN")
	}
	if f.after != nil {
		if err := f.after(&f.m); err != nil {
			return apps.MacMic{}, err
		}
	}
	return f.m, nil
}
func (f *fakeInput) press(e *Env, direction string) Result {
	return e.consoleMic(layout.Action{InputTarget: f.m.DeviceID, Text: direction}, f.run)
}
func TestConsoleMicSwitchAndRestore(t *testing.T) {
	env := &Env{AwakePath: filepath.Join(t.TempDir(), "awake.json")}
	old := []byte(`{"volume":19}`)
	if err := os.WriteFile(env.micPath(""), old, 0600); err != nil {
		t.Fatal(err)
	}
	uid := strings.Repeat("a", 64)
	f := fakeInput{m: apps.MacMic{DeviceID: "4-" + uid, Known: true, Volume: 38, InputMute: "off", MuteWritable: true, GainWritable: true}}
	for _, direction := range []string{"off", "off", "on", "on"} {
		if out := f.press(env, direction); !out.OK || f.m.Volume != 38 {
			t.Fatalf("%s: %+v %+v", direction, out, f.m)
		}
	}
	if !reflect.DeepEqual(f.writes, []string{"mute", "unmute"}) {
		t.Fatal(f.writes)
	}
	f.m.DeviceID = "341-" + uid
	f.m.Volume, f.m.InputMute, f.writes = 0, "on", nil
	if got := f.press(env, "on"); !got.OK || f.m.InputMute != "off" || f.m.Volume != 38 || !reflect.DeepEqual(f.writes, []string{"restore", "unmute"}) {
		t.Fatalf("%+v %+v", got, f)
	}
	f.m.DeviceID = "341-" + strings.Repeat("b", 64)
	f.m.Volume = 0
	if out := f.press(env, "on"); !out.OK || f.m.Volume != micBack {
		t.Fatalf("inherited another gain: %+v %+v", out, f)
	}
	if b, err := os.ReadFile(env.micPath("")); err != nil || string(b) != string(old) {
		t.Fatalf("legacy gain changed %s %v", b, err)
	}
}
func TestConsoleMicGainAndSwitchOnly(t *testing.T) {
	env := &Env{AwakePath: filepath.Join(t.TempDir(), "awake.json")}
	f := fakeInput{m: apps.MacMic{DeviceID: "input", Known: true, Volume: 37, GainWritable: true}}
	if got := f.press(env, "off"); !got.OK || got.Word != "GAIN 0%" || f.m.Volume != 0 {
		t.Fatal(got)
	}
	if got := f.press(env, "on"); !got.OK || got.Word != "GAIN 37%" || f.m.Volume != 37 {
		t.Fatal(got)
	}
	f.m = apps.MacMic{DeviceID: "switch", InputMute: "on", MuteWritable: true}
	if got := f.press(env, "on"); !got.OK || got.Word != "UNMUTED" || f.m.InputMute != "off" {
		t.Fatal(got)
	}
}
func TestConsoleMicRefusesUnsafeWrites(t *testing.T) {
	e := &Env{AwakePath: filepath.Join(t.TempDir(), "awake.json")}
	base := apps.MacMic{DeviceID: "input", Known: true, Volume: 34, GainWritable: true, InputMute: "off"}
	for _, tc := range []struct {
		name, direction string
		mutate          func(*apps.MacMic)
	}{
		{"target", "off", func(m *apps.MacMic) { m.DeviceID = "changed" }},
		{"unwritable", "off", func(m *apps.MacMic) { m.GainWritable = false }},
		{"unread", "off", func(m *apps.MacMic) { m.Known = false }},
		{"hardware mute", "on", func(m *apps.MacMic) { m.InputMute = "on" }},
		{"no gain restore", "on", func(m *apps.MacMic) { m.Volume = 0; m.MuteWritable = true; m.GainWritable = false; m.InputMute = "on" }},
		{"bad press", "flip", func(*apps.MacMic) {}},
	} {
		f := fakeInput{m: base}
		tc.mutate(&f.m)
		if got := e.consoleMic(layout.Action{InputTarget: "input", Text: tc.direction}, f.run); got.OK || len(f.writes) != 0 {
			t.Errorf("%s: %+v", tc.name, got)
		}
	}
	f := fakeInput{m: base}
	e.DryRun = true
	if got := f.press(e, "off"); !got.OK || got.Word != "DRY RUN" || len(f.writes) > 0 {
		t.Fatal(got)
	}
	if _, err := os.Stat(e.micPath(base.DeviceID)); !os.IsNotExist(err) {
		t.Fatal("dry run saved input")
	}
	e.DryRun = false
	f.m.Volume = 0
	for _, raw := range []string{"not json", `{"volume":0}`, `{"volume":101}`, `{"volume":-1}`} {
		if err := os.WriteFile(e.micPath(base.DeviceID), []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if got := f.press(e, "on"); got.OK || len(f.writes) > 0 {
			t.Fatalf("invalid restore %q: %+v", raw, got)
		}
	}
}
func TestConsoleMicRejectsFailedRestoreAndStaleReadback(t *testing.T) {
	e := &Env{AwakePath: filepath.Join(t.TempDir(), "awake.json")}
	for _, change := range []func(*apps.MacMic) error{
		func(m *apps.MacMic) error { m.DeviceID = "other"; return nil },
		func(m *apps.MacMic) error { m.Known = false; return nil },
		func(m *apps.MacMic) error { m.Volume = 15; return nil },
		func(m *apps.MacMic) error { m.MuteWritable = false; return nil },
		func(m *apps.MacMic) error { return errors.New("CHECK LEVEL") },
	} {
		f := fakeInput{m: apps.MacMic{DeviceID: "input", Known: true, InputMute: "on", GainWritable: true, MuteWritable: true}, after: change}
		if got := f.press(e, "on"); got.OK || !reflect.DeepEqual(f.writes, []string{"restore"}) || f.m.InputMute != "on" {
			t.Fatalf("released mute: %+v %+v", got, f)
		}
	}
	f := fakeInput{m: apps.MacMic{DeviceID: "input", Known: true, Volume: 91, InputMute: "off", MuteWritable: true}, after: func(m *apps.MacMic) error { m.InputMute = "off"; return nil }}
	if got := f.press(e, "off"); got.OK || got.Word != "CHECK MUTE" {
		t.Fatal(got)
	}
}
func TestConsoleMicConcurrentPress(t *testing.T) {
	e := &Env{AwakePath: filepath.Join(t.TempDir(), "awake.json")}
	f := fakeInput{m: apps.MacMic{DeviceID: "input", Known: true, Volume: 74, InputMute: "off", MuteWritable: true}}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if got := e.consoleMic(layout.Action{InputTarget: "input", Text: "off"}, f.run); !got.OK {
				t.Errorf("mute: %+v", got)
			}
		}()
	}
	wg.Wait()
	if len(f.writes) != 1 || f.m.Volume != 74 || f.m.InputMute != "on" {
		t.Fatalf("%+v", f)
	}
}
