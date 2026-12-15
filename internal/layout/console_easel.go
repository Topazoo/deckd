package layout

import (
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/topazoo/deckd/internal/easel"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/render"
)

func init() {
	RegisterTile("easel", one(func(in Input) Key {
		if !in.Cfg.EaselEnabled() {
			return flatKey("stack", "Easel", "Disabled", face.Quiet, "easel:disabled")
		}
		return easelMenuKey(in)
	}))
}
func easelState(in Input) easel.Snapshot {
	s, _ := in.Ext[easel.ExtKey].(easel.Snapshot)
	if s.Mode == "" {
		s.Mode = "auto"
	}
	return s
}
func easelMenuKey(in Input) Key {
	s := easelState(in)
	if InCall(in) {
		name := "Easel"
		if len(s.Items) > 0 {
			name += " · " + itoa(len(s.Items))
		}
		return flatKey("artifact", name, "After call", face.Quiet, "easel:after-call")
	}
	state := "Auto"
	if len(s.Items) > 0 {
		state = itoa(len(s.Items)) + plural(len(s.Items), " board", " boards")
	} else if s.Mode == "off" {
		state = "Off"
	} else if s.Mode == "manual" {
		state = "Manual"
	}
	return hubKey("consoleeasels", "artifact", "Easel", state, face.Work)
}
func easelJump(view, id, icon, name, state string) Key {
	k := hubKey(view, icon, name, state, face.Quiet)
	k.Tap.ID = id
	k.Ident += ":" + id
	return k
}

var exampleDrawings = sync.OnceValue(func() []easel.Entry {
	var out []easel.Entry
	for _, example := range easel.Examples() {
		b, err := easel.Validate(example)
		if err != nil {
			continue
		}
		b.Source = "Example"
		b.ID = "Example:" + b.ID
		out = append(out, easel.Entry{Board: b})
	}
	return out
})

func boardByID(s easel.Snapshot, id string) (easel.Entry, bool) {
	root, _, _ := strings.Cut(id, "/")
	if strings.HasPrefix(root, "Example:") {
		for _, e := range exampleDrawings() {
			if e.ID == root {
				return e, true
			}
		}
	}
	return s.Find(root)
}
func easelKindIcon(kind string) string {
	switch kind {
	case "plan":
		return "list-checks"
	case "flow":
		return "git-pull-request"
	case "system":
		return "stack"
	case "list":
		return "clipboard-text"
	}
	return "artifact"
}
func libraryPage(in Input) [N]Key {
	s := easelState(in)
	var out [N]Key
	out[0] = backKey()
	out[1] = titleKey("Easel", itoa(len(s.Items))+plural(len(s.Items), " board", " boards"))
	for i, option := range []struct{ id, name, state, icon string }{
		{"auto", "Auto", "Show on Home", "sparkle"}, {"manual", "Manual", "Collect only", "stack"}, {"off", "Off", "Pause", "lock-key"},
	} {
		k := Key{Ident: "easel:mode:" + option.id, Face: face.Key{Kind: face.Tile, Icon: option.icon, Name: option.name, State: option.state, Lane: face.Quiet}, Tap: &Action{Kind: "easelMode", ID: option.id, Label: option.name}}
		if s.Mode == option.id {
			k.Face.State = "Selected"
			k.Face.Lane = face.OK
			k.Face.Icon = "check-circle"
		}
		out[2:5][i] = k
	}
	for i, e := range s.Items {
		if i >= len(out[5:13]) {
			break
		}
		name := e.Title
		k := easelJump("consoleeasel", e.ID, easelKindIcon(e.Kind), name, Age(in.Now.Sub(e.At)))
		k.Face.Head = e.Source + " · v" + itoa(e.Revision)
		if s.Pinned == e.ID {
			k.Face.State = "Pinned"
			k.Face.Lane = face.Work
		}
		out[5:13][i] = k
	}
	if len(s.Items) == 0 {
		for i, b := range exampleDrawings() {
			label := map[string]string{"plan": "Plan", "flow": "Flow", "list": "List", "system": "System", "sketch": "Sketch", "skyline": "Night Shift"}[b.Kind]
			if i >= len(out[5:]) {
				break
			}
			out[5:][i] = easelJump("consoleeasel", b.ID, easelKindIcon(b.Kind), label, "Example")
		}
	} else {
		out[13] = easelJump("consoleexamples", "", "artifact", "Examples", itoa(len(exampleDrawings()))+" boards")
		out[14] = Key{Ident: "easel:clear", Face: face.Key{Kind: face.Tile, Icon: "x-circle", Name: "Clear all", State: "Hold 1s", Lane: face.Warn}, Tap: &Action{Kind: "say", Lines: []string{"CLEAR BOARDS", "HOLD 1S"}}, Hold: &Action{Kind: "easelClear", Label: "clear drawings"}, HoldMs: int(DoHold.Milliseconds())}
	}
	for i := range out {
		if out[i].Ident == "" {
			out[i] = blank()
		}
	}
	return out
}

