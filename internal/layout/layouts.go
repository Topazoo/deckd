package layout

import (
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/face"
)

// Layouts: a screen laid out as rows of names, from the settings (config.Config.Layouts, and Grid for home) or from an
// extension's own code (its manifest's layouts). The settings win, screen by screen, so a person can always move a
// key without touching the code.
//
// Home's names are tiles, as in the grid. A page's are "back", "title", "blank" for a key left empty, "" for a spot
// the page's keys with no place of their own fill in reading order, and the page's own keys by name: the key whose id
// is that name, or ends in "/" and that name (the libraries name a page's keys "<page>/<key>").

var (
	declaredMu     sync.RWMutex
	declaredHome   = map[string][][]string{} // by extension
	declaredPages  = map[string][][]string{} // by page view: "<extension>:<page>", or a page of code built into deckd
	declaredSource = map[string]string{}     // by page view: "extension <name>" or "code"
	declaredBy     = map[string][]string{}   // the views each extension declared, to replace them all at once
	codeHome       [][]string                // home as code built into deckd lays it out (package deck)
)

// SetExtensionLayouts records the layouts an extension's code gives: its home (nil for none) and its pages', by the
// page's own name. It replaces what that extension gave before.
func SetExtensionLayouts(ext string, home [][]string, pages map[string][][]string) {
	declaredMu.Lock()
	defer declaredMu.Unlock()
	for _, view := range declaredBy[ext] {
		delete(declaredPages, view)
		delete(declaredSource, view)
	}
	delete(declaredBy, ext)
	delete(declaredHome, ext)
	if len(home) > 0 {
		declaredHome[ext] = home
	}
	for page, rows := range pages {
		view := ext + ":" + page
		declaredPages[view] = rows
		declaredSource[view] = "extension " + ext
		declaredBy[ext] = append(declaredBy[ext], view)
	}
}

// SetCodeLayout records a layout that code built into deckd gives (package deck): "home", or one of its pages by
// name. nil takes it away.
func SetCodeLayout(screen string, rows [][]string) {
	declaredMu.Lock()
	defer declaredMu.Unlock()
	switch {
	case screen == "home":
		codeHome = rows
	case rows == nil:
		delete(declaredPages, screen)
		delete(declaredSource, screen)
	default:
		declaredPages[screen] = rows
		declaredSource[screen] = "code"
	}
}

// DeclaredHome is the home code lays out, and whose: code built into deckd ("code"), else the first extension by name
// that gives one ("extension <name>").
func DeclaredHome() (source string, grid [][]string, ok bool) {
	declaredMu.RLock()
	defer declaredMu.RUnlock()
	if len(codeHome) > 0 {
		return "code", codeHome, true
	}
	names := make([]string, 0, len(declaredHome))
	for n := range declaredHome {
		names = append(names, n)
	}
	if len(names) == 0 {
		return "", nil, false
	}
	sort.Strings(names)
	return "extension " + names[0], declaredHome[names[0]], true
}

// LayoutOf is a screen's layout, "home" or a page's view: the settings', else an extension's; nil for none.
func LayoutOf(cfg *config.Config, screen string) [][]string {
	if screen == "home" {
		if g := cfg.HomeGrid(); len(g) > 0 {
			return g
		}
		_, g, _ := DeclaredHome()
		return g
	}
	return pageLayout(cfg, screen)
}

// pageLayout is how a page is laid out: the settings' layout for it, else its extension's; nil for none.
func pageLayout(cfg *config.Config, view string) [][]string {
	if cfg != nil {
		if rows := cfg.Layouts[view]; len(rows) > 0 {
			return rows
		}
	}
	declaredMu.RLock()
	defer declaredMu.RUnlock()
	return declaredPages[view]
}

// keyNamed is the first key not yet placed whose id is name, or ends in "/" and name; -1 for none.
func keyNamed(items []Key, used []bool, name string) int {
	for i, k := range items {
		if !used[i] && (k.Ident == name || strings.HasSuffix(k.Ident, "/"+name)) {
			return i
		}
	}
	return -1
}

