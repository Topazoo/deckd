package layout

import (
	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/intake/safe"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/face"
)

// "app:<name>" on home brings the app forward, and MORE leaves that app out; "page:<name>" opens a page the settings
// list, each key drawn as home would draw it, a name deckd does not have shown as one, laid out when the settings say.
func TestAppAndPageKeysFromTheSettings(t *testing.T) {
	grid := [][]string{
		{"chats", "chats", "chats", "allchats", "newchat"},
		{"aws", "commands", "page:tools", "app:Spotify", "usage"},
		{"slack", "browser", "mic", "camera", "more"},
	}
	cfg := testCfg(t, config.Config{Grid: grid, Apps: []string{"Spotify", "Notes"},
		Links: map[string]config.Link{"wiki": {Name: "WIKI", URL: "https://wiki.example.com"}},
		Pages: map[string]config.Page{"tools": {Icon: "gear", State: "3 KEYS", Keys: []string{"link:wiki", "app:Notes", "nope"}}}})
	x := inp(t, snapOf(), NewMemory())
	x.Cfg = cfg
	home := Layout(x)
	if k := home[8]; k.Tap == nil || k.Tap.Kind != "app" || k.Tap.Text != "Spotify" || k.Face.Mark != face.MarkOut {
		t.Fatalf("app:Spotify: %+v", k)
	}
	if k := home[7]; k.Tap == nil || k.Tap.View != "page:tools" || k.Face.Name != "TOOLS" || k.Face.Icon != "gear" || k.Face.State != "3 KEYS" || k.Face.Mark != face.MarkPage {
		t.Fatalf("page:tools: %+v", k)
	}

	x.View = View{Name: "page:tools"}
	page := Layout(x)
	if page[0].Ident != "back" || page[1].Face.Name != "TOOLS" {
		t.Fatalf("the page's top: %+v, %+v", page[0].Face, page[1].Face)
	}
	idents := map[string]Key{}
	for _, k := range page {
		idents[k.Ident] = k
	}
	if k := idents["link:wiki"]; k.Tap == nil || k.Tap.URL != "https://wiki.example.com" {
		t.Errorf("link:wiki on the page: %+v", k)
	}
	if k := idents["app:Notes"]; k.Tap == nil || k.Tap.Text != "Notes" {
		t.Errorf("app:Notes on the page: %+v", k)
	}
	if k := idents["nope"]; k.Face.Name != "NO KEY" || k.Face.State != "nope" || k.Face.Lane != face.Stall {
		t.Errorf("a name deckd does not have: %+v", k)
	}

	cfg = testCfg(t, config.Config{Grid: grid, Apps: []string{"Spotify", "Notes"},
		Links:   map[string]config.Link{"wiki": {Name: "WIKI", URL: "https://wiki.example.com"}},
		Pages:   map[string]config.Page{"tools": {Keys: []string{"link:wiki", "app:Notes"}}},
		Layouts: map[string][][]string{"page:tools": {{"back", "title", "", "", ""}, {"", "", "", "", ""}, {"", "", "", "app:Notes", "link:wiki"}}}})
	x.Cfg = cfg
	page = Layout(x)
	if page[13].Ident != "app:Notes" || page[14].Ident != "link:wiki" {
		t.Errorf("laid out: place 14 %q, place 15 %q", page[13].Ident, page[14].Ident)
	}

	x.View = View{Name: "more"}
	for p := 0; p < 4; p++ {
		x.View.Page = p
		for _, k := range Layout(x) {
			if k.Ident == "more:app:Spotify" {
				t.Fatal("MORE lists Spotify, which has its key on home")
			}
		}
	}
}

