package layout

import (
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/render"
)

// ReceiptsPath is where package actions writes the receipts log; main sets it. DECK LOG opens it.
var ReceiptsPath = ""

// newChatPage starts a chat: from a copied link (each launcher in the settings), or in a folder, most used first.
func newChatPage(in Input) [N]Key {
	var items []Key
	for _, l := range in.Cfg.Launchers {
		items = append(items, launcherKey(l))
	}
	for _, f := range folders(in) {
		items = append(items, folderKey(f))
	}
	if len(items) == 0 {
		items = []Key{flatKey("folder-simple", "NO FOLDERS YET", "ADD THEM IN SETTINGS", face.Quiet, "newchat:none")}
	}
	return listPage(in, "NEW CHAT", "PICK WHERE", items, nil)
}

// launcherKey starts a launcher's chat: from a copied link, or with its fixed prompt when it has no match.
func launcherKey(l config.Launcher) Key {
	if l.Fixed() {
		k := Key{Face: face.Key{Kind: face.Tile, Icon: "chat-circle-text", Name: l.Name, State: "STARTS A CHAT", Lane: face.Quiet, Mark: face.MarkOut},
			Tap: &Action{Kind: "launch", ID: l.Name, Label: "start " + l.Name}, Ident: "start:" + l.Name}
		if strings.Contains(l.Prompt, "{link}") { // a prompt for a link, with no match to take one: doctor says why
			k.Face.State, k.Face.Lane = "CHECK ITS PROMPT", face.Stall
		}
		return k
	}
	return Key{Face: face.Key{Kind: face.Tile, Icon: "ticket", Name: l.Name, State: "LINK FROM CLIPBOARD", Lane: face.Quiet, Mark: face.MarkOut},
		Tap: &Action{Kind: "clipstart", ID: l.Name, Label: "start " + l.Name + " from the copied link"}, Ident: "start:" + l.Name}
}

// folderKey starts a chat in a folder.
func folderKey(f config.Folder) Key {
	return Key{Face: face.Key{Kind: face.Tile, Icon: "folder-simple", Name: f.Name, Lane: face.Quiet, Mark: face.MarkOut},
		Tap: &Action{Kind: "newchat", Path: f.Dir, Label: "new chat in " + f.Name}, Ident: "newchat:" + f.Dir}
}

// launcherTile is a launcher's key on home or a page ("launcher:<name>"); folderTile, a folder's ("folder:<name>", by
// the name NEW CHAT shows). One the settings do not have says so (customization review, S9).
func launcherTile(name string) Tile {
	return one(func(in Input) Key {
		if l := in.Cfg.LauncherNamed(name); l != nil {
			return launcherKey(*l)
		}
		return Key{Face: face.Key{Kind: face.Tile, Icon: "ticket", Name: "NO LAUNCHER " + strings.ToUpper(name), State: "ADD IT IN SETTINGS",
			Lane: face.Stall}, Ident: "launcher:" + name}
	})
}

func folderTile(name string) Tile {
	return one(func(in Input) Key {
		for _, f := range folders(in) {
			if f.Name == name {
				return folderKey(f)
			}
		}
		return Key{Face: face.Key{Kind: face.Tile, Icon: "folder-simple", Name: "NO FOLDER " + strings.ToUpper(name), State: "ADD IT IN SETTINGS",
			Lane: face.Stall}, Ident: "folder:" + name}
	})
}

// folders are where NEW CHAT starts chats: the settings' list, or else the folders open and recent chats ran in,
// most chats first.
func folders(in Input) []config.Folder {
	if len(in.Cfg.Folders) > 0 {
		out := make([]config.Folder, 0, len(in.Cfg.Folders))
		for _, f := range in.Cfg.Folders {
			if f.Name == "" {
				f.Name = ShortRepo(f.Dir)
			}
			out = append(out, f)
		}
		return out
	}
	count := map[string]int{}
	for _, s := range in.Snap.Sessions {
		if s.Cwd != "" {
			count[s.Cwd]++
		}
	}
	for _, c := range in.Snap.Closed {
		if c.Cwd != "" {
			count[c.Cwd]++
		}
	}
	dirs := make([]string, 0, len(count))
	for d := range count {
		dirs = append(dirs, d)
	}
	sort.Slice(dirs, func(i, j int) bool {
		if count[dirs[i]] != count[dirs[j]] {
			return count[dirs[i]] > count[dirs[j]]
		}
		return dirs[i] < dirs[j]
	})
	out := make([]config.Folder, 0, len(dirs))
	for _, d := range dirs {
		out = append(out, config.Folder{Name: ShortRepo(d), Dir: d})
	}
	return out
}

