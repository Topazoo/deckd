package media

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/host"
	"github.com/topazoo/deckd/internal/layout"
	"github.com/topazoo/deckd/internal/preview"
)

// Pictures of the libraries' README examples, drawn from the examples themselves: deckd runs a README's code block as
// it runs any extension, with the library file next to it as the README says, and draws the deck once the example's
// keys have come and stopped changing. The Python and TypeScript examples must draw the same picture.

// Example is one README example with a picture: the section whose first code block it is, how the settings name it,
// and what the deck reads and shows while it runs.
type Example struct {
	Name    string      // the picture's file name, without .png
	Alt     string      // what the picture shows, for the README
	Heading string      // the README line that starts its section; the first code block after it is the example
	Ext     string      // the extension's name in the settings, as the README's settings give it
	Place   string      // the grid name of its tile, put in the middle of home as in the README's settings; "" for none
	View    layout.View // what the deck shows: home, or one of the example's pages
	Apps    apps.State
}

// Examples are the README examples with pictures. Each is in both libraries' READMEs, under the same heading.
func Examples() []Example {
	_, st := busyDay()
	call := st
	call.Call = apps.Call{App: "meet", Joined: true, URL: "https://meet.google.com/abc-defg-hij", Mic: "off", Cam: "on", Hand: "down",
		Leave: true, Since: T0.Add(-12 * time.Minute)}
	call.Granola = apps.Granola{Installed: true, Known: true, Recording: true, Since: T0.Add(-11 * time.Minute)}
	return []Example{
		{Name: "sdk-key", Alt: "Home with the example's HELLO key in the middle, saying how many chats wait on you",
			Heading: "## A key", Ext: "hello", Place: "hello:hello", View: layout.View{Name: "home"}, Apps: st},
		{Name: "sdk-page", Alt: "The example's COUNTER page: BACK, its title with how many chats wait, ADD ONE, and RESET on a hold",
			Heading: "## A page", Ext: "counter", View: layout.View{Name: "counter:counter"}, Apps: st},
		{Name: "sdk-reads", Alt: "Home in a Meet call with the mic off and Granola recording: the example's key says MUTED and RECORDING",
			Heading: "## What a key reads", Ext: "meeting", Place: "meeting:meeting", View: layout.View{Name: "home"}, Apps: call},
		{Name: "sdk-layout", Alt: "The COUNTER page laid out: BACK, the title and ADD ONE across the top, RESET on a hold in the bottom right",
			Heading: "## A layout", Ext: "counter", View: layout.View{Name: "counter:counter"}, Apps: st},
		{Name: "sdk-gauges", Alt: "The example's GAUGES page: BUILD at 42%, DISK amber past its warning level, UPLOAD loading, and an equalizer across nine keys",
			Heading: "## Gauges", Ext: "gauges", View: layout.View{Name: "gauges:gauges"}, Apps: st},
	}
}

// Language is one of the libraries: its README, its file, what an example's file is called, and how deckd runs it.
type Language struct {
	Name    string
	Readme  string // from the repository's root
	Library string // from the repository's root; the README says to put it next to your file
	File    string
	Command func(file string) ([]string, error)
}

// Languages are the libraries whose READMEs have the Examples.
func Languages() []Language {
	return []Language{
		{Name: "Python", Readme: "sdk/python/README.md", Library: "sdk/python/deckd.py", File: "example.py", Command: pythonCommand},
		{Name: "TypeScript", Readme: "sdk/typescript/README.md", Library: "sdk/typescript/deckd.mjs", File: "example.mjs", Command: nodeCommand},
	}
}

// ErrNoInterpreter is a machine without the Python or Node an example needs.
var ErrNoInterpreter = errors.New("not on this machine")

// pythonCommand runs a file as the README's settings do: python3 and the file, which finds deckd.py next to it (-I
// would leave the file's own folder off the import path).
func pythonCommand(file string) ([]string, error) {
	if _, err := os.Stat("/usr/bin/python3"); err == nil {
		return []string{"/usr/bin/python3", file}, nil
	}
	p, err := exec.LookPath("python3")
	if err != nil {
		return nil, fmt.Errorf("python3: %w", ErrNoInterpreter)
	}
	return []string{p, file}, nil
}

func nodeCommand(file string) ([]string, error) {
	p, err := exec.LookPath("node")
	if err != nil {
		return nil, fmt.Errorf("node: %w", ErrNoInterpreter)
	}
	return []string{p, file}, nil
}

// exampleWait is how long DrawExample waits for an example's keys, and settled how long they must stay the same.
var exampleWait, settled = 20 * time.Second, time.Second

