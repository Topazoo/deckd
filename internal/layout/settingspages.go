package layout

import (
	"github.com/topazoo/deckd/internal/apps"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/topazoo/deckd/internal/face"
)

// Keys and pages from the settings alone: "app:<name>" brings an app forward, and "page:<name>" opens a page of keys
// the settings list (config Pages), so a person groups keys without writing an extension (customization review of
// 2026-12-12, M1 and M2).

// appTile is a key that brings one app forward ("app:<name>"). The app joins the settings' apps when its key is named,
// so the app action allows it.
func appTile(name string) Tile {
	return one(func(in Input) Key {
		icon := "arrow-square-out"
		if strings.EqualFold(name, "Granola") {
			icon = "notebook"
		}
		k := Key{Face: face.Key{Kind: face.Tile, Icon: icon, Name: name, Lane: face.Quiet, Mark: face.MarkOut},
			Tap: &Action{Kind: "app", Text: name, Label: "open " + name}, Ident: "app:" + name}
		badgeLine(&k.Face, in.Apps.Badges[name])
		return k
	})
}

// pageTile is a key that opens a page from the settings ("page:<name>"): its icon, title and line.
func pageTile(name string) Tile {
	return one(func(in Input) Key {
		p, ok := in.Cfg.Pages[name]
		if !ok {
			return Key{Face: face.Key{Kind: face.Tile, Icon: "folder-simple", Name: "NO PAGE " + strings.ToUpper(name),
				State: "ADD IT IN SETTINGS", Lane: face.Stall}, Ident: "page:" + name}
		}
		return Key{Face: face.Key{Kind: face.Tile, Icon: firstNonEmpty(p.Icon, "folder-simple"), Name: p.Title, State: p.State,
			Lane: face.Quiet, Mark: face.MarkPage}, Tap: &Action{Kind: "view", View: "page:" + name, Label: p.Title},
			Ident: "page:" + name}
	})
}

// settingsPage draws a page from the settings: each name as home would draw it, one key a name; laid out with
// layouts["page:<name>"], else in order with NEXT. A name deckd does not have shows as one, so it can be fixed.
func settingsPage(in Input, name string) [N]Key {
	p, ok := in.Cfg.Pages[name]
	if !ok {
		return home(in)
	}
	keys := make([]Key, 0, len(p.Keys))
	for _, n := range p.Keys {
		t, ok := tile(n)
		if !ok {
			keys = append(keys, Key{Face: face.Key{Kind: face.Tile, Icon: "question", Name: "NO KEY", State: n, Lane: face.Stall},
				Ident: n})
			continue
		}
		got := safeKeys(t, in, 1, n)
		if len(got) == 0 {
			continue
		}
		k := got[0]
		switch { // the name a layout places it by: a key's own id may say more (script:deploy|armed, start:Standup)
		case k.Ident == "":
			k.Ident = n
		case k.Ident != n && !strings.HasSuffix(k.Ident, "/"+n):
			k.Ident += "/" + n // kept, not replaced: the hold guard compares the whole id
		}
		keys = append(keys, k)
	}
	view := "page:" + name
	if rows := pageLayout(in.Cfg, view); fits(rows) {
		return laidOutPage(in, p.Title, "", keys, rows)
	}
	return listPage(in, p.Title, "", keys, nil)
}

// onMore are the tiles extensions and Go code list on MORE, by who asked: an extension's are "<extension>:<tile>".
var (
	onMoreMu sync.RWMutex
	onMore   = map[string][]string{}
)

// SetMoreTiles lists tiles on MORE, after MORE's own keys, in place of all owner listed before (customization review,
// S6). A tile the grid puts on home is not listed again.
func SetMoreTiles(owner string, names []string) {
	onMoreMu.Lock()
	defer onMoreMu.Unlock()
	if len(names) == 0 {
		delete(onMore, owner)
		return
	}
	onMore[owner] = slices.Clone(names)
}

// keysOnMore is the first key of each tile listed on MORE, by owner and then in the order each gave.
func keysOnMore(in Input) []Key {
	onMoreMu.RLock()
	var names []string
	for _, owner := range slices.Sorted(maps.Keys(onMore)) {
		names = append(names, onMore[owner]...)
	}
	onMoreMu.RUnlock()
	var out []Key
	for _, name := range names {
		t, ok := tile(name)
		if !ok || onHome(in, name) {
			continue
		}
		if ks := safeKeys(t, in, 1, name); len(ks) > 0 && ks[0].Face.Kind != face.Blank {
			out = append(out, ks[0])
		}
	}
	return out
}

// badgeLine puts an app's Dock badge on its key's line: a count as 4 NEW, a dot as NEW. The key stays grey: amber is
// for what waits on you (a chat, a Slack mention), and an app's count is as often newsletters.
func badgeLine(f *face.Key, b apps.Badge) {
	switch n := b.Count(); {
	case !b.Running:
	case n > 0:
		f.State = itoa(n) + " NEW"
	case b.Label != "":
		f.State = "NEW"
	}
}