// A link may open a file or a folder (path) in place of an https address, and show a picture in place of its icon, on
// home and on SITES, each once.
func TestALinkOpensAFileAndShowsAPicture(t *testing.T) {
	cfg := testCfg(t, config.Config{
		Grid: [][]string{{"link:notes", "chats", "chats", "allchats", "newchat"}, {"aws", "commands", "plans", "prs", "usage"},
			{"slack", "browser", "mic", "camera", "more"}},
		Links: map[string]config.Link{"notes": {Name: "NOTES", Path: "~/Documents/notes.md", Image: "~/art/notes.png"}},
		Sites: []config.Link{{Name: "SHARE", Path: "/Volumes/share"}, {Name: "TEAM", URL: "https://team.example.com"}},
	})
	x := inp(t, snapOf(), NewMemory())
	x.Cfg = cfg
	k := Layout(x)[0]
	if k.Tap == nil || k.Tap.Kind != "file" || !strings.HasSuffix(k.Tap.Path, "/Documents/notes.md") || k.Face.Image != "~/art/notes.png" || k.Face.Icon != "" {
		t.Fatalf("link:notes: %+v %+v", k.Face, k.Tap)
	}
	x.View = View{Name: "sites"}
	n := 0
	for _, k := range Layout(x) {
		if k.Ident == "site:/Volumes/share" {
			n++
			if k.Tap == nil || k.Tap.Kind != "file" || k.Tap.Path != "/Volumes/share" {
				t.Errorf("SHARE: %+v", k.Tap)
			}
		}
	}
	if n != 1 {
		t.Errorf("SHARE shows %d times on SITES", n)
	}
}

// MORE's own keys may stand on home ("awake", "log" and the rest), as they are on MORE; MORE then leaves them out.
func TestMoresKeysOnHome(t *testing.T) {
	was := ReceiptsPath
	ReceiptsPath = "/tmp/receipts.jsonl"
	defer func() { ReceiptsPath = was }()
	grid := [][]string{
		{"chats", "chats", "chats", "allchats", "newchat"},
		{"aws", "commands", "awake", "log", "usage"},
		{"slack", "browser", "mic", "camera", "more"},
	}
	x := inp(t, snapOf(), NewMemory())
	x.Cfg = testCfg(t, config.Config{Grid: grid})
	home := Layout(x)
	if k := home[7]; k.Hold == nil || k.Hold.Kind != "awake" || !strings.HasPrefix(k.Face.Name, "KEEP AWAKE") {
		t.Fatalf("awake on home: %+v", k)
	}
	if k := home[8]; k.Tap == nil || k.Tap.Kind != "file" || k.Face.Name != "DECK LOG" {
		t.Fatalf("log on home: %+v", k)
	}
	x.View = View{Name: "more"}
	for p := 0; p < 4; p++ {
		x.View.Page = p
		for _, k := range Layout(x) {
			if strings.HasPrefix(k.Ident, "more:awake") || k.Ident == "more:log" {
				t.Fatalf("MORE still lists %s, which is on home", k.Ident)
			}
		}
	}
}

// Which pages stay on show: the gallery, a page of the settings that says so, an extension's page that said so last.
func TestWhichPagesStay(t *testing.T) {
	cfg := testCfg(t, config.Config{Pages: map[string]config.Page{"board": {Title: "BOARD", Keys: []string{"usage"}, Stay: true},
		"tools": {Title: "TOOLS", Keys: []string{"usage"}}}})
	SetStays("weather:radar", true)
	defer SetStays("weather:radar", false)
	for view, want := range map[string]bool{"gallery": true, "page:board": true, "page:tools": false, "weather:radar": true,
		"weather:week": false, "prs": false, "more": false} {
		if got := Stays(View{Name: view}, cfg); got != want {
			t.Errorf("%s stays %v, want %v", view, got, want)
		}
	}
	SetStays("weather:radar", false)
	if Stays(View{Name: "weather:radar"}, cfg) {
		t.Errorf("a page that stops saying stay still stays")
	}
}

