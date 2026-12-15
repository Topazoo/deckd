package layout

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/engine/gates"
	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/intake/safe"
	"github.com/topazoo/deckd/internal/render"
)

// Tile fills the places it has on the home grid. Keys gets the frame's input and how many places the tile has, and
// returns that many keys in reading order (a shorter answer is padded with blank keys, a longer one cut).
//
// To add a tile: write a file with a function of this shape and register it in init:
//
//	func init() { RegisterTile("weather", TileFunc(weatherKeys)) }
//
// then put "weather" in the grid (config "grid"). Tiles read in.Snap (sessions, PRs, sources), in.Mem (chat keys,
// seen marks), in.Cfg and in.Ext (data from extension sources). A key's Tap may only go, open or copy; anything that
// changes something belongs on Hold, and package actions refuses it from a tap anyway.
type Tile interface {
	Keys(in Input, n int) []Key
}

// TileFunc makes a function a Tile.
type TileFunc func(in Input, n int) []Key

// Keys calls f.
func (f TileFunc) Keys(in Input, n int) []Key { return f(in, n) }

var (
	tileMu   sync.RWMutex
	tiles    = map[string]Tile{}
	families = map[string]func(name string) Tile{} // by prefix: "weather" makes every "weather:<name>"
)

// RegisterTile adds a tile by name. Names are unique.
func RegisterTile(name string, t Tile) {
	tileMu.Lock()
	defer tileMu.Unlock()
	if _, dup := tiles[name]; dup {
		panic("layout: tile " + name + " registered twice")
	}
	tiles[name] = t
}

// RegisterTileFamily adds every tile named prefix:name: tile makes the tile for the name after the colon. It is how
// an extension's tiles are named in the grid ("weather:now"), as script and link keys are. Like a tile, a prefix is
// registered once, from init; it has no colon, and script, link, app and page are deckd's own.
func RegisterTileFamily(prefix string, tile func(name string) Tile) {
	tileMu.Lock()
	defer tileMu.Unlock()
	if prefix == "" || strings.Contains(prefix, ":") || config.ReservedName(prefix) {
		panic("layout: " + strconv.Quote(prefix) + " cannot name a family of tiles")
	}
	if _, dup := families[prefix]; dup {
		panic("layout: tile family " + prefix + " registered twice")
	}
	families[prefix] = tile
}

// Tiles lists the registered tile names.
func Tiles() []string {
	tileMu.RLock()
	defer tileMu.RUnlock()
	out := make([]string, 0, len(tiles)+len(families))
	for n := range tiles {
		out = append(out, n)
	}
	for p := range families {
		out = append(out, p+":<name>")
	}
	sort.Strings(out)
	return append(out, "app:<name>", "folder:<name>", "launcher:<name>", "link:<name>", "page:<name>", "script:<name>")
}

func tile(name string) (Tile, bool) {
	if script, ok := strings.CutPrefix(name, "script:"); ok && script != "" {
		return scriptKeys(script), true
	}
	if link, ok := strings.CutPrefix(name, "link:"); ok && link != "" {
		return linkTile(link), true
	}
	if app, ok := strings.CutPrefix(name, "app:"); ok && app != "" {
		return appTile(app), true
	}
	if pg, ok := strings.CutPrefix(name, "page:"); ok && pg != "" {
		return pageTile(pg), true
	}
	if l, ok := strings.CutPrefix(name, "launcher:"); ok && l != "" {
		return launcherTile(l), true
	}
	if f, ok := strings.CutPrefix(name, "folder:"); ok && f != "" {
		return folderTile(f), true
	}
	tileMu.RLock()
	defer tileMu.RUnlock()
	if t, ok := tiles[name]; ok {
		return t, true
	}
	if prefix, rest, ok := strings.Cut(name, ":"); ok && rest != "" {
		if f := families[prefix]; f != nil {
			return f(rest), true
		}
	}
	return nil, false
}

// DefaultGrid is the MK.2 home: chats on top, then what to do in the order it has to happen (sign in, run what a chat
// left, apply, merge) with Claude use at the end, then Slack, the browsers, the microphone and the camera, and MORE.
// Docs and team sites are on the BROWSERS page and on MORE: they are places to go, not something to do.
// Config "grid" replaces it; a link key needs config "links".
var DefaultGrid = [][]string{
	{"chats", "chats", "chats", "allchats", "newchat"},
	{"aws", "commands", "plans", "prs", "usage"},
	{"slack", "browser", "mic", "camera", "more"},
}

// onHome reports whether the home grid has the named tile.
func onHome(in Input, name string) bool {
	for _, row := range gridOf(in) {
		for _, n := range row {
			if n == name {
				return true
			}
		}
	}
	return false
}

