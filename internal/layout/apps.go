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
	RegisterTile("mic", one(micKey))
	RegisterTile("camera", one(cameraKey))
	RegisterPage("browser", browserPage)
	RegisterPage("slack", slackPage)
	RegisterPage("aws", awsPage)
}

// browserName names the browser key and page: the one browser the deck reads tabs from (DIA), BROWSERS when it reads
// two or more, BROWSER when none is set up.
func browserName(in Input) string {
	names := in.Cfg.TabBrowsers()
	switch len(names) {
	case 0:
		return "BROWSER"
	case 1:
		return apps.ShortName(firstNonEmpty(apps.BrowserNamed(names[0]), names[0]))
	}
	return "BROWSERS"
}

// manyBrowsers reports whether the deck reads tabs from more than one browser: then the browser page has a key for each
// open browser, and each browser's tabs have a page of their own.
func manyBrowsers(in Input) bool { return len(apps.TabBrowsers(in.Cfg.TabBrowsers())) > 1 }

// browserKey opens the browser page: the docs, sites and artifacts pages, then the browser's tabs, or with two or more
// browsers a key for each.
func browserKey(in Input) Key {
	d := in.Apps.Browser
	f := face.Key{Kind: face.Tile, Icon: "browsers", Name: browserName(in), Mark: face.MarkPage, Lane: face.Quiet}
	switch {
	case len(d.Refused()) > 0: // home says so until macOS lets the deck read every browser; the page has the key
		f.State = "ALLOW ACCESS"
	case d.Running():
		f.State = tabCount(len(d.Tabs))
	}
	return Key{Face: f, Tap: &Action{Kind: "view", View: "browser", Label: "browser"}, Ident: "browser"}
}

// browserPage: where to go (docs, sites, artifacts), then the browser's tabs, the ones you were on lately first. With
// two or more browsers, a key for each open one instead, in the order the settings name them, which opens that
// browser's tabs: each list stays short, and you know which browser a tab is in.
func browserPage(in Input) (string, string, []Key) {
	if in.Cfg != nil && in.Cfg.Console {
		return browserDirectory(in)
	}
	if in.View.ID != "" {
		return browserTabsPage(in, in.View.ID)
	}
	var items []Key
	for _, k := range []Key{docsKey(in), sitesKey(in), artifactsKey(in)} {
		if k.Tap != nil {
			items = append(items, k)
		}
	}
	d := in.Apps.Browser
	if !manyBrowsers(in) {
		for _, app := range d.Refused() {
			items = append(items, allowKey(app))
		}
		items = append(items, tabKeys(d.Tabs)...)
		return browserName(in), tabsState(d.Running(), len(d.Refused()) > 0, len(d.Tabs)), items
	}
	open := 0
	for _, b := range d.Browsers {
		switch {
		case b.Err == "ALLOW":
			items = append(items, allowKey(b.App))
		case b.Running:
			open++
			n := len(tabsIn(d, b.App))
			items = append(items, Key{Face: face.Key{Kind: face.Tile, Icon: "app-window", Name: apps.ShortName(b.App), State: tabCount(n), Mark: face.MarkPage, Lane: face.Quiet},
				Tap: &Action{Kind: "view", View: "browser", ID: b.App, Label: "tabs in " + b.App}, Ident: "browser:" + b.App})
		}
	}
	// The title counts the tabs too: home's key said 51 TABS, and 2 OPEN alone read as a different number (cold
	// read, 2026-12-09).
	state := plural(open, "1 OPEN", itoa(open)+" OPEN")
	if s := state + " · " + tabCount(len(d.Tabs)); open > 0 && fitsHeading(s) {
		state = s
	}
	if open == 0 && len(d.Refused()) == 0 {
		state = "NONE OPEN"
	}
	return browserName(in), state, items
}

