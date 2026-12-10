package layout

import (
	"net/url"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/render"
)

// The desktop apps on the deck: the browser's tabs, Slack, a Zoom or Meet call, and the AWS roles (package apps reads
// them). Each is a home tile and a page; a call also turns one home row into its controls while it is on.
func init() {
	RegisterTile("browser", one(browserKey))
	RegisterTile("slack", one(slackKey))
	RegisterPage("browser", browserPage)
	RegisterPage("slack", slackPage)
	RegisterPage("aws", awsPage)
}

// browserName names the browsers the deck lists tabs from, for the browser key and page: DIA, or DIA + CHROME when
// it lists two; BROWSERS when their names do not fit (fits is the key's own test); BROWSER when none is set up.
func browserName(in Input, fits func(string) bool) string {
	var names []string
	for _, b := range in.Cfg.TabBrowsers() {
		names = append(names, apps.ShortName(firstNonEmpty(apps.BrowserNamed(b), b)))
	}
	switch s := strings.Join(names, " + "); {
	case len(names) == 0:
		return "BROWSER"
	case len(names) == 1 || fits(s):
		return s
	}
	return "BROWSERS"
}

// manyBrowsers reports whether the deck lists tabs from more than one browser, so each tab names its browser.
func manyBrowsers(in Input) bool { return len(apps.TabBrowsers(in.Cfg.TabBrowsers())) > 1 }

// browserKey opens the browser page: the docs, sites and artifacts pages, then the tabs open in the browsers.
func browserKey(in Input) Key {
	d := in.Apps.Browser
	f := face.Key{Kind: face.Tile, Icon: "browsers", Name: browserName(in, render.TileNameFits), Mark: face.MarkPage, Lane: face.Quiet}
	switch {
	case len(d.Refused()) > 0: // home says so until macOS lets the deck read every browser; the page has the key
		f.State = "ALLOW ACCESS"
	case d.Running():
		f.State = itoa(len(d.Tabs)) + " " + plural(len(d.Tabs), "TAB", "TABS")
	}
	return Key{Face: f, Tap: &Action{Kind: "view", View: "browser", Label: "browser"}, Ident: "browser"}
}

// browserPage: where to go (docs, sites, artifacts), then a key for each browser macOS has not let the deck read, then
// the tabs of all the browsers in one list, the ones you were on lately first: you move between browsers, so the tab
// you just left comes first whichever browser it is in.
func browserPage(in Input) (string, string, []Key) {
	var items []Key
	for _, k := range []Key{docsKey(in), sitesKey(in), artifactsKey(in)} {
		if k.Tap != nil {
			items = append(items, k)
		}
	}
	d := in.Apps.Browser
	for _, app := range d.Refused() {
		items = append(items, Key{Face: face.Key{Kind: face.Tile, Icon: "lock-key", Name: "LET THE DECK SEE " + apps.ShortName(app), State: "OPENS SETTINGS", Lane: face.Stall, Mark: face.MarkOut},
			Tap: &Action{Kind: "settings", Text: "automation", Label: "automation settings"}, Ident: "browser:allow:" + app})
	}
	tabs := append([]apps.Tab(nil), d.Tabs...)
	sort.SliceStable(tabs, func(i, j int) bool {
		a, b := tabs[i], tabs[j]
		if a.Seen.IsZero() != b.Seen.IsZero() {
			return !a.Seen.IsZero()
		}
		return a.Seen.After(b.Seen)
	})
	many := manyBrowsers(in)
	for _, t := range tabs {
		items = append(items, browserTabKey(t, many))
	}
	state := ""
	switch {
	case d.Running():
		state = itoa(len(d.Tabs)) + " " + plural(len(d.Tabs), "TAB", "TABS") + " · RECENT FIRST"
		if !fitsHeading(state) {
			state = itoa(len(d.Tabs)) + " " + plural(len(d.Tabs), "TAB", "TABS")
		}
	case len(d.Refused()) == 0:
		state = "NOT OPEN"
	}
	return browserName(in, render.FlatFits), state, items
}