// gridOf is home's grid: the settings' (layouts' "home", else grid), else one an extension lays out in its code, else
// the default; one without the device's shape is passed over.
func gridOf(in Input) [][]string {
	if g := in.Cfg.HomeGrid(); fits(g) {
		return g
	}
	if _, g, ok := DeclaredHome(); ok && fits(g) {
		return withPlaced(g, in.Cfg)
	}
	return withPlaced(defaultGrid(in.Cfg), in.Cfg)
}

// fits is whether a grid has the device's shape: Rows rows of Cols names.
func fits(g [][]string) bool {
	if len(g) != Rows {
		return false
	}
	for _, row := range g {
		if len(row) != Cols {
			return false
		}
	}
	return true
}

// CheckGrid reports what is wrong with a configured grid: its shape and unknown tiles.
func CheckGrid(g [][]string) []string {
	if len(g) == 0 {
		return nil
	}
	var out []string
	if len(g) != Rows {
		out = append(out, fmt.Sprintf("grid: %d rows, the MK.2 has %d", len(g), Rows))
	}
	for r, row := range g {
		if len(row) != Cols {
			out = append(out, fmt.Sprintf("grid row %d: %d keys, the MK.2 has %d", r+1, len(row), Cols))
		}
		for _, name := range row {
			if _, ok := tile(name); !ok {
				out = append(out, fmt.Sprintf("grid: no tile named %q (tiles: %v)", name, Tiles()))
			}
		}
	}
	return out
}

// positions lists, for each tile name in the grid, its key indexes in reading order.
func positions(g [][]string) (order []string, at map[string][]int) {
	at = map[string][]int{}
	for r, row := range g {
		for c, name := range row {
			if _, seen := at[name]; !seen {
				order = append(order, name)
			}
			at[name] = append(at[name], r*Cols+c)
		}
	}
	return order, at
}

// home draws the grid: each tile once, with all its places.
func home(in Input) [N]Key {
	var k [N]Key
	for i := range k {
		k[i] = blank()
	}
	order, at := positions(gridOf(in))
	for _, name := range order {
		idx := at[name]
		t, ok := tile(name)
		if !ok {
			for _, i := range idx {
				k[i] = Key{Face: face.Key{Kind: face.Flat, Name: "NO TILE", State: name, Lane: face.Stall}, Ident: "missing:" + name}
			}
			continue
		}
		if !tileOn(name, in.Cfg) { // only your own grid names a tool that is off
			for _, i := range idx {
				k[i] = toolOffKey(toolOf[name])
			}
			continue
		}
		keys := safeKeys(t, in, len(idx), name)
		if len(keys) == 1 { // a tile of one Levels key stands across its places when they make a rectangle
			if parts, ok := spread(keys[0], idx); ok {
				for at, part := range parts {
					k[at] = part
				}
				continue
			}
		}
		for j, i := range idx {
			if j < len(keys) {
				k[i] = keys[j]
			}
		}
	}
	if in.Cfg.Console && in.Mem != nil && in.Mem.ReducedHome {
		reduceHome(in, &k)
	}
	if !in.Cfg.Console {
		for _, p := range callRowKeys(in) {
			k[p.at] = p.key
		}
	}
	// A browser waiting to pair takes the bottom right while it waits (2 minutes at most): the pairing was asked for in
	// that browser just then, and its page says where to look.
	if p, ok := pairKey(in); ok {
		// Console pairing is explicit in Meeting → Setup, never a takeover.
		if !in.Cfg.Console {
			k[N-1] = p
		}
	}
	return k
}

// placed is a key the call row puts over home's grid, and the index of the key it covers.
type placed struct {
	at  int
	key Key
}

// callSpot is the home key a call's key takes, and a meeting's JOIN or GO TO MEET key: the call row's last blank key,
// else its last key other than MORE, MIC and CAMERA. MORE is the way to everything not on home, and MIC and CAMERA
// follow the call, so none of them is covered; what is covered is first on MORE meanwhile (coveredKeys). It used to be
// the row's last key, which in the default grid is MORE, so a call hid every page behind it. -1 with no call row
// ("callRow": -1) or one of only those three.
func callSpot(in Input) int {
	r := callRow(in)
	if r < 0 {
		return -1
	}
	row := gridOf(in)[r]
	for c := Cols - 1; c >= 0; c-- {
		if row[c] == "blank" {
			return r*Cols + c
		}
	}
	for c := Cols - 1; c >= 0; c-- {
		if n := row[c]; n != "more" && n != "mic" && n != "camera" {
			return r*Cols + c
		}
	}
	return -1
}