// browserTabsPage is one browser's tabs, the ones you were on lately first.
func browserTabsPage(in Input, app string) (string, string, []Key) {
	d := in.Apps.Browser
	var read apps.BrowserRead
	for _, b := range d.Browsers {
		if b.App == app {
			read = b
		}
	}
	var items []Key
	if read.Err == "ALLOW" {
		items = append(items, allowKey(app))
	}
	tabs := tabsIn(d, app)
	items = append(items, tabKeys(tabs)...)
	return apps.ShortName(app), tabsState(read.Running, read.Err == "ALLOW", len(tabs)), items
}

// tabsIn is the tabs of one browser.
func tabsIn(d apps.Tabs, app string) []apps.Tab {
	var out []apps.Tab
	for _, t := range d.Tabs {
		if t.App == app {
			out = append(out, t)
		}
	}
	return out
}

// tabKeys is a key for each tab, the ones you were on lately first; tabs not seen in front keep their order after them.
func tabKeys(tabs []apps.Tab) []Key {
	tabs = append([]apps.Tab(nil), tabs...)
	sort.SliceStable(tabs, func(i, j int) bool {
		a, b := tabs[i], tabs[j]
		if a.Seen.IsZero() != b.Seen.IsZero() {
			return !a.Seen.IsZero()
		}
		return a.Seen.After(b.Seen)
	})
	var out []Key
	for _, t := range tabs {
		out = append(out, browserTabKey(t))
	}
	return out
}

// tabsState is a tabs page's heading line: how many, and that the latest come first when that fits.
func tabsState(running, refused bool, n int) string {
	switch {
	case running:
		if s := tabCount(n) + " · RECENT FIRST"; fitsHeading(s) {
			return s
		}
		return tabCount(n)
	case !refused:
		return "NOT OPEN"
	}
	return ""
}

func tabCount(n int) string { return itoa(n) + " " + plural(n, "TAB", "TABS") }

// allowKey opens the setting that lets the deck read a browser macOS has not let it read yet.
func allowKey(app string) Key {
	return Key{Face: face.Key{Kind: face.Tile, Icon: "lock-key", Name: "LET THE DECK SEE " + apps.ShortName(app), State: "OPENS SETTINGS", Lane: face.Stall, Mark: face.MarkOut},
		Tap: &Action{Kind: "settings", Text: "automation", Label: "automation settings"}, Ident: "browser:allow:" + app}
}

func fitsHeading(s string) bool { return len([]rune(s)) <= 20 }

// browserTabKey brings one browser tab forward, in its own browser.
func browserTabKey(t apps.Tab) Key {
	name := tabName(t)
	f := face.Key{Kind: face.Tile, Name: name, State: siteLine(t.URL), Mark: face.MarkOut, Lane: face.Quiet}
	if t.Front {
		f.State = "IN FRONT"
	}
	return Key{Face: f, Tap: &Action{Kind: "tab", ID: t.Ref(), TabURL: t.URL, Label: "tab " + name}, Ident: "tab:" + t.App + "/" + t.ID}
}

// siteLine is a tab's site for its key's last line: the site's own name, else its host, with leading parts dropped
// while it does not fit (SEC.ACME.CO for broker.sec.acme.co), never past the name the host was registered under
// (ACME.CO, ACME.CO.UK), then that name without its ending (ACME), cut with "…" when even that is too long.
func siteLine(u string) string {
	fits := func(t string) bool { return render.Fits(t, 19) }
	s := apps.Site(u)
	if s == "" || fits(s) {
		return s
	}
	parts := strings.Split(s, ".")
	least := registered(parts)
	for len(parts) > least {
		parts = parts[1:]
		if t := strings.Join(parts, "."); fits(t) {
			return t
		}
	}
	if len(parts) > 1 && fits(parts[0]) {
		return parts[0]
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
	if in.Cfg != nil && in.Cfg.Console {
		return consoleSlackPage(in)
	}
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
	if in.Cfg != nil && in.Cfg.Console {
		return consoleAWSPage(in)
	}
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
		items = append(items, linkKey(l, "aws:link:"))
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
	return c.Multiple() || c.App == "zoom" || (c.App != "" && c.Joined) ||
		((c.App == "meet" || c.App == "teams") && c.Err != "")
}

// meetTabFor is how long after a tab came to a Meet meeting's address the call row offers it while the extension
// does not report it: most meetings end within the hour, and a tab left open after its call gives the row back.
const meetTabFor = time.Hour

// meetTabKey is the key in the call's place on home while a Meet meeting is open in the browser and the deckd calls
// extension does not report it, so the deck can neither read nor work its controls. Its face says why there is no
// mute key and its tap brings the tab forward, to mute there. Without it, 3 of 4 calls in a week showed nothing at
// all (audit 2026-12-08). Its "call:" ident keeps the deck awake through quiet listening, as a call's keys do.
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
		Tap: &Action{Kind: "tab", ID: best.Ref(), TabURL: best.URL, Label: "go to the Meet tab"}, Ident: "call:meettab"}, true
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