func fitsHeading(s string) bool { return len([]rune(s)) <= 20 }

// browserTabKey brings one browser tab forward, in its own browser. When the deck lists several browsers, the key's
// last line names the tab's browser first: DIA · GITHUB, CHROME · IN FRONT.
func browserTabKey(t apps.Tab, many bool) Key {
	name := tabName(t)
	prefix := ""
	if many {
		prefix = apps.ShortName(t.App) + " · "
	}
	f := face.Key{Kind: face.Tile, Name: name, State: siteLine(prefix, t.URL), Mark: face.MarkOut, Lane: face.Quiet}
	if t.Front {
		f.State = prefix + "IN FRONT"
	}
	return Key{Face: f, Tap: &Action{Kind: "tab", ID: t.Ref(), Label: "tab " + name}, Ident: "tab:" + t.App + "/" + t.ID}
}

// siteLine is a tab's site for its key's last line, after prefix (its browser's name, when the deck lists several):
// the site's own name, else its host, with leading parts dropped while it does not fit (SEC.ACME.CO for
// broker.sec.acme.co), never past the name the host was registered under (ACME.CO, ACME.CO.UK), then that name
// without its ending (ACME). Last, after a browser's name, the name alone; with none, the site cut with "…".
func siteLine(prefix, u string) string {
	fits := func(t string) bool { return render.Fits(prefix+t, 19) }
	alone := strings.TrimSuffix(prefix, " · ")
	s := apps.Site(u)
	switch {
	case s == "":
		return alone
	case fits(s):
		return prefix + s
	}
	parts := strings.Split(s, ".")
	least := registered(parts)
	for len(parts) > least {
		parts = parts[1:]
		if t := strings.Join(parts, "."); fits(t) {
			return prefix + t
		}
	}
	if len(parts) > 1 && fits(parts[0]) {
		return prefix + parts[0]
	}
	if prefix != "" {
		return alone
	}
	return cutToFit(parts[0], fits)
}

// registered is how many of a host's last parts make the name it was registered under: 2 (ACME.CO), or 3 where the
// ending is two parts (ACME.CO.UK, ACME.COM.AU).
func registered(parts []string) int {
	if len(parts) >= 3 && len(parts[len(parts)-2]) <= 3 {
		return 3
	}
	return 2
}

// hostName names a tab by its address when its title gives no name that fits: the site's own name, else the host
// without www. and its last part (QUARTERLYREVIEW for www.quarterlyreview.com), else as much of that as fits, cut
// with "…"; "" for a tab with no address.
func hostName(u string) string {
	s := apps.Site(u)
	if s == "" || render.WordsTileFits(s) {
		return s
	}
	if i := strings.LastIndex(s, "."); i > 0 {
		s = s[:i]
	}
	if render.WordsTileFits(s) {
		return s
	}
	return cutToFit(s, render.WordsTileFits)
}

// cutToFit is as much of s as fits, with "…" to show the rest was cut; "" when not even one letter does.
func cutToFit(s string, fits func(string) bool) string {
	r := []rune(s)
	for n := len(r) - 1; n > 0; n-- {
		if c := string(r[:n]) + "…"; fits(c) {
			return c
		}
	}
	return ""
}

// tabName names a tab in a few words: a GitHub PR or issue by repo and number, a Meet call as such, anything else
// by the start of its title (up to the first " - ", " | " or " · ").
func tabName(t apps.Tab) string {
	if u, err := url.Parse(t.URL); err == nil {
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		switch {
		case u.Host == "github.com" && len(parts) >= 4 && (parts[2] == "pull" || parts[2] == "issues"):
			return repoNumber(ShortRepo(parts[1]), parts[3], render.WordsTileFits)
		case u.Host == "meet.google.com" && len(parts) == 1 && len(parts[0]) == 12:
			return "MEET CALL"
		}
	}
	title := t.Title
	for _, sep := range []string{" - ", " | ", " · ", " — ", " – "} {
		if i := strings.Index(title, sep); i > 0 {
			title = title[:i]
		}
	}
	title = render.Drawable(title) // after the split: the separators above may be characters the fonts lack
	words := strings.FieldsFunc(strings.ToUpper(title), func(r rune) bool { return unicode.IsSpace(r) })
	out := ""
	for _, w := range words {
		next := strings.TrimSpace(out + " " + w)
		if len([]rune(next)) > 26 || !render.WordsTileFits(next) { // a few words, and all of them on the key
			break
		}
		out = next
	}
	if out == "" { // no title, or its first word alone is too long for the key (a bare address)
		out = hostName(t.URL)
	}
	if out == "" {
		out = "NEW TAB"
	}
	return out
}