// callRowKeys are the keys the call row puts over home's grid. Muting has to be one press from home, not behind a
// page. With MIC on home (it and CAMERA follow the call), a call takes one key, callSpot, which opens its page (share,
// hand, leave). A grid without MIC gives the call the row's other keys instead: mic, camera, hand, leave and the call;
// when MORE is in the row it keeps its place, and the call's page (which has the hand) takes the last two. Just
// before a meeting with a video link, callSpot is its JOIN key; a Meet meeting open in the browser that the extension
// does not report puts GO TO MEET there instead (meetTabKey): its tab is open, so JOIN would open the meeting twice.
func callRowKeys(in Input) []placed {
	r := callRow(in)
	if r < 0 {
		return nil
	}
	var out []placed
	switch spot := callSpot(in); {
	case callOn(in) && onHome(in, "mic"):
		if spot >= 0 {
			safe.Do("call key", func() { out = []placed{{spot, callPageKey(in)}} })
		}
	case callOn(in):
		var places []int
		for c, name := range gridOf(in)[r] {
			if name != "more" {
				places = append(places, r*Cols+c)
			}
		}
		safe.Do("call row", func() {
			keys := callKeys(in) // mic, camera, hand, leave, the call
			if len(places) < len(keys) && len(keys) == Cols {
				keys = []Key{keys[0], keys[1], keys[3], callPageKey(in)}
			}
			for j, i := range places {
				if j < len(keys) {
					out = append(out, placed{i, keys[j]})
				}
			}
		})
	case spot >= 0:
		safe.Do("join key", func() {
			if m, ok := meetTabKey(in); ok {
				out = []placed{{spot, m}}
			} else if j, ok := joinKey(in); ok {
				out = []placed{{spot, j}}
			}
		})
	}
	return out
}

// coveredKeys are home's keys under the call row's, for MORE to list first, so nothing is out of reach while a call or
// a meeting about to start covers them. Blank keys, and keys of tools that are off, are left out.
func coveredKeys(in Input) []Key {
	var out []Key
	for _, p := range callRowKeys(in) {
		if k, ok := gridKeyAt(in, p.at); ok {
			out = append(out, k)
		}
	}
	return out
}

// gridKeyAt is the key home's grid draws at index i before the call row covers it, as home draws it: the tile gets
// all its places. ok is false for a blank key, or a tile that is missing or off.
func gridKeyAt(in Input, i int) (Key, bool) {
	g := gridOf(in)
	name := g[i/Cols][i%Cols]
	t, ok := tile(name)
	if !ok || name == "blank" || !tileOn(name, in.Cfg) {
		return Key{}, false
	}
	_, at := positions(g)
	idx := at[name]
	keys := safeKeys(t, in, len(idx), name)
	for j, place := range idx {
		if place == i && j < len(keys) && (keys[j].Face.Name != "" || keys[j].Tap != nil) {
			return keys[j], true
		}
	}
	return Key{}, false
}

// safeKeys calls a tile; a tile that panics shows its name in red instead of taking the deck down.
func safeKeys(t Tile, in Input, n int, name string) []Key {
	var keys []Key
	if safe.Do("tile "+name, func() { keys = t.Keys(in, n) }) {
		return keys
	}
	keys = make([]Key, n)
	for i := range keys {
		keys[i] = Key{Face: face.Key{Kind: face.Flat, Name: "TILE FAILED", State: name, Lane: face.Stall}, Ident: "failed:" + name}
	}
	return keys
}

func init() {
	RegisterTile("blank", TileFunc(func(in Input, n int) []Key { return nil }))
	RegisterTile("chats", TileFunc(chatsTile))
	RegisterTile("allchats", one(allChatsKey))
	RegisterTile("newchat", one(newChatKey))
	RegisterTile("aws", one(awsKey))
	RegisterTile("commands", one(commandsKey))
	RegisterTile("plans", one(plansKey))
	RegisterTile("prs", one(prsKey))
	RegisterTile("usage", one(usageKey))
	RegisterTile("docs", one(docsKey))
	RegisterTile("sites", one(sitesKey))
	RegisterTile("artifacts", one(artifactsKey))
	RegisterTile("more", one(moreKey))
	// MORE's own keys, which a grid may put on home too; MORE then leaves them out (customization review, S3).
	RegisterTile("awake", one(awakeKey))
	for name, k := range map[string]func(Input) (Key, bool){"gallery": galleryKey, "meetings": meetingsKey, "log": logKey,
		"settings": settingsKey, "autoapprove": autoKey} {
		RegisterTile(name, one(func(in Input) Key {
			if key, ok := k(in); ok {
				return key
			}
			return blank()
		}))
	}
}

// one makes a single-key tile.
func one(f func(in Input) Key) Tile {
	return TileFunc(func(in Input, n int) []Key { return []Key{f(in)} })
}

func itoa(n int) string { return strconv.Itoa(n) }