// A script with a hold and no command is a button: always armed, its title and icon from the settings, a tap says to
// hold, and the hold runs the settings' command by the script's name (customization review, S2).
func TestAHoldOnlyScriptIsAButton(t *testing.T) {
	cfg := &config.Config{Scripts: map[string]config.Script{
		"dark":  {Title: "DARK MODE", Icon: "monitor-arrow-up", Hold: &config.ScriptHold{Run: []string{"/usr/bin/osascript", "-e", "x"}, Label: "dark mode"}},
		"plain": {Hold: &config.ScriptHold{Run: []string{"/bin/echo"}, Ms: 2500}},
	}}
	in := Input{Now: time.Now(), Cfg: cfg}
	k := scriptKey(in, "dark")
	if k.Face.Kind != face.Tile || k.Face.Name != "DARK MODE" || k.Face.Icon != "monitor-arrow-up" || k.Face.State != "HOLD 1 SECOND" {
		t.Fatalf("face %+v", k.Face)
	}
	if k.Hold == nil || k.Hold.Kind != "run" || k.Hold.Text != "dark" || k.HoldMs != 1000 {
		t.Fatalf("hold %+v for %d ms", k.Hold, k.HoldMs)
	}
	if k.Tap == nil || strings.Join(k.Tap.Lines, " ") != "HOLD FOR 1 SECOND TO RUN DARK MODE" {
		t.Fatalf("tap %+v", k.Tap)
	}
	if k := scriptKey(in, "plain"); k.Face.Name != "PLAIN" || k.Face.Icon != "terminal" || k.HoldMs != 2500 || k.Face.State != "HOLD 2.5 SECONDS" {
		t.Fatalf("defaults: %+v, %d ms", k.Face, k.HoldMs)
	}
}

// An app key says what its Dock badge says, and stays grey: a count, a dot as NEW, no badge or not running nothing.
// MORE's app keys say the same (customization review, S8).
func TestAnAppKeyShowsItsDockBadge(t *testing.T) {
	x := inp(t, snapOf(), NewMemory())
	x.Cfg = testCfg(t, config.Config{Apps: []string{"Mail", "Messages", "Calendar", "Notes"}})
	x.Apps.Badges = map[string]apps.Badge{"Mail": {Running: true, Label: "4"}, "Messages": {Running: true, Label: "•"},
		"Calendar": {Running: true}}
	for app, want := range map[string][2]string{"Mail": {"4 NEW", string(face.Quiet)}, "Messages": {"NEW", string(face.Quiet)},
		"Calendar": {"", string(face.Quiet)}, "Notes": {"", string(face.Quiet)}} {
		k := appTile(app).Keys(x, 1)[0]
		if k.Face.State != want[0] || string(k.Face.Lane) != want[1] {
			t.Errorf("%s: %q %q, want %q %q", app, k.Face.State, k.Face.Lane, want[0], want[1])
		}
	}
	x.View = View{Name: "more"}
	found := false
	for _, k := range Layout(x) {
		if k.Ident == "more:app:Mail" {
			found = k.Face.State == "4 NEW"
		}
	}
	if !found {
		t.Fatal("MORE's Mail key does not say 4 NEW")
	}
}

// launcher:<name> and folder:<name> put NEW CHAT's keys on home: a fixed launcher starts its chat on a tap, one with a
// match from a copied link, a folder starts claude there; a name the settings lack says so (customization review, S9).
func TestLauncherAndFolderKeys(t *testing.T) {
	dir := t.TempDir()
	x := inp(t, snapOf(), NewMemory())
	x.Cfg = testCfg(t, config.Config{
		Launchers: []config.Launcher{{Name: "Standup", Dir: dir, Prompt: "/standup"}, {Name: "Case", Match: `https://c\.example\.com/\d+`, Dir: dir, Prompt: "/look {link}"}},
		Folders:   []config.Folder{{Name: "api", Dir: dir}},
	})
	key := func(name string) Key {
		tl, ok := tile(name)
		if !ok {
			t.Fatalf("no tile %s", name)
		}
		return tl.Keys(x, 1)[0]
	}
	if k := key("launcher:Standup"); k.Tap == nil || k.Tap.Kind != "launch" || k.Tap.ID != "Standup" || k.Face.State != "STARTS A CHAT" {
		t.Fatalf("fixed launcher %+v / %+v", k.Face, k.Tap)
	}
	if k := key("launcher:Case"); k.Tap == nil || k.Tap.Kind != "clipstart" || k.Face.State != "LINK FROM CLIPBOARD" {
		t.Fatalf("link launcher %+v / %+v", k.Face, k.Tap)
	}
	if k := key("folder:api"); k.Tap == nil || k.Tap.Kind != "newchat" || k.Tap.Path != dir {
		t.Fatalf("folder %+v / %+v", k.Face, k.Tap)
	}
	for name, want := range map[string]string{"launcher:Nope": "NO LAUNCHER NOPE", "folder:nope": "NO FOLDER NOPE"} {
		if k := key(name); k.Face.Name != want || k.Tap != nil {
			t.Errorf("%s: %+v", name, k.Face)
		}
	}
	x.View = View{Name: "newchat"}
	page := Layout(x)
	found := false
	for _, k := range page {
		found = found || (k.Tap != nil && k.Tap.Kind == "launch" && k.Tap.ID == "Standup")
	}
	if !found {
		t.Fatal("NEW CHAT does not start the fixed launcher")
	}
}