// callKeys are the call's controls for a home grid without MIC, which gives the call a whole row: mic, camera,
// hand, leave (a hold), and the call itself. When the deck cannot read the call it says what to turn on in their place.
//
// A control keeps one ident whichever state it shows (call:mic for MIC ON and MUTED), so the word its press ends with
// shows on the face it turns into, and a second tap waits for the first instead of flipping the state back (note
// 58). Each tap names the state it is for (Want), so a tap that lands after the state changed under it, say the host
// muted him, presses nothing.
func callKeys(in Input) []Key {
	c := in.Apps.Call
	hand, leave := handKey(c), leaveKey(c)
	if c.Mic == "" && c.Cam == "" {
		// Neither mic nor camera read: what the row can still do keeps its place (it hid a LEAVE it had read).
		return []Key{callAllowKey(in), blank(), hand, leave, callFrontKey(in)}
	}
	return []Key{callMicKey(in), callCamKey(in), hand, leave, callFrontKey(in)}
}

// callApp is the call's app as its keys name it.
func callApp(c apps.Call) string {
	return map[string]string{"zoom": "ZOOM", "meet": "MEET", "teams": "TEAMS"}[c.App]
}

// callAge is how long the call has run, for a key's last line: 12M; "" before the deck knows.
func callAge(in Input) string {
	if c := in.Apps.Call; !c.Since.IsZero() {
		return strings.ToUpper(Age(in.Now.Sub(c.Since)))
	}
	return ""
}

// callFrontKey brings the call forward: GO TO ZOOM, with how long it has run.
func callFrontKey(in Input) Key {
	state := "IN CALL"
	if a := callAge(in); a != "" {
		state += " " + a
	}
	return Key{Face: face.Key{Kind: face.Tile, Icon: "video-camera", Name: "GO TO " + callApp(in.Apps.Call), State: state, Mark: face.MarkOut, Lane: face.Work},
		Tap: &Action{Kind: "callfront", Label: "go to the call"}, Ident: "call:front"}
}

// callAllowKey says what keeps the deck from reading the call, when it reads neither its mic nor its camera, and a
// press opens the setting to turn on where there is one.
func callAllowKey(in Input) Key {
	c := in.Apps.Call
	app := callApp(c)
	switch c.Err {
	case "ASKING":
		return flatKey("lock-key", "ANSWER THE MAC", "TO READ "+app, face.Stall, "call:asking") // its question about System Events
	case "ACCESSIBILITY":
		what := "ZOOM" // Zoom's menus, or the page of a call in Safari: both through Accessibility
		if c.Browser != "" {
			what = strings.ToUpper(c.Browser)
		}
		return Key{Face: face.Key{Kind: face.Tile, Icon: "lock-key", Name: "LET THE DECK WORK " + what, State: "ADD STREAM DECK", Lane: face.Stall, Mark: face.MarkOut},
			Tap: &Action{Kind: "settings", Text: "accessibility", Label: "accessibility settings"}, Ident: "call:allow"}
	case "ALLOW":
		return Key{Face: face.Key{Kind: face.Tile, Icon: "lock-key", Name: "LET THE DECK WORK " + app, State: "OPENS SETTINGS", Lane: face.Stall, Mark: face.MarkOut},
			Tap: &Action{Kind: "settings", Text: "automation", Label: "automation settings"}, Ident: "call:allow"}
	}
	return flatKey("video-camera", "IN A CALL", "CAN'T READ IT", face.Quiet, "call:unknown")
}