func examplesPage(in Input) [N]Key {
	var items []Key
	for _, e := range exampleDrawings() {
		items = append(items, easelJump("consoleeasel", e.ID, easelKindIcon(e.Kind), e.Title, e.Kind))
	}
	return listPage(in, "Examples", "Tap to open", items, nil)
}

func easelPage(in Input) [N]Key {
	s := easelState(in)
	entry, ok := boardByID(s, in.View.ID)
	if !ok {
		return listPage(in, "Easel", "Board ended", []Key{easelMenuKey(in)}, nil)
	}
	b, n := easel.Resolve(entry.Board, in.View.ID)
	if in.View.Name == "consoleeaselinfo" {
		return easelInfo(in, s, entry, b)
	}
	if n != nil {
		if n.Sample != nil || n.Metric != nil {
			return measurementPage(in, s, *n, in.View.ID)
		}
		return easelLeaf(in, s, b, *n)
	}
	b, presentation, _ := PrepareEasel(b, s, in.Now)
	var keys [N]Key
	keys[0] = backKey()
	summary := presentation + " · v" + itoa(entry.Revision)
	if entry.Source == "Example" {
		summary = presentation + " demo"
	}
	keys[1] = titleKey(b.Title, summary)
	icon := "agent-codex"
	switch entry.Source {
	case "Claude":
		icon = "agent-claude"
	case "Example", "Local":
		icon = "artifact"
	}
	keys[2] = easelJump("consoleeaselinfo", b.ID, icon, "Context", entry.Source)
	keys[3] = easelMenuKey(in)
	keys[3].Face.Name = "Boards"
	keys[3].Face.Icon = "stack"
	keys[3].Face.State = itoa(len(s.Items)) + " saved"
	if entry.Source == "Example" {
		keys[4] = flatKey("question-bubble", "Try a node", "Tap to open", face.Work, "easel:demo")
	} else {
		pin := Key{Ident: "easel:pin:" + entry.ID, Face: face.Key{Kind: face.Tile, Name: "Pin", Icon: "push-pin", State: "Keep open"}, Tap: &Action{Kind: "easelPin", ID: entry.ID, Label: "pin board"}}
		if entry.ID == s.Pinned {
			pin.Face.Name = "Unpin"
			pin.Face.State = "Pinned"
			pin.Face.Lane = face.Work
			pin.Tap.Label = "unpin board"
		}
		keys[4] = pin
	}
	if b.Kind == "sketch" {
		for i := range 10 {
			keys[5+i] = Key{Ident: "ink:" + b.ID + ":" + itoa(i), Face: face.Key{Kind: face.Flat, Icon: "easel-sketch", Ink: b.Ink, Col: i % 5, Row: i / 5}}
		}
		for _, n := range b.Nodes {
			if n.X == nil || n.Y == nil {
				continue
			}
			k := &keys[5+*n.X+5*(*n.Y)]
			k.Face.Name = n.Label
			k.Face.Kind = face.Tile
			if n.State == "active" && in.Cfg != nil && !in.Cfg.ConsoleStill {
				k.Face.Anim = face.AnimPlay
				k.Face.Fps = min(10, in.Cfg.Frames())
			}
			k.Ident = "hotspot:" + b.ID + "/" + n.ID
			k.Tap = &Action{Kind: "view", View: "consoleeaseldetail", ID: b.ID + "/" + n.ID, Label: "inspect point"}
			// When a portrait and caption occupy different keys the user
			// can tap either half. One node ID and one navigation event.
			partner := -1
			switch presentation {
			case "orbit":
				partner = *n.X + 5*(1-*n.Y)
			case "spotlight":
				if *n.X != 2 || len(b.Nodes) == 3 {
					partner = *n.X + 5*(1-*n.Y)
				}
			case "compare":
				if len(b.Nodes) > 2 {
					partner = *n.X + 5
				}
			}
			if partner >= 0 {
				second := &keys[5+partner]
				second.Tap = k.Tap
				second.Ident = k.Ident + ":caption"
				second.Face.Kind = face.Tile
				second.Face.Name = n.Label
			}
		}
	} else {
		grid := drawEasel(in, b)
		copy(keys[5:], grid[:])
	}
	return keys
}