// A settings page's layout places every key by its grid name, also the ones whose own id says more (a script's,
// a launcher's, a folder's, MORE's own keys), where those went missing from a page with no spot left for them.
func TestAPageLayoutPlacesEveryKeyByName(t *testing.T) {
	was := ReceiptsPath
	ReceiptsPath = "/tmp/receipts.jsonl"
	defer func() { ReceiptsPath = was }()
	dir := t.TempDir()
	names := []string{"script:deploy", "launcher:Standup", "folder:api", "awake", "log", "link:wiki", "usage"}
	x := inp(t, snapOf(), NewMemory())
	x.Cfg = testCfg(t, config.Config{
		Scripts:   map[string]config.Script{"deploy": {Title: "DEPLOY", Hold: &config.ScriptHold{Run: []string{"/bin/echo"}}}},
		Launchers: []config.Launcher{{Name: "Standup", Dir: dir, Prompt: "/standup"}},
		Folders:   []config.Folder{{Name: "api", Dir: dir}},
		Pages:     map[string]config.Page{"tools": {Title: "TOOLS", Keys: names}},
		Links:     map[string]config.Link{"wiki": {Name: "WIKI", URL: "https://wiki.example.com"}},
		Layouts: map[string][][]string{"page:tools": {
			{"back", "title", "script:deploy", "launcher:Standup", "folder:api"},
			{"awake", "log", "link:wiki", "usage", "blank"},
			{"blank", "blank", "blank", "blank", "blank"}}},
	})
	x.View = View{Name: "page:tools"}
	page := Layout(x)
	for i, n := range names {
		at := []int{2, 3, 4, 5, 6, 7, 8}[i]
		if k := page[at]; k.Face.Kind == face.Blank || !(k.Ident == n || strings.HasSuffix(k.Ident, "/"+n)) {
			t.Errorf("%s: spot %d has %q (%q)", n, at, k.Ident, k.Face.Name)
		}
	}
}

var registerBoomOnce sync.Once

// A tile listed on MORE that panics is one TILE FAILED key there, as on home; MORE itself still draws.
func TestAPanickingTileOnMoreIsOneKey(t *testing.T) {
	safe.Lenient(t)
	registerBoomOnce.Do(func() { RegisterTile("test-boom", TileFunc(func(in Input, n int) []Key { panic("boom") })) })
	SetMoreTiles("test-boom-owner", []string{"test-boom"})
	defer SetMoreTiles("test-boom-owner", nil)
	x := inp(t, snapOf(), NewMemory())
	x.View = View{Name: "more"}
	failed := 0
	for _, k := range Layout(x) {
		if k.Face.Name == "TILE FAILED" {
			failed++
		}
	}
	if failed != 1 {
		t.Fatalf("%d TILE FAILED keys on MORE, want 1", failed)
	}
}

// A launcher with no match and {link} in its prompt says to check its prompt, where it said it starts a chat.
func TestAFixedLauncherWithALinkInItsPromptSaysSo(t *testing.T) {
	k := launcherKey(config.Launcher{Name: "Odd", Dir: t.TempDir(), Prompt: "/investigate {link}"})
	if k.Face.State != "CHECK ITS PROMPT" || k.Face.Lane != face.Stall {
		t.Fatalf("face %+v", k.Face)
	}
}