// DrawExample runs e as written in l's README, from the repository at root, and draws the deck as it shows e's keys.
func DrawExample(root string, e Example, l Language) (*image.RGBA, error) {
	readme, err := os.ReadFile(filepath.Join(root, l.Readme)) // #nosec G304 -- the repository's own README
	if err != nil {
		return nil, err
	}
	code, err := codeBlock(string(readme), e.Heading)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", l.Readme, err)
	}
	lib, err := os.ReadFile(filepath.Join(root, l.Library)) // #nosec G304 -- the repository's own library
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "deckd-example-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(filepath.Join(dir, filepath.Base(l.Library)), lib, 0o600); err != nil { // #nosec G703 -- a name of Languages' own, in a folder made here
		return nil, err
	}
	file := filepath.Join(dir, l.File)
	if err := os.WriteFile(file, []byte(code), 0o600); err != nil { // #nosec G703 -- a name of Languages' own, in a folder made here
		return nil, err
	}
	command, err := l.Command(file)
	if err != nil {
		return nil, err
	}
	settings, err := exampleSettings(e.Ext, command, e.Place)
	if err != nil {
		return nil, err
	}
	snap, _ := busyDay()
	in, err := Scene{Name: e.Name, Settings: settings, Snap: snap, Apps: e.Apps, View: e.View}.Input()
	if err != nil {
		return nil, err
	}
	var mu sync.Mutex
	var said []string
	defer layout.SetExtensionLayouts(e.Ext, nil, nil) // after the host stops: an example's layouts are its own
	ctx, cancel := context.WithCancel(context.Background())
	h := host.Start(ctx, in.Cfg, func(f string, a ...any) {
		mu.Lock()
		said = append(said, fmt.Sprintf(f, a...))
		mu.Unlock()
	}, nil)
	defer func() {
		cancel()
		h.Wait()
	}()
	var last []face.Key
	var since time.Time
	for end := time.Now().Add(exampleWait); ; time.Sleep(50 * time.Millisecond) {
		faces := facesOf(layout.Layout(in))
		shown, stopped := exampleShown(e, faces)
		switch {
		case stopped:
			mu.Lock()
			defer mu.Unlock()
			return nil, fmt.Errorf("%s in %s: the example stopped (deckd's log: %s)", e.Name, l.Name, strings.Join(said, "; "))
		case !shown:
		case !reflect.DeepEqual(faces, last):
			last, since = faces, time.Now()
		case time.Since(since) >= settled:
			img, over := preview.Grid(last, layout.Cols)
			if len(over) > 0 {
				return nil, fmt.Errorf("%s in %s: %q does not fit (%s)", e.Name, l.Name, over[0].Text, over[0].Where)
			}
			return img, nil
		}
		if time.Now().After(end) {
			mu.Lock()
			defer mu.Unlock()
			return nil, fmt.Errorf("%s in %s: its keys did not come in %v (deckd's log: %s)", e.Name, l.Name, exampleWait,
				strings.Join(said, "; "))
		}
	}
}

// exampleShown is whether the deck shows the example's own keys, not deckd's word that it is starting, and stopped
// whether it says the example stopped. A page counts only once the deck shows it: BACK, then its title, then any of its
// keys, which may have no words (an equalizer's bars); a page deckd does not know yet shows home.
func exampleShown(e Example, faces []face.Key) (shown, stopped bool) {
	k := faces[layout.Cols+2] // the middle of home, where exampleSettings puts the tile
	if e.Place == "" {
		k = faces[1] // the page's title
		if faces[0].Name != "BACK" || !slices.ContainsFunc(faces[2:], func(f face.Key) bool { return f.Kind != face.Blank }) {
			return false, false
		}
	}
	return k.Name != "" && k.State != "STARTING" && k.State != "STOPPED", k.State == "STOPPED"
}

func facesOf(keys [layout.N]layout.Key) []face.Key {
	out := make([]face.Key, len(keys))
	for i, k := range keys {
		out[i] = k.Face
	}
	return out
}

// exampleSettings are the scenes' settings with the example as an extension, and its tile in the middle of home as the
// README's settings put it.
func exampleSettings(ext string, command []string, place string) (string, error) {
	var s map[string]any
	if err := json.Unmarshal([]byte(everything), &s); err != nil {
		return "", err
	}
	s["extensions"] = map[string]any{ext: map[string]any{"command": command}}
	if place != "" {
		s["grid"] = [][]string{
			{"chats", "chats", "chats", "allchats", "newchat"},
			{"aws", "commands", place, "prs", "usage"},
			{"slack", "browser", "mic", "camera", "more"},
		}
	}
	b, err := json.Marshal(s)
	return string(b), err
}

// codeBlock is the first fenced code block in a README's section, the one that starts at the line heading.
func codeBlock(readme, heading string) (string, error) {
	lines := strings.Split(readme, "\n")
	i := slices.Index(lines, heading)
	if i < 0 {
		return "", fmt.Errorf("no section %q", heading)
	}
	start := -1
	for j := i + 1; j < len(lines); j++ {
		switch {
		case start < 0 && strings.HasPrefix(lines[j], "## "):
			return "", fmt.Errorf("section %q has no code block", heading)
		case strings.HasPrefix(lines[j], "```") && start < 0:
			start = j + 1
		case strings.HasPrefix(lines[j], "```"):
			return strings.Join(lines[start:j], "\n") + "\n", nil
		}
	}
	return "", fmt.Errorf("section %q: its code block does not end", heading)
}