func sessionsByID(in Input) map[string]live.SessionSnap {
	out := make(map[string]live.SessionSnap, len(in.Snap.Sessions))
	for _, s := range in.Snap.Sessions {
		out[s.ID] = s
	}
	return out
}

// chatsTile is the home chat row: the chats waiting on you, each on the key Memory gave it.
func chatsTile(in Input, n int) []Key {
	out := make([]Key, n)
	for i := range out {
		out[i] = blank()
	}
	byID := sessionsByID(in)
	var shown []live.SessionSnap
	for id, place := range in.Mem.Chats {
		if s, ok := byID[id]; ok && place < n {
			shown = append(shown, s)
		}
	}
	names := distinctNames(shown)
	for _, s := range shown {
		out[in.Mem.Chats[s.ID]] = chatKey(in, s, names[s.ID])
	}
	if len(shown) == 0 && n > 0 {
		out[0] = Key{Face: face.Key{Kind: face.Flat, Icon: "check-circle", Name: "NO CHATS WAITING", Lane: face.OK}, Ident: "chats:none"}
	}
	return out
}

func allChatsKey(in Input) Key {
	open, working := len(in.Snap.Sessions), 0
	for _, s := range in.Snap.Sessions {
		if s.Lane == "work" {
			working++
		}
	}
	f := face.Key{Kind: face.Tile, Icon: "chats-circle", Name: "ALL CHATS", Mark: face.MarkPage, Lane: face.Quiet}
	switch {
	case in.Mem.waitingOff > 0:
		f.State, f.Lane = fmt.Sprintf("+%d WAITING", in.Mem.waitingOff), face.Turn
		if working > 0 { // the working count stays, so it does not vanish when the key turns amber
			f.Lines = []string{"ALL CHATS", fmt.Sprintf("%d WORKING", working)}
		}
	case working > 0:
		f.State, f.Lane = fmt.Sprintf("%d WORKING", working), face.Work
	case open > 0:
		f.State = fmt.Sprintf("%d OPEN", open)
	default:
		f.State = "NONE OPEN"
	}
	return Key{Face: f, Tap: &Action{Kind: "view", View: "chats", Label: "all chats"}, Ident: "allchats"}
}

func newChatKey(in Input) Key {
	return Key{Face: face.Key{Kind: face.Tile, Icon: "plus-circle", Name: "NEW CHAT", Mark: face.MarkPage, Lane: face.Quiet},
		Tap: &Action{Kind: "view", View: "newchat", Label: "new chat"}, Ident: "newchat"}
}

// awsKey always does something: while signed in it opens the AWS access portal (opened on 18 of 30 days), and once
// the sign-in has run out it starts it again (the browser approval is the confirmation, so it is a tap).
func awsKey(in Input) Key {
	f := face.Key{Kind: face.Tile, Icon: "key", Name: "AWS", Lane: face.Quiet}
	k := Key{Ident: "aws"}
	switch {
	case in.Cfg.SSO() == "":
		f.State, f.Dim = "NOT SET UP", true
	case (in.Snap.SSO.IsZero() || !in.Now.Before(in.Snap.SSO)) && in.Snap.SSOUnsure:
		// The cached sign-in ended and AWS could not be asked (offline, say): no red for what may be fine.
		f.State, f.Mark = "CAN'T CHECK", face.MarkOut
		k.Tap, k.Ident = &Action{Kind: "sso", Label: "aws sso login"}, "aws:unsure"
	case in.Snap.SSO.IsZero() || !in.Now.Before(in.Snap.SSO):
		f.Name, f.State, f.Lane, f.Mark = "SIGN IN TO AWS", "EXPIRED", face.Stall, face.MarkOut
		k.Tap, k.Ident = &Action{Kind: "sso", Label: "aws sso login"}, "aws:expired"
	default:
		// Signed in: the key opens the AWS page, a key per role (with several roles, one portal key did not say
		// which role a press would use).
		f.State, f.Mark = "SIGNED IN", face.MarkPage
		k.Tap = &Action{Kind: "view", View: "aws", Label: "aws"}
	}
	k.Face = f
	return k
}

// count is a home count key: a zero is grey and does nothing; anything else is amber and opens its page.
func count(n int, label []string, view, ident string) Key {
	f := face.Key{Kind: face.Count, Name: itoa(n), Lines: label, Lane: face.Quiet}
	k := Key{Ident: ident}
	if n == 0 {
		f.Dim = true
	} else {
		f.Lane, f.Mark = face.Decide, face.MarkPage
		k.Tap = &Action{Kind: "view", View: view, Label: view}
	}
	k.Face = f
	return k
}

func commandsKey(in Input) Key {
	n := 0
	for _, c := range commandsOf(in) {
		n += keysOf(c)
	}
	// Named like PRS TO MERGE and PLANS TO APPLY: what you do with them. FROM CHATS left readers unsure what a
	// command from a chat was until they opened the page.
	return count(n, []string{plural(n, "COMMAND TO RUN", "COMMANDS TO RUN")}, "commands", "commands")
}

