package layout

import (
	"reflect"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/render"
)

func TestConsoleReducedRestoresSameControls(t *testing.T) {
	in := inboxInput(t, 17)
	in.Cfg.Grid = proofGrid
	in.View = View{Name: "home"}
	in.Mem = NewMemory()
	full := Layout(in)
	in.Mem.ReducedHome = true
	for _, still := range []bool{false, true} {
		in.Cfg.ConsoleStill = still
		reduced := Layout(in)
		for i, k := range reduced {
			if i/Cols != 1 {
				src := i
				if i == 11 {
					src = 5
				} else if i == 12 {
					src = 8
				}
				if k.Ident != full[src].Ident || !reflect.DeepEqual(k.Tap, full[src].Tap) || !reflect.DeepEqual(k.Hold, full[src].Hold) || k.Face.Name != full[src].Face.Name || k.Face.State != full[src].Face.State {
					t.Errorf("key %d action changed", i+1)
				}
				continue
			}
			if k.Face.Icon != "skyline" || k.Face.Col != i%Cols || k.Tap == nil || k.Tap.Kind != "homeMode" || k.Tap.ID != "full" || k.Hold != nil || k.DoubleTap != nil {
				t.Errorf("unsafe scenery action at %d", i+1)
			}
			if still != (k.Face.Anim == "") || k.Face.Fps > 15 {
				t.Error("motion setting ignored")
			}
		}
	}
	in.Cfg.ConsoleStill = false
	in.Mem.ReducedHome = false
	if got := Layout(in); !reflect.DeepEqual(full, got) {
		t.Error("full grid moved")
	}
}

func TestConsoleNoCrossPageShortcuts(t *testing.T) {
	in := inboxInput(t, 1)
	in.Cfg.Grid = proofGrid
	in.Cfg.Apps = []string{"Slack", "GitHub", "Granola", "Notes", "Notes", "1Password", "Docker"}
	in.Cfg.Browsers = []string{"Dia"}
	for _, name := range []string{"more", "consolesystem", "consoleaudio", "consoleissues", "consolefeeds", "consoleaws", "consoledocker", "consoleusage", "consolemacros", "consolecodex", "consoleagents", "consolefun", "closed", "frames", "commands", "newchat", "autoapprove"} {
		in.View = View{Name: name}
		count := 0
		for _, k := range Layout(in) {
			if k.Face.Kind == face.Blank {
				t.Errorf("%s: unexpected blank", name)
			}
			if k.Face.Icon == "scenery" && (k.Tap != nil || k.Hold != nil || k.DoubleTap != nil || k.Face.Anim != "") {
				t.Errorf("%s: live action in background", name)
			}
			if a := k.Tap; a != nil {
				switch a.View {
				case "slack", "consoleslack", "consolegithub", "consoledocker", "consoleaws", "consolesystem", "consolemeeting", "consolebrowsers":
					if a.View != name || a.ID == "" {
						t.Errorf("%s got %s", name, a.View)
					}
				}
				if name == "consolesystem" && a.Kind == "page" {
					t.Error("Tools spilled into a second page")
				}
				if name == "more" && a.Kind == "app" {
					count++
					if a.Text != "Notes" {
						t.Errorf("duplicate app %q", a.Text)
					}
				}
			}
		}
		if name == "more" && count != 1 {
			t.Errorf("lost or repeated explicitly configured app: %d", count)
		}
	}
}

func TestConsoleQuotasExpireTogether(t *testing.T) {
	in, _ := subpageFixtures(t)
	in.View = View{Name: "consoleusage"}
	ks := Layout(in)
	for _, i := range []int{6, 8, 11, 13} {
		if ks[i].Face.Pct == nil || ks[i].Face.State == "" || ks[i+1].Face.State == "Unknown" {
			t.Errorf("key %d missing reading or reset", i+1)
		}
	}
	in.Now = in.Now.Add(31 * time.Minute)
	for i, k := range Layout(in) {
		if k.Face.Pct != nil || len(k.Face.Bars) != 0 {
			t.Errorf("key %d held stale quota", i+1)
		}
	}
}

func TestConsoleFrameTestActuallyTurns(t *testing.T) {
	in := inboxInput(t, 1)
	in.View = View{Name: "frames"}
	f := Layout(in)[2].Face
	a, _ := render.DrawAt(f, render.DevicePixels)
	f.Phase = .32
	b, _ := render.DrawAt(f, render.DevicePixels)
	if string(a) == string(b) {
		t.Fatal("frame test not drawing motion")
	}
}

func TestConsoleTenTileDirectory(t *testing.T) {
	in := inboxInput(t, 1)
	in.View = View{Name: "consolecodex"}
	const n = 8
	var items []Key
	for i := range n {
		items = append(items, hubKey("example"+itoa(i), "copy", "Chat", "", ""))
	}
	keys := listPage(in, "Codex", "", items, nil)
	consoleFinish(in, &keys)
	count := 0
	for i, k := range keys {
		if i/Cols == 1 && (k.Face.Icon != "scenery" || k.Face.Col != i-Cols || k.Tap != nil) {
			t.Fatalf("key %d obstructs panorama", i+1)
		}
		if k.Face.Icon != "scenery" && i > 1 {
			if k.Ident != items[count].Ident {
				t.Fatal("changed reading order")
			}
			count++
		}
	}
	if count != n {
		t.Errorf("lost %d items", n-count)
	}
}

func TestConsoleTitleKeepsMeaning(t *testing.T) {
	if got := pullRequestCaption("feat: add reconciliation reports", "service #3"); got == "add" || got == "service #3" {
		t.Fatal(got)
	}
	k := Key{Face: face.Key{Kind: face.Chat, Name: "sample-reporting-interface", State: "LIMIT TILL MON"}}
	compactConsoleKey(&k)
	if k.Face.State != "Limit · MON" || render.Advance(k.Face.State, 22, 700) > 126 {
		t.Fatal(k.Face.State)
	}
}

func TestConsoleSkySelection(t *testing.T) {
	in := inboxInput(t, 1)
	in.Mem = NewMemory()
	in.Cfg.Grid = proofGrid
	in.View = View{Name: "consolefun"}
	for i, choice := range skyOptions {
		key := Layout(in)[10+i]
		if key.Tap == nil || key.Tap.Kind != "skyMode" || key.Tap.ID != choice.id {
			t.Fatal("wrong control", i)
		}
		in.Mem.SetSky(choice.id)
		in.Mem.SetSky("invalid")
		if in.Mem.Sky != choice.id {
			t.Fatal("unvalidated preference")
		}
		sky := Layout(in)[7].Face.Head
		if i != 0 && sky != choice.id {
			t.Fatal("choice ignored")
		}
		in.View = View{Name: "home"}
		in.Mem.ReducedHome = true
		if Layout(in)[7].Face.Head != sky {
			t.Fatal("Home and Fun disagree")
		}
		in.View = View{Name: "consolefun"}
	}
}
