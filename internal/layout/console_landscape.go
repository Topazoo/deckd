package layout

import (
	"fmt"
	"github.com/topazoo/deckd/internal/face"
)

// The page number holds both the item and its presentation. The same item
// survives switching between a control strip and full bleed.
func landscapeKey(in Input) Key {
	k := hubKey("landscape", "browsers", "Wide view", "5 × 2 or 5 × 3", face.Work)
	k.Tap.Page = 2 * max(0, in.View.Page)
	return k
}
func landscapePage(in Input) [N]Key {
	var k [N]Key
	n := len(in.Cfg.Gallery.Items)
	if n == 0 {
		return cityPage(in)
	}
	index := (max(0, in.View.Page) / 2) % n
	full := in.View.Page%2 == 1
	item := in.Cfg.Gallery.Items[index]
	height := 2
	change := func(i, f int) *Action {
		return &Action{Kind: "page", Page: 2*((i+n)%n) + f, Label: "change gallery view"}
	}
	k[0] = backKey()
	k[1] = titleKey(captionOf(item.Name), fmt.Sprintf("%d / %d", index+1, n))
	k[2] = Key{Face: face.Key{Kind: face.Tile, Icon: "caret-double-left", Name: "Previous"}, Tap: change(index-1, 0), Ident: "wide:prev"}
	k[3] = Key{Face: face.Key{Kind: face.Tile, Icon: "caret-double-right", Name: "Next"}, Tap: change(index+1, 0), Ident: "wide:next"}
	k[4] = Key{Face: face.Key{Kind: face.Tile, Icon: "browsers", Name: "Full deck", State: "Tap to return"}, Tap: change(index, 1), Ident: "wide:full"}
	if full {
		height = 3
	}
	for j := range height * Cols {
		f := face.Key{Kind: face.Picture, Console: true, Image: item.Image, Wide: Cols, Tall: height, Col: j % Cols, Row: j / Cols, Anim: face.AnimPlay}
		k[N-height*Cols+j] = Key{Face: f, Tap: change(index, 1-in.View.Page%2), Ident: fmt.Sprintf("wide:%d:%d:%d", height, index, j)}
	}
	return k
}

func cityPage(in Input) [N]Key {
	var k [N]Key
	full := in.View.Name == "consolecity"
	k[0] = backKey()
	k[1] = spectrumKey()
	if g, ok := galleryKey(in); ok {
		g.Face.Name = "Gallery"
		g.Face.State = fmt.Sprintf("%d loops", len(in.Cfg.Gallery.Items))
		g.Face.Icon = "artifact"
		k[2] = g
	} else {
		k[2] = hubKey("frames", "gauge", "Motion", "Compare fps", face.Work)
	}
	k[3] = hubKey("consolegame", "circuit", "Lights out", "8 stages", face.Quiet)
	k[4] = hubKey("consolecity", "tower", "Full city", "Tap to return", face.Work)
	height := 2
	if full {
		height = 3
	}
	scene := currentScene(in)
	for i := range height * Cols {
		key := Key{Ident: fmt.Sprintf("city:%d:%d", height, i), Face: skylineFace(in, scene, height, i), Tap: &Action{Kind: "back", Label: "return to Fun"}}
		if !full {
			key.Tap = k[4].Tap
			if i >= Cols {
				option := skyOptions[i-Cols]
				selected := in.Mem != nil && in.Mem.Sky == option.id
				f := face.Key{Kind: face.Tile, Icon: "sky-choice", Head: option.id, Name: option.name, Col: i - Cols}
				if option.id == "" {
					f.Head = scene
				}
				if selected {
					f.State = "Selected"
					f.Lane = face.Work
				}
				key = Key{Ident: "sky:" + option.name, Face: f, Tap: &Action{Kind: "skyMode", ID: option.id, Label: option.name + " skyline"}}
			}
		}
		k[N-height*Cols+i] = key
	}
	return k
}

// The saved value indexes bundled artwork. No filename comes from an action.
var skyOptions = [...]struct{ id, name string }{
	{"", "Auto"}, {"idle", "Moon"}, {"working", "Neon"}, {"waiting", "Dawn"}, {"failed", "Beacon"},
}

func (m *Memory) SetSky(id string) {
	for _, option := range skyOptions {
		if id == option.id {
			m.Sky = id
			return
		}
	}
}
func currentScene(in Input) string {
	if in.Mem != nil && in.Mem.Sky != "" {
		return in.Mem.Sky
	}
	return sceneName(agentOverview(in), consoleTools(in))
}

func sceneName(agents, logs Key) string {
	scene := "idle"
	if agents.Face.Lane == face.Work {
		scene = "working"
	}
	if agents.Face.Lane == face.Turn {
		scene = "waiting"
	}
	if logs.Face.Lane == face.Stall {
		scene = "failed"
	}
	return scene
}

func skylineFace(in Input, scene string, height, i int) face.Key {
	f := face.Key{Kind: face.Tile, Icon: "skyline", Head: scene, Row: i / Cols, Col: i % Cols, Tall: height, Wide: Cols}
	if !in.Cfg.ConsoleStill && f.Row == 0 {
		f.Anim, f.Fps = face.AnimPlay, min(in.Cfg.Frames(), 15)
	}
	return f
}

func homeModeKey(reduced bool) Key {
	mode, name := "reduced", "Reduced"
	if reduced {
		mode, name = "full", "Full"
	}
	return Key{Ident: "home-mode:" + mode, Face: face.Key{Kind: face.Tile, Icon: "home-mode", Name: name + " Home", Lane: face.Work},
		Tap: &Action{Kind: "homeMode", ID: mode, Label: "switch to " + mode + " Home"}}
}

// On Reduced Home, move Slack and Browsers down before drawing the strip.
// Move the actual keys so the live counts, animation, and actions stay together.
// The visible panorama restores Home. On a call, the center becomes a
// dedicated Meeting key, keeping both the outer tiles and mic/camera stable.
func reduceHome(in Input, keys *[N]Key) {
	g := gridOf(in)
	_, at := positions(g)
	for _, swap := range []struct{ from, to string }{{"consoleslack", "consoledocker"}, {"consolebrowsers", "consolefun"}} {
		from, to := at[swap.from], at[swap.to]
		if len(from) == 1 && len(to) == 1 && from[0]/Cols == 1 && to[0]/Cols == 2 {
			keys[to[0]] = keys[from[0]]
		}
	}
	scene := currentScene(in)
	for col := range Cols {
		if col == Cols/2 && InCall(in) {
			keys[Cols+col] = consoleMeetingKey(in)
			continue
		}
		f := skylineFace(in, scene, 1, col)
		if col == Cols/2 {
			f.Name = "Full Home"
		}
		keys[Cols+col] = Key{Ident: "home:skyline:" + itoa(col), Face: f, Tap: &Action{Kind: "homeMode", ID: "full", Label: "restore full Home"}}
	}
}