func plansKey(in Input) Key {
	ps := plansOf(in)
	k := count(len(ps), []string{plural(len(ps), "PLAN TO APPLY", "PLANS TO APPLY")}, "plans", "plans")
	if len(ps) == 1 {
		k.Face.State = fitWords(19, planWhere(ps[0].g.Gate), planProject(ps[0].g.Gate))
	}
	return k
}

// prsKey counts your PRs ready to merge, says how many fail their checks or have conflicts, and always opens your PR
// list while you have open PRs (a count of zero would otherwise hide the list). Failing is counted with the PRs page's
// own words (HAS CONFLICTS, CHECKS FAIL), so every PR the red count names sits right after the ready ones there; a
// draft is shown as DRAFT, so a draft's failing checks are not counted.
func prsKey(in Input) Key {
	// No GitHub read has worked since the deck started: a 0 would read as nothing to merge (audit 2026-12-08).
	if src := in.Snap.Sources["github"]; src.At.IsZero() && src.Error != "" {
		return Key{Ident: "prs", Face: face.Key{Kind: face.Tile, Icon: "git-pull-request", Name: "PRS", State: "NO GITHUB DATA", Lane: face.Quiet}}
	}
	// gh has not said who you are, so no PR counts as yours; the deck asks again each minute (audit 2026-12-08).
	if gates.Login() == "" {
		return Key{Ident: "prs", Face: face.Key{Kind: face.Tile, Icon: "git-pull-request", Name: "PRS", State: "NO GITHUB LOGIN", Lane: face.Quiet}}
	}
	prs := myPRs(in)
	ready, failing := 0, 0
	for _, p := range prs {
		if p.Ready {
			ready++
		}
		if _, lane, _ := prStatus(p); lane == face.Stall {
			failing++
		}
	}
	f := face.Key{Kind: face.Count, Name: itoa(ready), Lines: []string{plural(ready, "PR TO MERGE", "PRS TO MERGE")}, Lane: face.Quiet}
	if ready > 0 {
		f.Lane = face.Decide
	} else {
		f.Dim = true
	}
	switch {
	case failing > 0 && ready > 0: // a failing PR is never one of the ready ones
		f.State, f.StateLane = fmt.Sprintf("%d OTHER FAILING", failing), face.Stall
	case failing > 0:
		f.State, f.StateLane = fmt.Sprintf("%d FAILING", failing), face.Stall
	case len(prs) > 0:
		f.State = fmt.Sprintf("%d OPEN", len(prs))
	}
	k := Key{Face: f, Ident: "prs"}
	if len(prs) > 0 {
		k.Face.Mark = face.MarkPage
		k.Tap = &Action{Kind: "view", View: "prs", Label: "my PRs"}
	}
	if stale, mins := githubStale(in); stale && len(prs) > 0 {
		k.Face.StaleMin = &mins
	}
	return k
}