// slackKey opens the Slack page; its line is what Slack's Dock badge says. Mentions and direct messages ask you
// something, so they light the key.
func slackKey(in Input) Key {
	s := in.Apps.Slack
	f := face.Key{Kind: face.Tile, Icon: "slack-logo", Name: "SLACK", Mark: face.MarkPage, Lane: face.Quiet}
	switch n := s.Mentions(); {
	case !s.Running:
		f.State = "NOT OPEN"
	case n > 0:
		f.State, f.Lane = itoa(n)+" FOR YOU", face.Turn
	case s.Badge != "":
		f.State = "NEW POSTS"
	}
	return Key{Face: f, Tap: &Action{Kind: "view", View: "slack", Label: "slack"}, Ident: "slack"}
}

// slackPage: Slack itself (where the mentions are), then the channels from the settings, most used first.
func slackPage(in Input) (string, string, []Key) {
	s := in.Apps.Slack
	open := face.Key{Kind: face.Tile, Icon: "slack-logo", Name: "OPEN SLACK", Mark: face.MarkOut, Lane: face.Quiet}
	if n := s.Mentions(); n > 0 {
		open.State, open.Lane = itoa(n)+" FOR YOU", face.Turn
	}
	items := []Key{{Face: open, Tap: &Action{Kind: "slack", Label: "open Slack"}, Ident: "slack:open"}}
	for _, ch := range in.Cfg.Slack.Channels {
		if in.Cfg.Slack.Team == "" {
			break
		}
		name := strings.ToUpper(strings.NewReplacer("-", " ", "_", " ").Replace(strings.TrimPrefix(ch.Name, "#")))
		items = append(items, Key{Face: face.Key{Kind: face.Tile, Icon: "hash", Name: name, Mark: face.MarkOut, Lane: face.Quiet},
			Tap: &Action{Kind: "slack", ID: ch.ID, Label: "#" + ch.Name}, Ident: "slack:" + ch.ID})
	}
	state := ""
	if len(in.Cfg.Slack.Channels) > 0 {
		state = "YOUR CHANNELS"
	}
	return "SLACK", state, items
}