// docsPage is the pages in the settings' docs list, in its order (most opened first), as words large enough to read
// across the desk.
func docsPage(in Input) [N]Key {
	items := make([]Key, 0, len(in.Cfg.Docs))
	for _, d := range in.Cfg.Docs {
		items = append(items, linkKey(d, "doc:"))
	}
	state := ""
	if len(in.Cfg.Docs) > 0 {
		state = hostOf(in.Cfg.Docs[0].URL)
	}
	return listPage(in, firstNonEmpty(in.Cfg.DocsTitle, "DOCS"), state, items, nil)
}

func hostOf(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return ""
	}
	return strings.ToUpper(strings.TrimPrefix(p.Host, "www."))
}

// linksOf lists the links of one kind the open chats touched, newest first, once each.
func linksOf(in Input, kind string) []linkSeen {
	seen := map[string]bool{}
	var out []linkSeen
	for _, s := range in.Snap.Sessions {
		for _, l := range s.Links {
			if l.Kind != kind || seen[l.URL] || !config.WebURL(l.URL) {
				continue
			}
			seen[l.URL] = true
			name := linkName(l)
			if from := "FROM " + strings.NewReplacer("-", " ", "_", " ").Replace(DisplayName(s)); l.Kind == "artifact" && l.Title == "" && render.LinkNameFits(from) {
				// 74 of 79 artifact links in a week had no title and drew an age alone (audit 2026-12-08): name the
				// chat it came from, where its title is.
				name = from
			}
			out = append(out, linkSeen{name: name, url: l.URL, at: l.At})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].at.After(out[j].at) })
	return out
}

type linkSeen struct {
	name, url string
	at        time.Time
}

// sitesPage is the team-site pages the open chats published or opened, newest first, then the pinned ones.
func sitesPage(in Input) [N]Key {
	var items []Key
	shown := map[string]bool{}
	// The first site in the settings (the home page) keeps the first key, as the docs page's first does, so the
	// home page sits in the same place on both pages; then the sites chats linked, newest first; then the rest.
	if len(in.Cfg.Sites) > 0 {
		l := in.Cfg.Sites[0]
		shown[firstNonEmpty(l.URL, l.Path)] = true
		items = append(items, linkKey(l, "site:"))
	}
	for _, l := range linksOf(in, "site") {
		if shown[l.url] {
			continue
		}
		shown[l.url] = true
		items = append(items, urlKey("", l.name, "FROM A CHAT "+strings.ToUpper(Age(in.Now.Sub(l.at))), l.url, "site:"+l.url))
	}
	for _, l := range in.Cfg.Sites {
		if addr := firstNonEmpty(l.URL, l.Path); !shown[addr] {
			shown[addr] = true
			items = append(items, linkKey(l, "site:"))
		}
	}
	if len(items) == 0 {
		items = []Key{flatKey("globe", "NO SITES YET", "PIN THEM IN SETTINGS", face.Quiet, "site:none")}
	}
	// The heading names where the sites live, as the docs page does; the keys from chats say so themselves.
	state := ""
	if len(in.Cfg.Sites) > 0 {
		state = hostOf(in.Cfg.Sites[0].URL)
	}
	if !render.Fits(state, 17) {
		state = ""
	}
	return listPage(in, firstNonEmpty(in.Cfg.SitesTitle, "SITES"), state, items, nil)
}

// artifactsPage is the Claude artifacts the open chats published or opened, newest first.
func artifactsPage(in Input) [N]Key {
	var items []Key
	for _, l := range linksOf(in, "artifact") {
		items = append(items, urlKey("", l.name, strings.ToUpper(Age(in.Now.Sub(l.at)))+" AGO", l.url, "artifact:"+l.url))
	}
	if len(items) == 0 {
		items = []Key{flatKey("browsers", "NO ARTIFACTS", "IN OPEN CHATS", face.Quiet, "artifact:none")}
	}
	return listPage(in, "CLAUDE ARTIFACTS", "NEWEST FIRST", items, nil)
}

// awakeNow reports whether KEEP AWAKE's caffeinate is running.
func awakeNow(in Input) bool { return !in.AwakeUntil.IsZero() && in.Now.Before(in.AwakeUntil) }