// usageKey shows the Claude window nearer its limit, named, with when it resets; at a limit it says when Claude is
// back, with the day, in plain words: nothing on the deck can fix a limit, so it is not red.
func usageKey(in Input) Key {
	k := Key{Ident: "usage"}
	if in.Cfg.UsageURL != "" {
		k.Tap = &Action{Kind: "url", URL: in.Cfg.UsageURL, Label: "Claude usage"}
	}
	mark := ""
	if k.Tap != nil {
		mark = face.MarkOut
	}
	u := in.Snap.Usage
	if u == nil {
		k.Face = face.Key{Kind: face.Tile, Icon: "sparkle", Name: "CLAUDE USE", State: "NOT READ YET", Mark: mark, Lane: face.Quiet}
		return k
	}
	// A limit whose reset time has passed is left out until new figures come: the last ones can still say 100%, and
	// the key said 5H BACK 9AM at 10 AM (audit 2026-12-08).
	reset := func(at time.Time) bool { return !at.IsZero() && !in.Now.Before(at) }
	fiveOn, weekOn := u.Five != nil && !reset(u.FiveResetsAt), !u.NoWeek && !reset(u.ResetsAt)
	spend := u.Spend
	if spend != nil && reset(spend.ResetsAt) {
		spend = nil
	}
	if !fiveOn && !weekOn && spend == nil {
		k.Face = face.Key{Kind: face.Tile, Icon: "sparkle", Name: "CLAUDE USE", State: "LIMITS RESET", Mark: mark, Lane: face.Quiet}
		return k
	}
	// Both limits, each in its own row and place, under CLAUDE USED: readers asked whether 36% was used or left,
	// and read the switch from the weekly number to the 5-hour one as a jump. Near a limit its row turns amber
	// (no fill: nothing to press; red stays for what a press fixes). A gateway's spend limit has a row of its own,
	// first, with the nearer of the two limits under it.
	var bars []face.Bar
	if spend != nil {
		bars = append(bars, spendBar(spend))
		if fiveOn && weekOn {
			fiveOn, weekOn = *u.Five > u.Pct, *u.Five <= u.Pct
		}
	}
	// A limit used up while extra usage is on no longer stops Claude: it goes on at a cost. One amber row says
	// EXTRA USAGE ON in place of the limits that are used up, and the bottom line still says when they come back.
	extra := false
	row := func(label string, pct int) {
		if pct >= 100 && u.Extra {
			if !extra {
				bars = append(bars, face.Bar{Label: "EXTRA USAGE", Pct: 100, Warn: true, Reading: "ON"})
			}
			extra = true
			return
		}
		bars = append(bars, face.Bar{Label: label, Pct: pct, Warn: pct >= UsageWarn})
	}
	if fiveOn {
		row("5H LIMIT", *u.Five)
	}
	if weekOn {
		row("WEEK LIMIT", u.Pct)
	}
	// The bottom line is about the limit nearer its end: when it resets, or when Claude is back.
	pct, resets, which := u.Pct, u.ResetsAt, "WEEK"
	if fiveOn && (!weekOn || *u.Five > u.Pct) {
		pct, resets, which = *u.Five, u.FiveResetsAt, "5H"
	}
	if !fiveOn && !weekOn { // a spend limit alone
		pct, resets, which = spend.Pct, spend.ResetsAt, "BUDGET"
	}
	line := ""
	switch {
	case which == "BUDGET" && pct >= UsageWarn: // a spend limit resets; whether Claude stops at it is the gateway's
		line = fitWords(19, which+" "+resetWords(resets, in.Now), resetWords(resets, in.Now))
	case pct >= 100:
		line = fitWords(19, which+" "+backWords(resets, in.Now), backWords(resets, in.Now))
	case pct >= UsageWarn:
		line = fitWords(19, which+" "+resetWords(resets, in.Now), resetWords(resets, in.Now))
	}
	f := face.Key{Kind: face.Meter, Name: "CLAUDE USED", Bars: bars, State: line, Mark: mark, Lane: face.Quiet}
	if src, ok := in.Snap.Sources["usage"]; ok && src.Stale {
		m := int(in.Now.Sub(src.At).Minutes())
		f.StaleMin = &m
	}
	k.Face = f
	return k
}

// spendBar is a gateway spend limit's row, BUDGET: the dollars left (or over) when Claude Code has them, else the share
// used.
func spendBar(s *live.Spend) face.Bar {
	b := face.Bar{Label: "BUDGET", Pct: s.Pct, Warn: s.Pct >= UsageWarn}
	if s.UsedUSD != nil && s.LimitUSD != nil {
		if left := *s.LimitUSD - *s.UsedUSD; left >= 0 {
			b.Reading = fmt.Sprintf("$%d LEFT", int(left))
		} else {
			b.Reading = fmt.Sprintf("$%d OVER", int(math.Ceil(-left)))
		}
	}
	return b
}

// UsageWarn is the share of a Claude limit at which CLAUDE USE shows amber words (no fill: nothing to press).
const UsageWarn = 80

// resetWords: "RESETS 3PM" today, "RESETS MON" within the week.
func resetWords(t, now time.Time) string {
	switch {
	case t.IsZero():
		return ""
	case sameDay(t, now):
		return "RESETS " + clock(t)
	}
	return "RESETS " + strings.ToUpper(t.Local().Format("Mon"))
}

// backWords: when Claude is back, always with the day, so an evening key does not leave "3PM" to guess.
func backWords(t, now time.Time) string {
	if t.IsZero() {
		return "BACK LATER"
	}
	return "BACK " + dayClock(t)
}

func sameDay(a, b time.Time) bool {
	a, b = a.Local(), b.Local()
	return a.Year() == b.Year() && a.YearDay() == b.YearDay()
}

func docsKey(in Input) Key {
	if len(in.Cfg.Docs) == 0 {
		return blank()
	}
	return Key{Face: face.Key{Kind: face.Tile, Icon: "book-open-text", Name: firstNonEmpty(in.Cfg.DocsTitle, "DOCS"), Mark: face.MarkPage, Lane: face.Quiet},
		Tap: &Action{Kind: "view", View: "docs", Label: "docs"}, Ident: "docs"}
}

func sitesKey(in Input) Key {
	if len(in.Cfg.Sites) == 0 && len(linksOf(in, "site")) == 0 {
		return blank()
	}
	return Key{Face: face.Key{Kind: face.Tile, Icon: "globe", Name: firstNonEmpty(in.Cfg.SitesTitle, "SITES"), Mark: face.MarkPage, Lane: face.Quiet},
		Tap: &Action{Kind: "view", View: "sites", Label: "sites"}, Ident: "sites"}
}