// callMicKey is the call's mic as read: MIC ON or MUTED. Under a call mic that is on, a Mac microphone at zero means
// the call hears nothing, so the key unmutes the Mac (MAC MIC MUTED). CAN'T TELL when the call shows no mic state.
func callMicKey(in Input) Key {
	c := in.Apps.Call
	switch {
	case c.Mic == "off":
		return Key{Face: face.Key{Kind: face.Tile, Icon: "microphone-slash", Name: "MUTED", State: "TAP TO UNMUTE", Lane: face.Quiet},
			Tap: &Action{Kind: "call", Text: "mic", Want: "on", Label: "unmute"}, Ident: "call:mic"}
	case macMuted(in):
		return Key{Face: face.Key{Kind: face.Tile, Icon: "microphone-slash", Name: "MAC MIC MUTED", State: "TAP TO UNMUTE", Lane: face.Turn},
			Tap: &Action{Kind: "macMic", Text: "on", Label: "unmute the Mac's microphone"}, Ident: "call:mic:macmuted"}
	case c.Mic == "":
		// The call showed no mic state (its button changed): see cantTell.
		return cantTell("MIC", "call:mic:unknown", callApp(c))
	}
	return Key{Face: face.Key{Kind: face.Tile, Icon: "microphone", Name: "MIC ON", State: "TAP TO MUTE", Lane: face.Work},
		Tap: &Action{Kind: "call", Text: "mic", Want: "off", Label: "mute"}, Ident: "call:mic"}
}

// callCamKey is the call's camera as read; CAN'T TELL when the call shows no camera state (guessing ON made a tap over
// a camera that was off turn it on).
func callCamKey(in Input) Key {
	c := in.Apps.Call
	switch c.Cam {
	case "off":
		return Key{Face: face.Key{Kind: face.Tile, Icon: "video-camera-slash", Name: "CAMERA OFF", State: "TAP TO START", Lane: face.Quiet},
			Tap: &Action{Kind: "call", Text: "cam", Want: "on", Label: "camera on"}, Ident: "call:cam"}
	case "":
		return cantTell("CAMERA", "call:cam:unknown", callApp(c))
	}
	return Key{Face: face.Key{Kind: face.Tile, Icon: "video-camera", Name: "CAMERA ON", State: "TAP TO STOP", Lane: face.Work},
		Tap: &Action{Kind: "call", Text: "cam", Want: "off", Label: "camera off"}, Ident: "call:cam"}
}

// micKey is home's MIC (tile "mic"). In a call whose mic the deck reads, it is the call's own mute, so the
// app shows it too. Otherwise it is the Mac's microphone, which mutes you in any app, even a call the deck cannot
// read (a Slack huddle, a Meet tab without the extension). Both states of each keep one ident.
func micKey(in Input) Key {
	if in.Cfg != nil && in.Cfg.Console {
		return consoleMicKey(in)
	}
	if callOn(in) && in.Apps.Call.Mic != "" {
		return callMicKey(in)
	}
	if k, ok := macMicKey(in); ok {
		k.Ident = "mic:mac"
		return k
	}
	return flatKey("microphone", "MIC", "NOT FOUND", face.Quiet, "mic:none") // no input device, or its level would not read
}