// laidOutPage draws a page by its layout: BACK, the title and the keys named go where the rows say; the page's other
// keys fill the "" spots in reading order, and when they do not fit, the last of those spots is NEXT and the rest come
// on further parts, the placed keys staying on every part. A key named but not on the page this time leaves its spot
// empty, so the others stay where they are. A layout without BACK still gets one, in its first free spot: a page
// always has a way back.
func laidOutPage(in Input, title, state string, items []Key, rows [][]string) [N]Key {
	var k [N]Key
	for i := range k {
		k[i] = blank()
	}
	used := make([]bool, len(items))
	var free []int
	back := false
	cellsOf := map[string][]int{} // each key's name and the places it is named in, for a Levels key across them
	for r := 0; r < Rows; r++ {
		for c := 0; c < Cols; c++ {
			cellsOf[rows[r][c]] = append(cellsOf[rows[r][c]], r*Cols+c)
		}
	}
	for r := 0; r < Rows; r++ {
		for c := 0; c < Cols; c++ {
			i := r*Cols + c
			switch name := rows[r][c]; name {
			case "back":
				k[i], back = backKey(), true
			case "title":
				k[i] = titleKey(title, state)
			case "":
				free = append(free, i)
			case "blank":
			default:
				if j := keyNamed(items, used, name); j >= 0 {
					k[i], used[j] = items[j], true
					if parts, ok := spread(items[j], cellsOf[name]); ok { // its later places find it used
						for at, part := range parts {
							k[at] = part
						}
					}
				}
			}
		}
	}
	if !back {
		if len(free) > 0 {
			k[free[0]] = backKey()
			free = free[1:]
		} else {
			k[0] = backKey()
		}
	}
	var rest []Key
	for i, it := range items {
		if !used[i] {
			rest = append(rest, it)
		}
	}
	if len(rest) <= len(free) {
		for j, it := range rest {
			k[free[j]] = it
		}
		return k
	}
	if len(free) < 2 { // no room for NEXT: the first that fits
		for j := range free {
			k[free[j]] = rest[j]
		}
		return k
	}
	per := len(free) - 1
	parts := (len(rest) + per - 1) / per
	p := in.View.Page
	if p < 0 || p >= parts {
		p = 0
	}
	start := p * per
	end := min(start+per, len(rest))
	for j, it := range rest[start:end] {
		k[free[j]] = it
	}
	next := (p + 1) % parts
	f := face.Key{Kind: face.Tile, Icon: "caret-double-right", Name: "NEXT", State: fmt.Sprintf("%d MORE", len(rest)-end), Lane: face.Quiet}
	if next == 0 {
		f.Icon, f.Name, f.State = "caret-double-left", "FIRST PAGE", fmt.Sprintf("%d OF %d", parts, parts)
	}
	k[free[len(free)-1]] = Key{Face: f, Tap: &Action{Kind: "page", Page: next, Label: "page"}, Ident: "page:" + in.View.Name + ":next"}
	return k
}

// LayoutSource says where a screen's layout comes from: "settings", "extension <name>", or "" when it has none of its
// own (home's default grid, a page's keys in reading order).
func LayoutSource(cfg *config.Config, screen string) string {
	if screen == "home" {
		if len(cfg.HomeGrid()) > 0 {
			return "settings"
		}
		if source, _, ok := DeclaredHome(); ok {
			return source
		}
		return ""
	}
	if cfg != nil && len(cfg.Layouts[screen]) > 0 {
		return "settings"
	}
	declaredMu.RLock()
	defer declaredMu.RUnlock()
	return declaredSource[screen]
}

// LaidOutScreens are the screens with a layout of their own, from the settings or an extension, home first.
func LaidOutScreens(cfg *config.Config) []string {
	seen := map[string]bool{}
	if cfg != nil {
		for s := range cfg.Layouts {
			seen[s] = true
		}
	}
	declaredMu.RLock()
	for s := range declaredPages {
		seen[s] = true
	}
	declaredMu.RUnlock()
	if LayoutSource(cfg, "home") != "" {
		seen["home"] = true
	}
	out := make([]string, 0, len(seen))
	for s := range seen {
		if s != "home" {
			out = append(out, s)
		}
	}
	sort.Strings(out)
	if seen["home"] {
		out = append([]string{"home"}, out...)
	}
	return out
}

// CheckLayout reports what is wrong with a screen's layout: its shape, home's tiles deckd does not have, a page's
// layout without BACK, or a page deckd does not have.
func CheckLayout(screen string, rows [][]string) []string {
	if screen == "home" {
		return CheckGrid(rows)
	}
	var out []string
	if !fits(rows) {
		out = append(out, fmt.Sprintf("layout %s: %d rows of %v keys; the MK.2 has %d rows of %d", screen, len(rows), rowLengths(rows), Rows, Cols))
	}
	back := false
	for _, row := range rows {
		for _, name := range row {
			back = back || name == "back"
		}
	}
	if !back {
		out = append(out, fmt.Sprintf("layout %s: no \"back\": the deck puts BACK in its first free spot", screen))
	}
	if builtin[screen] {
		out = append(out, fmt.Sprintf("layout %s: deckd's own pages are not laid out; an extension's page is <extension>:<page>", screen))
	}
	return out
}

func rowLengths(rows [][]string) []int {
	out := make([]int, len(rows))
	for i, r := range rows {
		out[i] = len(r)
	}
	return out
}