// Flow descriptive text across keys in reading order. A long label or word
// can be read on the detail view without a scrolling marquee.
func easelText(text, ident string) []Key {
	text = strings.Join(strings.Fields(render.Drawable(text)), " ")
	var items []Key
	for text != "" {
		var lines []string
		for len(lines) < 4 && text != "" {
			cut, space := 0, 0
			for off, r := range text {
				end := off + utf8.RuneLen(r)
				if render.Advance(text[:end], 24, 700) > 126 && cut != 0 {
					break
				}
				if r == ' ' {
					space = off
				}
				cut = end
			}
			if cut < len(text) && space > 0 {
				cut = space
			}
			lines = append(lines, strings.TrimSpace(text[:cut]))
			text = strings.TrimSpace(text[cut:])
		}
		items = append(items, Key{Ident: ident + ":" + itoa(len(items)), Face: face.Key{Kind: face.Flat, Icon: "easel-text", Lines: lines, Name: strings.Join(lines, " "), N: len(items)}})
	}
	return items
}
func easelInfo(in Input, s easel.Snapshot, e easel.Entry, b easel.Board) [N]Key {
	purpose := firstNonEmpty(e.Purpose, e.Title)
	items := easelText(purpose, "easel:purpose")
	if b.ID != e.ID {
		items = append(items, flatKey("stack", "Inside", b.Title, face.Work, "easel:inside"))
	}
	if e.Source != "Example" {
		items = append(items, flatKey("clock-counter-clockwise", "Updated", Age(in.Now.Sub(e.At)), face.Quiet, "easel:at"))
	}
	items = append(items, flatKey("list-checks", itoa(len(b.Nodes))+plural(len(b.Nodes), " node", " nodes"), itoa(len(b.Edges))+plural(len(b.Edges), " link", " links"), face.Quiet, "easel:stats"))
	return listPage(in, "Context", e.Source, items, nil)
}
func easelLeaf(in Input, s easel.Snapshot, b easel.Board, n easel.Node) [N]Key {
	state := map[string]string{"idle": "Detail", "active": "Active", "done": "Done", "blocked": "Blocked", "warning": "Warning"}[n.State]
	items := easelText(n.Detail, "easel:detail")
	if n.Value != "" {
		items = append([]Key{flatKey("gauge", "Value", n.Value, face.Work, "easel:value")}, items...)
	}
	labels := map[string]string{}
	for _, v := range b.Nodes {
		labels[v.ID] = v.Label
	}
	for i, e := range b.Edges {
		var id, dir string
		if e.From == n.ID {
			id, dir = e.To, "To"
		} else if e.To == n.ID {
			id, dir = e.From, "From"
		} else {
			continue
		}
		k := easelJump("consoleeaseldetail", b.ID+"/"+id, "git-pull-request", labels[id], e.Label)
		k.Face.Head = dir
		k.Ident += fmt.Sprintf(":%d", i)
		items = append(items, k)
	}
	if len(items) == 0 {
		items = append(items, flatKey("stack", b.Title, b.Kind, face.Quiet, "easel:origin"))
	}
	return listPage(in, n.Label, state, items, nil)
}