// awakeKey is KEEP AWAKE: a hold keeps the Mac awake for the settings' hours; while it does, the key says till when
// and a hold lets it sleep. On MORE, and on home as "awake".
func awakeKey(in Input) Key {
	h := in.Cfg.KeepAwakeHours()
	if awakeNow(in) { // the Mac is kept awake: the same key shows till when, and a hold lets it sleep
		return Key{Face: face.Key{Kind: face.Tile, Icon: "coffee", Name: "AWAKE TILL " + clock(in.AwakeUntil), State: "HOLD TO STOP", Lane: face.Work},
			Tap:    &Action{Kind: "say", Lines: []string{"HOLD TO LET", "THE MAC SLEEP"}},
			Hold:   &Action{Kind: "awakeStop", Label: "stop keeping awake"},
			HoldMs: int(DoHold.Milliseconds()), Ident: "more:awake:on"}
	}
	return Key{Face: face.Key{Kind: face.Tile, Icon: "coffee", Name: "KEEP AWAKE " + itoa(h) + "H", State: "HOLD 1 SECOND", Lane: face.Quiet},
		Tap:    &Action{Kind: "say", Lines: []string{"HOLD TO KEEP", "THE MAC AWAKE", itoa(h) + " HOURS"}},
		Hold:   &Action{Kind: "awake", Hours: h, Label: "keep awake " + itoa(h) + "h"},
		HoldMs: int(DoHold.Milliseconds()), Ident: "more:awake:" + itoa(h)}
}

// logKey is DECK LOG, which opens the record of what the deck did; settingsKey is SETTINGS, which opens the settings
// file and turns red when it has an error. On MORE, and on home as "log" and "settings".
func logKey(in Input) (Key, bool) {
	if ReceiptsPath == "" {
		return Key{}, false
	}
	return Key{Face: face.Key{Kind: face.Tile, Icon: "receipt", Name: "DECK LOG", State: "WHAT IT DID", Lane: face.Quiet, Mark: face.MarkOut},
		Tap: &Action{Kind: "file", Path: ReceiptsPath, Label: "open the deck log"}, Ident: "more:log"}, true
}

func settingsKey(in Input) (Key, bool) {
	p := config.Path()
	if !filepath.IsAbs(p) {
		return Key{}, false
	}
	if _, err := os.Stat(p); err != nil {
		return Key{}, false
	}
	k := Key{Face: face.Key{Kind: face.Tile, Icon: "gear", Name: "SETTINGS", State: "OPENS THE FILE", Lane: face.Quiet, Mark: face.MarkOut},
		Tap: &Action{Kind: "file", Path: p, Label: "open the settings"}, Ident: "more:settings"}
	if settingsProblem() != "" { // the deck runs on the settings it had; deckd doctor and the log say what is wrong
		k.Face.State, k.Face.Lane = "FILE HAS AN ERROR", face.Stall
	}
	return k, true
}

// morePage holds what is used rarely: keeping the Mac awake, other apps, the deck's own log and settings.
func morePage(in Input) [N]Key {
	if in.Cfg != nil && in.Cfg.Console {
		extras := consoleExtras(in)
		if len(extras) == 0 {
			extras = append(extras, flatKey("gear", "No extras", "Configured apps", face.Quiet, "extras:none"))
		}
		return listPage(in, "Extras", "Apps + keys", extras, nil)
	}
	var items []Key
	if !onHome(in, "awake") {
		items = append(items, awakeKey(in))
	}
	// First: the call's page when home has no place for it ("callRow": -1, or a call row of MORE, MIC and CAMERA only),
	// since nothing there opens it (share, hand and leave are on it); a browser waiting to pair; then the keys a call,
	// or a meeting about to start, covers on home, so nothing is out of reach.
	var first []Key
	if callOn(in) && callSpot(in) < 0 && onHome(in, "mic") {
		first = append(first, callPageKey(in))
	}
	if k, ok := pairKey(in); ok {
		first = append(first, k)
	}
	items = append(append(first, coveredKeys(in)...), items...)
	if k, ok := macMicKey(in); ok && !onHome(in, "mic") { // with MIC on home, it is the Mac's microphone outside calls
		items = append(items, k)
	}
	if k, ok := meetingsKey(in); ok && !onHome(in, "meetings") {
		items = append(items, k)
	}
	if k, ok := granolaKey(in); ok && !onHome(in, "granola") {
		items = append(items, k)
	}
	if k, ok := autoKey(in); ok && !onHome(in, "autoapprove") {
		items = append(items, k)
	}
	items = append(items, offHome(in)...)
	for _, a := range in.Cfg.Apps {
		if a == "1Password" || onHome(in, "app:"+a) {
			continue // 1Password's key is the signing prompt on a chat; an app on home has its key there
		}
		icon := "arrow-square-out"
		if strings.EqualFold(a, "Granola") {
			icon = "notebook"
		}
		k := Key{Face: face.Key{Kind: face.Tile, Icon: icon, Name: a, Lane: face.Quiet, Mark: face.MarkOut},
			Tap: &Action{Kind: "app", Text: a, Label: "open " + a}, Ident: "more:app:" + a}
		badgeLine(&k.Face, in.Apps.Badges[a])
		items = append(items, k)
	}
	if k, ok := galleryKey(in); ok && !onHome(in, "gallery") {
		items = append(items, k)
	}
	if k, ok := framesKey(in); ok {
		items = append(items, k)
	}
	if k, ok := logKey(in); ok && !onHome(in, "log") {
		items = append(items, k)
	}
	if k, ok := settingsKey(in); ok && !onHome(in, "settings") {
		items = append(items, k)
	}
	// The way off deckd's profile from the deck: deckd draws all 15 keys, so the app's own Switch Profile action has no
	// room here. A hold, as a stray tap would leave a deck on a profile that may have no way back.
	items = append(items, previousProfileKey())
	items = append(items, keysOnMore(in)...)
	return listPage(in, "MORE", "", items, nil)
}