// awsPage: sign in when the sign-in ran out, the portal, links such as a prod access form, then a key per role
// that opens the console in that role. A role that does not answer (prod access not granted now) is grey.
func awsPage(in Input) (string, string, []Key) {
	var items []Key
	signedIn := !in.Snap.SSO.IsZero() && in.Now.Before(in.Snap.SSO)
	if !signedIn && in.Cfg.SSO() != "" {
		k := Key{Face: face.Key{Kind: face.Tile, Icon: "key", Name: "SIGN IN TO AWS", State: "EXPIRED", Lane: face.Stall, Mark: face.MarkOut},
			Tap: &Action{Kind: "sso", Label: "aws sso login"}, Ident: "aws:signin"}
		if in.Snap.SSOUnsure {
			// As on home's AWS key: the sign-in ended and AWS could not be asked (offline, say), so no red for what
			// may be fine. A tap still signs in.
			k.Face = face.Key{Kind: face.Tile, Icon: "key", Name: "AWS", State: "CAN'T CHECK", Lane: face.Quiet, Mark: face.MarkOut}
			k.Ident = "aws:unsure"
		}
		items = append(items, k)
	}
	if in.Cfg.AWSPortal != "" {
		items = append(items, urlKey("key", "AWS PORTAL", "ALL ACCOUNTS", in.Cfg.AWSPortal, "aws:portal"))
	}
	for _, l := range in.Cfg.AWS.Links {
		items = append(items, urlKey(l.Icon, l.Name, l.State, l.URL, "aws:link:"+l.URL))
	}
	checked := map[string]apps.Role{}
	for _, r := range in.Apps.AWS.Roles {
		checked[r.Profile] = r
	}
	profiles := in.Cfg.AWSRoleProfiles()
	for _, p := range profiles {
		account, role := in.Cfg.AWSProfile(p)
		console := in.Cfg.AWSConsoleURL(account, role)
		if console == "" {
			continue
		}
		label := strings.ToUpper(firstNonEmpty(in.Cfg.AWS.Accounts[account], account))
		words := roleWords(role, in.Cfg.AWS.RoleDrop)
		k := urlKey("", label, words, console, "aws:role:"+p)
		k.Tap.Label = "AWS console " + p
		if r, ok := checked[p]; ok && !r.OK {
			// Grey, and the reason in the state line; the account and the role move up to the name lines, since one
			// account often has several roles out at once, and the key must still say which role
			// it is.
			k.Face.Dim = true
			k.Face.State = r.Err
			if r.Err == "NO ACCESS" {
				k.Face.State = "NO ACCESS NOW"
			}
			if words != "" {
				k.Face.Name, k.Face.Lines = "", []string{label, words}
			}
		}
		items = append(items, k)
	}
	state := ""
	if signedIn {
		// No end time: the cache's time is the access token's, which the AWS CLI renews each hour while the sign-in
		// lasts. The sign-in's own end is not in the cache.
		state = "SIGNED IN"
	}
	return "AWS", state, items
}

// roleWords names a role for a key: its words in capitals (FullAccess is FULL ACCESS, Ops_Read_Write is OPS
// READ-WRITE), without the words drop lists.
func roleWords(role string, drop []string) string {
	skip := map[string]bool{}
	for _, d := range drop {
		skip[strings.ToUpper(d)] = true
	}
	var words []string
	cur := []rune{}
	flush := func() {
		if len(cur) > 0 {
			words = append(words, strings.ToUpper(string(cur)))
			cur = cur[:0]
		}
	}
	rs := []rune(role)
	for i, r := range rs {
		switch {
		case r == '_' || r == '-' || r == ' ':
			flush()
		case unicode.IsUpper(r) && i > 0 && unicode.IsLower(rs[i-1]):
			flush()
			cur = append(cur, r)
		default:
			cur = append(cur, r)
		}
	}
	flush()
	var out []string
	for i := 0; i < len(words); i++ {
		w := words[i]
		if skip[w] {
			continue
		}
		if w == "DEVELOPMENT" {
			w = "DEV"
		}
		if w == "READ" && i+1 < len(words) && words[i+1] == "WRITE" {
			w, i = "READ-WRITE", i+1
		}
		out = append(out, w)
	}
	return strings.Join(out, " ")
}

// callOn reports whether a call is on: Zoom's meeting helper is running, or a Meet or Teams tab is in the call (not
// its waiting room, and not a tab left open after it).
func callOn(in Input) bool {
	c := in.Apps.Call
	return c.App == "zoom" || ((c.App == "meet" || c.App == "teams") && (c.Joined || c.Err != ""))
}

// meetTabFor is how long after a tab came to a Meet meeting's address the call row offers it while the extension
// does not report it: most meetings end within the hour, and a tab left open after its call gives the row back.
const meetTabFor = time.Hour