// cameraKey is home's CAMERA (tile "camera"): the call's camera, as read. With no call there is nothing for
// it to do (macOS has no camera switch outside an app), so it says so on black, as a label.
func cameraKey(in Input) Key {
	if in.Cfg != nil && in.Cfg.Console {
		return consoleCameraKey(in)
	}
	c := in.Apps.Call
	switch {
	case callOn(in) && c.Mic == "" && c.Cam == "":
		return callAllowKey(in) // what keeps the deck from the call: MIC has fallen back to the Mac's microphone
	case callOn(in):
		return callCamKey(in)
	}
	if k, ok := meetTabKey(in); ok && k.Tap != nil {
		// A Meet meeting the extension does not report: the deck cannot tell its camera, which is in the tab (see
		// cantTell), so a tap brings the tab forward, as GO TO MEET does. A label here read as an error to press past.
		tap := *k.Tap
		return Key{Face: face.Key{Kind: face.Tile, Icon: "question", Name: "CAMERA: CAN'T TELL", State: "TAP TO SEE MEET", Lane: face.Quiet},
			Tap: &tap, Ident: "camera:meettab"}
	}
	return flatKey("video-camera-slash", "CAMERA", "NO CALL", face.Quiet, "camera:none")
}

// shareKey shares the screen or stops it. Zoom's Meeting menu is read for it; starting opens Zoom's picker of what to
// show, on the Mac.
func shareKey(in Input) Key {
	c := in.Apps.Call
	switch {
	case c.Share == "on":
		return Key{Face: face.Key{Kind: face.Tile, Icon: "monitor-arrow-up", Name: "SHARING", State: "TAP TO STOP", Lane: face.Work},
			Tap: &Action{Kind: "call", Text: "share", Want: "off", Label: "stop sharing"}, Ident: "call:share"}
	case c.Share == "off":
		return Key{Face: face.Key{Kind: face.Tile, Icon: "monitor-arrow-up", Name: "SHARE SCREEN", State: "PICK WHAT TO SHOW", Lane: face.Quiet, Mark: face.MarkOut},
			Tap: &Action{Kind: "call", Text: "share", Want: "on", Label: "share the screen"}, Ident: "call:share"}
	case c.App == "zoom":
		// Zoom's menu showed no sharing item by a name the deck knows (Zoom renames them; the log keeps the names).
		return cantTell("SHARE", "call:share:unknown", callApp(c))
	}
	// Meet and Teams: the extension does not share, and GO TO MEET on the same page brings the call forward to share
	// there. A SHARE key that only did that was read as sharing, twice, so there is none.
	return blank()
}

// callPageKey is the call on home, in the call's place (callSpot) while home has MIC: how long it has run, or that
// the screen is shared, and a press opens the call's page.
func callPageKey(in Input) Key {
	if in.Cfg != nil && in.Cfg.Console {
		return consoleMeetingKey(in)
	}
	return Key{Face: face.Key{Kind: face.Tile, Icon: "users", Name: callApp(in.Apps.Call) + " CALL", State: callPageState(in), Lane: face.Work, Mark: face.MarkPage},
		Tap: &Action{Kind: "view", View: "call", Label: "the call"}, Ident: "call:page"}
}

// callPageState is the call key's and page's last line: IN CALL 12M, or SHARING · 14M while the screen is shared.
// With Granola on the Mac it says whether the call is recorded instead: RECORDING 12M or NOT RECORDING 12M.
func callPageState(in Input) string {
	state := "IN CALL"
	if w := granolaWord(in); w != "" {
		state = w
	}
	if in.Apps.Call.Share == "on" {
		state = "SHARING"
		if a := callAge(in); a != "" {
			return state + " · " + a
		}
		return state
	}
	if a := callAge(in); a != "" {
		state += " " + a
	}
	return state
}

// callPage is the call's controls: mic, camera and sharing the screen first, then recording in Granola (with Granola
// on the Mac), the hand, leaving (a hold) and the call itself. MORE keeps its corner, as on home.
func callPage(in Input) [N]Key {
	more := moreKey(in)
	if !callOn(in) {
		return listPage(in, "CALL", "ENDED", nil, &more)
	}
	c := in.Apps.Call
	var items []Key
	granola, _ := granolaKey(in) // blank without Granola, so left out
	for _, k := range []Key{micKey(in), cameraKey(in), shareKey(in), granola, handKey(c), leaveKey(c), callFrontKey(in)} {
		if k.Tap != nil || k.Face.Name != "" { // a hand or leave the call does not show is left out
			items = append(items, k)
		}
	}
	return listPage(in, callApp(c)+" CALL", callPageState(in), items, &more)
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