// offHomeOrder is the order MORE lists the place keys a grid leaves off home, so nothing is out of reach.
var offHomeOrder = []string{"artifacts", "docs", "sites", "slack", "browser", "aws", "prs", "plans", "commands", "usage", "allchats", "newchat"}

// offHome is a key for each place the home grid leaves out.
func offHome(in Input) []Key {
	on := map[string]bool{}
	for _, row := range gridOf(in) {
		for _, name := range row {
			on[name] = true
		}
	}
	var out []Key
	for _, name := range offHomeOrder {
		if on[name] || !tileOn(name, in.Cfg) { // a tool that is off is not on MORE either
			continue
		}
		t, ok := tile(name)
		if !ok {
			continue
		}
		for _, k := range t.Keys(in, 1) {
			if k.Face.Name != "" {
				out = append(out, k)
			}
		}
	}
	return out
}

// macMicKey mutes and unmutes the Mac's own microphone, for calls the deck does not know (a Slack huddle, the Teams
// app). ok is false until the level has been read.
func macMicKey(in Input) (Key, bool) {
	m := in.Apps.MacMic
	if !m.Known {
		return Key{}, false
	}
	if m.Volume == 0 {
		return Key{Face: face.Key{Kind: face.Tile, Icon: "microphone-slash", Name: "MAC MIC MUTED", State: "TAP TO UNMUTE", Lane: face.Turn},
			Tap: &Action{Kind: "macMic", Text: "on", Label: "unmute the Mac's microphone"}, Ident: "more:macmic:off"}, true
	}
	return Key{Face: face.Key{Kind: face.Tile, Icon: "microphone", Name: "MAC MIC ON", State: "TAP TO MUTE", Lane: face.Quiet},
		Tap: &Action{Kind: "macMic", Text: "off", Label: "mute the Mac's microphone"}, Ident: "more:macmic:on"}, true
}

// macMuted reports whether the Mac's own microphone is muted: worth seeing from home, and in a call.
func macMuted(in Input) bool { return in.Apps.MacMic.Known && in.Apps.MacMic.Volume == 0 }

// settingsErr is what is wrong with the settings file, if anything (SetSettingsProblem).
var settingsErr atomic.Value

// SetSettingsProblem says what is wrong with the settings file, or "" when nothing is: a file that does not read at
// the start, or an edit while the deck runs that does not read. MORE on home and the SETTINGS key show it.
func SetSettingsProblem(p string) { settingsErr.Store(p) }

func settingsProblem() string {
	p, _ := settingsErr.Load().(string)
	return p
}

func previousProfileKey() Key {
	return Key{Face: face.Key{Kind: face.Tile, Icon: "stack", Name: "PREVIOUS PROFILE", State: "HOLD 1 SECOND", Lane: face.Quiet},
		Tap:    &Action{Kind: "say", Lines: []string{"HOLD TO GO BACK", "TO THE PROFILE", "BEFORE DECKD"}},
		Hold:   &Action{Kind: "profileBack", Label: "previous profile"},
		HoldMs: int(DoHold.Milliseconds()), Ident: "more:profile:back"}
}

// Explicit additions only. The classic More page infers missing destinations
// from legacy tile names, which do not correspond to the console's Home grid.
func consoleExtras(in Input) []Key {
	seen := map[string]bool{"1password": true, "granola": true, "slack": true, "github": true, "github desktop": true, "claude": true, "codex": true, "docker": true, "zoom": true, "microsoft teams": true}
	for _, b := range in.Cfg.Browsers {
		seen[strings.ToLower(b)] = true
	}
	var out []Key
	for _, a := range in.Cfg.Apps {
		name := strings.ToLower(strings.TrimSpace(a))
		if name == "" || seen[name] || onHome(in, "app:"+a) {
			continue
		}
		seen[name] = true
		k := Key{Face: face.Key{Kind: face.Tile, Icon: "arrow-square-out", Name: a, Lane: face.Quiet, Mark: face.MarkOut}, Tap: &Action{Kind: "app", Text: a, Label: "open " + a}, Ident: "more:app:" + a}
		badgeLine(&k.Face, in.Apps.Badges[a])
		out = append(out, k)
	}
	return append(out, keysOnMore(in)...)
}