// meetTabKey is the call row's last key while a Meet meeting is open in the browser and the deckd calls extension
// does not report it, so the deck can neither read nor work its controls. Its face says why there is no mute key and
// its tap brings the tab forward, to mute there. Without it, 3 of 4 calls in a week showed nothing at all
// (audit 2026-12-08). Its "call:" ident keeps the deck awake through quiet listening, as a call's keys do.
func meetTabKey(in Input) (Key, bool) {
	if in.Apps.Call.App != "" {
		return Key{}, false
	}
	var best apps.Tab
	for _, t := range in.Apps.Browser.Tabs {
		if apps.MeetLink.MatchString(t.URL) && !t.Opened.IsZero() && in.Now.Sub(t.Opened) < meetTabFor && t.Opened.After(best.Opened) {
			best = t
		}
	}
	if best.ID == "" {
		return Key{}, false
	}
	state := "NO DECK EXTENSION" // integrations/browser-extension is not loaded, or cannot reach the deck
	switch {
	case in.Apps.Extension:
		state = "DECK CAN'T READ IT" // the extension is there and says nothing about this tab
	case in.Apps.ExtensionRefused:
		state = "OLD DECK EXTENSION" // a copy without the pairing key: load the one deckd install wrote (doctor)
	}
	return Key{Face: face.Key{Kind: face.Tile, Icon: "video-camera", Name: "GO TO MEET", State: state, Lane: face.Stall, Mark: face.MarkOut},
		Tap: &Action{Kind: "tab", ID: best.Ref(), Label: "go to the Meet tab"}, Ident: "call:meettab"}, true
}

// callRow is the home row the call takes over, or -1.
func callRow(in Input) int {
	switch r := in.Cfg.CallRow; {
	case r == -1:
		return -1
	case r >= 1 && r <= Rows:
		return r - 1
	}
	return Rows - 1
}

// cantTell is a call control whose state the deck could not read (the page shows its button, not whether it is on).
// Guessing ON made a tap flip it the wrong way, and a tap that only answered could leave him thinking he had muted, so
// the key says it cannot tell and a tap brings the call forward, where the app's own button shows the state.
func cantTell(name, ident, app string) Key {
	return Key{Face: face.Key{Kind: face.Tile, Icon: "question", Name: name + ": CAN'T TELL", State: "TAP TO SEE " + app, Lane: face.Quiet},
		Tap: &Action{Kind: "callfront", Label: "go to the call"}, Ident: ident}
}