// artifactsKey opens the artifacts page. Its icon is a page, not the browsers' windows: it sits on the BROWSERS
// page beside the browsers, and is not one.
func artifactsKey(in Input) Key {
	return Key{Face: face.Key{Kind: face.Tile, Icon: "file-text", Name: "CLAUDE ARTIFACTS", Mark: face.MarkPage, Lane: face.Quiet},
		Tap: &Action{Kind: "view", View: "artifacts", Label: "artifacts"}, Ident: "artifacts"}
}

func moreKey(in Input) Key {
	k := Key{Face: face.Key{Kind: face.Tile, Icon: "dots-three-outline", Name: "MORE", Mark: face.MarkPage, Lane: face.Quiet},
		Tap: &Action{Kind: "view", View: "more", Label: "more"}, Ident: "more"}
	switch awake, approving := awakeNow(in), in.Auto.On; {
	case macMuted(in) && !onHome(in, "mic"): // with MIC on home, MIC says so and a tap there unmutes
		// Nobody hears you in any call. The key says so and what to do about it: a hold unmutes the Mac, a tap still
		// opens MORE. It used to say only MAC MIC MUTED, so a press meant to unmute opened MORE.
		k.Face.State, k.Face.StateLane = "HOLD TO UNMUTE MIC", face.Turn
		k.Hold, k.HoldMs = &Action{Kind: "macMic", Text: "on", Label: "unmute the Mac's microphone"}, int(DoHold.Milliseconds())
	case settingsProblem() != "": // the SETTINGS key behind MORE opens the file
		k.Face.State, k.Face.Lane = "SETTINGS ERROR", face.Stall
	case awake && approving:
		k.Face.State, k.Face.StateLane = "AWAKE, APPROVING", face.Work
	case awake: // a Mac that will not sleep is worth seeing from home: the way to stop it is behind this key
		// Says what is awake, not just AWAKE; "MAC AWAKE TILL 12:20AM" is too long for one line.
		t := clock(in.AwakeUntil)
		k.Face.State, k.Face.StateLane = fitWords(19, "MAC AWAKE TILL "+t, "NO SLEEP TILL "+t, "AWAKE TILL "+t), face.Work
	case approving: // approving in your name is worth seeing from home too
		k.Face.State, k.Face.StateLane = fitWords(19, "APPROVING "+in.Auto.Name, "AUTO-APPROVE ON"), face.Work
	}
	return k
}

// linkTile is a key that opens one configured web page ("link:<name>" in the grid, config "links").
func linkTile(name string) Tile {
	return one(func(in Input) Key {
		l, ok := in.Cfg.Links[name]
		if !ok {
			return blank()
		}
		k := linkKey(l, "")
		k.Ident = "link:" + name
		return k
	})
}

// command is a "! " line a chat left for you that the deck does not run itself (approvals, workflow runs, releases,
// scripts); merges and applies have their own keys.
type command struct {
	s live.SessionSnap
	g live.GateSnap
}

// keysOf is how many keys a command takes on COMMANDS: one, or one for each environment a run waits for you to approve.
func keysOf(c command) int {
	if c.g.Gate.Kind == gates.Deploy && c.g.Run != nil {
		return len(c.g.Run.Yours())
	}
	return 1
}

// commandsOf is every command a chat's last reply left you, of every kind: a merge or an apply counts here as well as
// on its PR or plan, since the chat asked you to run it. One whose PR is merged or closed asks nothing and is left
// out, as on the chat's key.
func commandsOf(in Input) []command {
	var out []command
	for _, s := range in.Snap.Sessions {
		seen := map[string]bool{}
		for _, g := range s.Gates {
			if moot(g) || seen[g.Gate.Cmd] {
				continue
			}
			seen[g.Gate.Cmd] = true
			out = append(out, command{s, g})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].s.Since.After(out[j].s.Since) })
	return out
}

// plan is an Atlantis apply a chat offered whose PR is still open.
type plan struct {
	s live.SessionSnap
	g live.GateSnap
}

func plansOf(in Input) []plan {
	if !atlantisOn(in) {
		return nil
	}
	seen := map[string]bool{}
	var out []plan
	for _, s := range in.Snap.Sessions {
		for _, g := range s.Gates {
			// An applied plan is not one to apply, though its PR is open (the chat's key drops it too: live.moot).
			if g.Gate.Kind != gates.Apply || moot(g) || g.Check.Refusal == "APPLIED" || seen[g.Gate.Cmd] {
				continue
			}
			seen[g.Gate.Cmd] = true
			out = append(out, plan{s, g})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].s.Since.After(out[j].s.Since) })
	return out
}

