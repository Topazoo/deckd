package layout

import (
	"fmt"
	"github.com/topazoo/deckd/internal/config"
	"strings"
	"sync"

	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/intake/safe"
)

// Page is a page an extension adds: its title, a small line under it, and its keys in reading order. The deck adds
// BACK, the title key and paging. Register it with RegisterPage and open it from a key with
// Action{Kind: "view", View: name}.
type Page func(in Input) (title, state string, keys []Key)

var (
	pageMu sync.RWMutex
	pages  = map[string]Page{}
)

// RegisterPage adds a page by name. Names are unique and may not shadow the deck's own pages.
func RegisterPage(name string, p Page) {
	pageMu.Lock()
	defer pageMu.Unlock()
	if _, dup := pages[name]; dup || builtin[name] {
		panic("layout: page " + name + " registered twice")
	}
	pages[name] = p
}

var builtin = map[string]bool{"consoleeasel": true, "consoleeaseldetail": true, "consoleeasels": true, "consoleexamples": true, "consoleeaselinfo": true, "consolecity": true, "consolegame": true, "consolespectrum": true, "landscape": true, "consolemeeting": true, "consolefun": true, "consolesystem": true, "home": true, "chats": true, "closed": true, "prs": true, "pr": true, "plans": true, "plan": true,
	"commands": true, "newchat": true, "docs": true, "sites": true, "artifacts": true, "more": true, "call": true, "frames": true, "gallery": true}

// page draws the page the deck is on.
func page(in Input) [N]Key {
	switch in.View.Name {
	case "consoleeasels":
		return libraryPage(in)
	case "consoleexamples":
		return examplesPage(in)
	case "consoleeasel", "consoleeaseldetail", "consoleeaselinfo":
		return easelPage(in)
	case "consolemeeting":
		return consoleMeetingPage(in)
	case "consolefun", "consolecity":
		return cityPage(in)
	case "consolegame":
		return puzzlePage(in)
	case "consolespectrum":
		return spectrumPage(in)
	case "landscape":
		return landscapePage(in)
	case "consolesystem":
		return consoleSystemPage(in)
	case "chats":
		return chatsPage(in)
	case "closed":
		return closedPage(in)
	case "prs":
		return prsPage(in)
	case "pr":
		return prPage(in)
	case "plans":
		return plansPage(in)
	case "plan":
		return planPage(in)
	case "commands":
		return commandsPage(in)
	case "newchat":
		return newChatPage(in)
	case "docs":
		return docsPage(in)
	case "sites":
		return sitesPage(in)
	case "artifacts":
		return artifactsPage(in)
	case "more":
		return morePage(in)
	case "call":
		if in.Cfg.Console {
			return consoleMeetingPage(in)
		}
		return callPage(in)
	case "frames":
		return framesPage(in)
	case "gallery":
		return galleryPage(in)
	}
	if name, ok := strings.CutPrefix(in.View.Name, "page:"); ok {
		return settingsPage(in, name)
	}
	pageMu.RLock()
	p, ok := pages[in.View.Name]
	pageMu.RUnlock()
	if !ok {
		return home(in)
	}
	var title, state string
	var keys []Key
	if !safe.Do("page "+in.View.Name, func() { title, state, keys = p(in) }) {
		title, state, keys = "PAGE FAILED", in.View.Name, nil
	}
	if rows := pageLayout(in.Cfg, in.View.Name); fits(rows) {
		return laidOutPage(in, title, state, keys, rows)
	}
	return listPage(in, title, state, keys, nil)
}

func backKey() Key {
	return Key{Face: face.Key{Kind: face.Tile, Icon: "arrow-left", Name: "BACK", Lane: face.Quiet}, Tap: &Action{Kind: "back", Label: "back"}, Ident: "back"}
}

// titleKey names the page: words on black with a rule under them and no icon, so it reads as a heading, not as the
// key that opened the page.
func titleKey(title, state string) Key {
	return Key{Face: face.Key{Kind: face.Flat, Name: title, State: state, Title: true}, Ident: "title:" + title}
}

// listPage lays out a page: BACK, the title, then the keys in reading order. A fixed key keeps the bottom-right
// corner. A list longer than the page shows NEXT before it; NEXT on the last part goes back to the first.
func listPage(in Input, title, state string, items []Key, fixed *Key) [N]Key {
	var k [N]Key
	for i := range k {
		k[i] = blank()
	}
	k[0], k[1] = backKey(), titleKey(title, state)
	slots := N - 2
	if fixed != nil {
		slots--
	}
	per, parts := slots, 1
	if len(items) > slots {
		per = slots - 1
		parts = (len(items) + per - 1) / per
	}
	p := in.View.Page
	if p < 0 || p >= parts {
		p = 0
	}
	start := p * per
	end := min(start+per, len(items))
	copy(k[2:], items[start:end])
	last := N - 1
	if fixed != nil {
		k[last] = *fixed
		last--
	}
	if parts > 1 {
		next := (p + 1) % parts
		f := face.Key{Kind: face.Tile, Icon: "caret-double-right", Name: "NEXT", State: fmt.Sprintf("%d MORE", len(items)-end), Lane: face.Quiet}
		if next == 0 {
			f.Icon, f.Name, f.State = "caret-double-left", "FIRST PAGE", fmt.Sprintf("%d OF %d", parts, parts)
		}
		if in.Cfg != nil && in.Cfg.Console {
			f.Name = "Next"
			f.State = fmt.Sprintf("%d more", len(items)-end)
			if next == 0 {
				f.Name, f.State = "First", fmt.Sprintf("%d of %d", parts, parts)
				if p > 1 && k[last-1].Face.Kind == face.Blank {
					k[last-1] = Key{Ident: "page:" + in.View.Name + ":prev", Tap: &Action{Kind: "page", Page: p - 1, Label: "previous page"}, Face: face.Key{Kind: face.Tile, Icon: "arrow-left", Name: "Previous", State: fmt.Sprintf("%d of %d", p, parts)}}
				}
			}
		}
		// One ident on every part: with the part's number in it, NEXT changed after each tap, and the guard after a
		// key changes dropped a quick second tap with no word (audit 2026-12-08).
		k[last] = Key{Face: f, Tap: &Action{Kind: "page", Page: next, Label: "page"}, Ident: "page:" + in.View.Name + ":next"}
	}
	return k
}

// flatKey is information on a page, not a button.
func flatKey(icon, name, state string, lane face.Lane, ident string) Key {
	return Key{Face: face.Key{Kind: face.Flat, Icon: icon, Name: name, State: state, Lane: lane}, Ident: ident}
}

// linkKey is a key for one of the settings' links: it opens its https address, or its file or folder (path), and
// shows its picture (image) where the icon would go, or its icon. prefix names the place it shows: its ident is
// prefix and the address.
func linkKey(l config.Link, prefix string) Key {
	k := urlKey(l.Icon, l.Name, l.State, l.URL, prefix+firstNonEmpty(l.URL, l.Path))
	if l.URL == "" && l.Path != "" {
		k.Tap = &Action{Kind: "file", Path: l.Path, Label: l.Name}
	}
	if l.Image != "" {
		k.Face.Image, k.Face.Icon = l.Image, ""
	}
	return k
}

// urlKey opens a web page; with no icon its words are drawn larger.
func urlKey(icon, name, state, url, ident string) Key {
	return Key{Face: face.Key{Kind: face.Tile, Icon: icon, Name: name, State: state, Mark: face.MarkOut, Lane: face.Quiet},
		Tap: &Action{Kind: "url", URL: url, Label: name}, Ident: ident}
}