// callKeys are the call's controls: mic, camera, hand, leave (a hold), and the call itself. When the deck cannot
// read the call it says what to turn on in their place.
//
// A control keeps one ident whichever state it shows (call:mic for MIC ON and MUTED), so the word its press ends with
// shows on the face it turns into, and a second tap waits for the first instead of flipping the state back (note
// 58). Each tap names the state it is for (Want), so a tap that lands after the state changed under it, say the host
// muted him, presses nothing.
func callKeys(in Input) []Key {
	c := in.Apps.Call
	app := map[string]string{"zoom": "ZOOM", "meet": "MEET", "teams": "TEAMS"}[c.App]
	front := Key{Face: face.Key{Kind: face.Tile, Icon: "video-camera", Name: "GO TO " + app, State: "IN CALL " + strings.ToUpper(Age(in.Now.Sub(c.Since))), Mark: face.MarkOut, Lane: face.Work},
		Tap: &Action{Kind: "callfront", Label: "go to the call"}, Ident: "call:front"}
	if c.Since.IsZero() {
		front.Face.State = "IN CALL"
	}
	hand, leave := handKey(c), leaveKey(c)
	if c.Mic == "" && c.Cam == "" {
		// Neither mic nor camera read: what the row can still do keeps its place (it hid a LEAVE it had read).
		var allow Key
		switch c.Err {
		case "ASKING":
			allow = flatKey("lock-key", "ANSWER THE MAC", "TO READ "+app, face.Stall, "call:asking") // its question about System Events
		case "ACCESSIBILITY":
			allow = Key{Face: face.Key{Kind: face.Tile, Icon: "lock-key", Name: "LET THE DECK WORK ZOOM", State: "ADD STREAM DECK", Lane: face.Stall, Mark: face.MarkOut},
				Tap: &Action{Kind: "settings", Text: "accessibility", Label: "accessibility settings"}, Ident: "call:allow"}
		case "ALLOW":
			allow = Key{Face: face.Key{Kind: face.Tile, Icon: "lock-key", Name: "LET THE DECK WORK " + app, State: "OPENS SETTINGS", Lane: face.Stall, Mark: face.MarkOut},
				Tap: &Action{Kind: "settings", Text: "automation", Label: "automation settings"}, Ident: "call:allow"}
		default:
			allow = flatKey("video-camera", "IN A CALL", "CAN'T READ IT", face.Quiet, "call:unknown")
		}
		return []Key{allow, blank(), hand, leave, front}
	}
	mic := Key{Face: face.Key{Kind: face.Tile, Icon: "microphone", Name: "MIC ON", State: "TAP TO MUTE", Lane: face.Work},
		Tap: &Action{Kind: "call", Text: "mic", Want: "off", Label: "mute"}, Ident: "call:mic"}
	switch {
	case c.Mic == "off":
		mic = Key{Face: face.Key{Kind: face.Tile, Icon: "microphone-slash", Name: "MUTED", State: "TAP TO UNMUTE", Lane: face.Quiet},
			Tap: &Action{Kind: "call", Text: "mic", Want: "on", Label: "unmute"}, Ident: "call:mic"}
	case macMuted(in):
		// The call's mic is on (or unread), but the Mac's own microphone is at zero, so the call hears nothing. What
		// you want from this key then is to be heard: it unmutes the Mac. (The Mac mic key on MORE is out of reach
		// while a call holds the bottom row.)
		mic = Key{Face: face.Key{Kind: face.Tile, Icon: "microphone-slash", Name: "MAC MIC MUTED", State: "TAP TO UNMUTE", Lane: face.Turn},
			Tap: &Action{Kind: "macMic", Text: "on", Label: "unmute the Mac's microphone"}, Ident: "call:mic:macmuted"}
	case c.Mic == "":
		// The call showed no mic state (its button changed): see cantTell.
		mic = cantTell("MIC", "call:mic:unknown", app)
	}
	cam := Key{Face: face.Key{Kind: face.Tile, Icon: "video-camera", Name: "CAMERA ON", State: "TAP TO STOP", Lane: face.Work},
		Tap: &Action{Kind: "call", Text: "cam", Want: "off", Label: "camera off"}, Ident: "call:cam"}
	switch c.Cam {
	case "off":
		cam = Key{Face: face.Key{Kind: face.Tile, Icon: "video-camera-slash", Name: "CAMERA OFF", State: "TAP TO START", Lane: face.Quiet},
			Tap: &Action{Kind: "call", Text: "cam", Want: "on", Label: "camera on"}, Ident: "call:cam"}
	case "":
		// Guessing ON here made a tap over a camera that was off turn it on: see cantTell.
		cam = cantTell("CAMERA", "call:cam:unknown", app)
	}
	return []Key{mic, cam, hand, leave, front}
}

// handKey raises or lowers the hand, as read; blank when the call showed no hand.
func handKey(c apps.Call) Key {
	switch c.Hand {
	case "up":
		return Key{Face: face.Key{Kind: face.Tile, Icon: "hand-palm", Name: "HAND UP", State: "TAP TO LOWER", Lane: face.Turn},
			Tap: &Action{Kind: "call", Text: "hand", Want: "down", Label: "lower hand"}, Ident: "call:hand"}
	case "down":
		return Key{Face: face.Key{Kind: face.Tile, Icon: "hand-palm", Name: "RAISE HAND", Lane: face.Quiet},
			Tap: &Action{Kind: "call", Text: "hand", Want: "up", Label: "raise hand"}, Ident: "call:hand"}
	}
	return blank()
}

// leaveKey leaves the call on a hold; blank when the call showed no way to leave.
func leaveKey(c apps.Call) Key {
	if !c.Leave {
		return blank()
	}
	return Key{Face: face.Key{Kind: face.Tile, Icon: "phone-x", Name: "LEAVE CALL", State: "HOLD 1 SECOND", Lane: face.Quiet},
		Tap:    &Action{Kind: "say", Lines: []string{"HOLD TO", "LEAVE THE CALL"}},
		Hold:   &Action{Kind: "leave", Label: "leave the call"},
		HoldMs: int(DoHold.Milliseconds()), Ident: "call:leave"}
}