// planWhere names what an apply touches: "PLATFORM PROD".
func planWhere(g gates.Gate) string {
	return strings.TrimSpace(strings.ToUpper(ShortRepo(g.Repo)) + " " + planProject(g))
}

// planProject is the project or folder an apply names: "PROD PLATFORM".
func planProject(g gates.Gate) string {
	return strings.ToUpper(strings.TrimSpace(strings.NewReplacer("-", " ", "_", " ").Replace(lastSeg(firstNonEmpty(g.Project, g.Dir, g.Workspace)))))
}

// fitWords is the first of several ways to say something that fits one line at px, or "" when none does.
func fitWords(px float64, options ...string) string {
	for _, o := range options {
		if o != "" && render.Fits(o, px) {
			return o
		}
	}
	return ""
}

// replacing are the tiles code puts in the spot of one of deckd's keys (an extension's manifest "replaces", Go's
// deck.Replaces), by who asked: tile -> the key it replaces.
var (
	replacingMu sync.RWMutex
	replacing   = map[string]map[string]string{}
)

// SetReplaces says which tiles of owner's take the spot of which of deckd's keys on the home deckd lays out, in place
// of all owner said before (customization review, E14).
func SetReplaces(owner string, tiles map[string]string) {
	replacingMu.Lock()
	defer replacingMu.Unlock()
	if len(tiles) == 0 {
		delete(replacing, owner)
		return
	}
	replacing[owner] = maps.Clone(tiles)
}

// withPlaced is the grid with each key the settings place (config "place"), then each tile code puts in place of one of
// deckd's (SetReplaces), in the spot of the key it replaces: every spot of it, as chats has three. "blank" is the
// first empty spot, as is a key's spot that is not on this home (its tool is off) or that another took first. A tile
// already on this home stays where it is. The settings win over code.
func withPlaced(g [][]string, c *config.Config) [][]string {
	type move struct{ tile, target string }
	var moves []move
	for _, t := range slices.Sorted(maps.Keys(c.Place)) {
		moves = append(moves, move{t, c.Place[t]})
	}
	replacingMu.RLock()
	for _, owner := range slices.Sorted(maps.Keys(replacing)) {
		for _, t := range slices.Sorted(maps.Keys(replacing[owner])) {
			if _, mine := c.Place[t]; !mine {
				moves = append(moves, move{t, replacing[owner][t]})
			}
		}
	}
	replacingMu.RUnlock()
	if len(moves) == 0 {
		return g
	}
	out := make([][]string, len(g))
	for r := range g {
		out[r] = slices.Clone(g[r])
	}
	put := func(target, tile string, all bool) bool {
		done := false
		for r := range out {
			for col := range out[r] {
				if out[r][col] == target && (all || !done) {
					out[r][col], done = tile, true
				}
			}
		}
		return done
	}
	for _, m := range moves {
		if onGrid(out, m.tile) {
			continue
		}
		if m.target == "blank" || !put(m.target, m.tile, true) {
			put("blank", m.tile, false)
		}
	}
	return out
}

// onGrid says whether a grid has the named tile.
func onGrid(g [][]string, name string) bool {
	for _, row := range g {
		if slices.Contains(row, name) {
			return true
		}
	}
	return false
}

// CheckPlace reports what is wrong with the settings' "place": a key deckd does not have, a spot that is not one of
// the default home's keys or "blank", a key that found no spot, or a grid of your own, which place does not change.
func CheckPlace(c *config.Config) []string {
	if len(c.Place) == 0 {
		return nil
	}
	var out []string
	if fits(c.HomeGrid()) {
		out = append(out, "place: your grid lays out home, so place changes nothing there; write the names in the grid")
	}
	spots := map[string]bool{"blank": true}
	for _, row := range DefaultGrid {
		for _, n := range row {
			spots[n] = true
		}
	}
	for _, t := range slices.Sorted(maps.Keys(c.Place)) {
		if _, ok := tile(t); !ok {
			out = append(out, fmt.Sprintf("place: no tile named %q", t))
		}
		if target := c.Place[t]; !spots[target] {
			out = append(out, fmt.Sprintf("place: %q takes the spot of %q, which is not on deckd's home (use one of %v, or blank)",
				t, target, slices.Sorted(maps.Keys(spots))))
		}
	}
	if !fits(c.HomeGrid()) {
		g := withPlaced(defaultGrid(c), c)
		for _, t := range slices.Sorted(maps.Keys(c.Place)) {
			if !onGrid(g, t) {
				out = append(out, fmt.Sprintf("place: %q found no spot: %q is not on home, and home has no empty spot", t, c.Place[t]))
			}
		}
	}
	return out
}
