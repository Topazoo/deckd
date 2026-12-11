package layout

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/render"
)

// awsConfig writes an AWS CLI config with two roles on one sign-in, and points the deck at it.
func awsConfig(t *testing.T) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config")
	body := `[sso-session work]
sso_start_url = https://example.awsapps.com/start
[profile dev-admin]
sso_session = work
sso_account_id = 111111111111
sso_role_name = FullAccess
[profile prod-write]
sso_session = work
sso_account_id = 222222222222
sso_role_name = Ops_Read_Write_Prod
`
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AWS_CONFIG_FILE", p)
}

// With several roles, the AWS key opens a page with a key per role: the account's name and the role's words, the
// console in that role on a press; a role AWS refuses now is grey and says so.
func TestAWSPageHasAKeyPerRole(t *testing.T) {
	awsConfig(t)
	cfg := testCfg(t, config.Config{SSOSession: "work", AWSPortal: "https://example.awsapps.com/start",
		AWS: config.AWS{Accounts: map[string]string{"111111111111": "Dev", "222222222222": "Prod"}, RoleDrop: []string{"PROD"},
			Links: []config.Link{{Name: "PROD ACCESS REQUEST", URL: "https://forms.example.com/prod"}}}})
	x := inp(t, snapOf(), NewMemory())
	x.Cfg = cfg
	if k := Layout(x)[5]; k.Tap == nil || k.Tap.Kind != "view" || k.Tap.View != "aws" || k.Face.Mark != face.MarkPage {
		t.Fatalf("signed in, the AWS key opens the roles: %+v %+v", k.Face, k.Tap)
	}
	x.Apps.AWS.Roles = []apps.Role{{Profile: "prod-write", Err: "NO ACCESS"}, {Profile: "dev-admin", OK: true}}
	x.View = View{Name: "aws"}
	k := Layout(x)
	if k[2].Face.Name != "AWS PORTAL" || k[3].Face.Name != "PROD ACCESS REQUEST" || k[3].Tap.URL != "https://forms.example.com/prod" {
		t.Fatalf("portal, then the configured links: %+v / %+v", k[2].Face, k[3].Face)
	}
	dev, prod := k[4], k[5]
	if dev.Face.Name != "DEV" || dev.Face.State != "FULL ACCESS" || dev.Face.Dim || dev.Tap == nil ||
		dev.Tap.URL != "https://example.awsapps.com/start/#/console?account_id=111111111111&role_name=FullAccess" {
		t.Fatalf("a role: account name, role words, the console in that role: %+v %+v", dev.Face, dev.Tap)
	}
	if strings.Join(prod.Face.Lines, "/") != "PROD/OPS READ-WRITE" || !prod.Face.Dim || prod.Face.State != "NO ACCESS NOW" {
		t.Fatalf("a role AWS refuses now is grey, says so, and still names its account and role: %+v", prod.Face)
	}
	x.Snap.SSO = t0.Add(-time.Minute)
	if k := Layout(x)[2]; k.Face.Name != "SIGN IN TO AWS" || k.Tap == nil || k.Tap.Kind != "sso" {
		t.Fatalf("signed out: signing in comes first on the page: %+v", k.Face)
	}
}

func TestRoleWords(t *testing.T) {
	for in, want := range map[string]string{
		"FullAccess": "FULL ACCESS", "Ops_Read_Write_Prod": "OPS READ-WRITE", "AdministratorAccess": "ADMINISTRATOR ACCESS",
		"Ops_Read_General": "OPS READ GENERAL", "developer-role": "DEVELOPER ROLE",
	} {
		if got := roleWords(in, []string{"prod"}); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}

// Slack's Dock badge is a number for mentions and direct messages (they ask you something: amber) and a dot for
// other new posts (grey); its page opens Slack, then each configured channel.
func TestSlackKeyAndChannels(t *testing.T) {
	cfg := testCfg(t, config.Config{Slack: config.Slack{Team: "T0ABC1234", Channels: []config.SlackChannel{{Name: "team-core", ID: "C0ABC1234"}}}})
	x := inp(t, snapOf(), NewMemory())
	x.Cfg = cfg
	x.Apps.Slack = apps.Slack{Running: true, Badge: "3"}
	if k := Layout(x)[10]; k.Face.Name != "SLACK" || k.Face.State != "3 FOR YOU" || k.Face.Lane != face.Turn || k.Tap.View != "slack" {
		t.Fatalf("mentions: %+v", k.Face)
	}
	x.Apps.Slack.Badge = "•"
	if k := Layout(x)[10]; k.Face.State != "NEW POSTS" || k.Face.Lane != face.Quiet {
		t.Fatalf("other posts: %+v", k.Face)
	}
	x.View = View{Name: "slack"}
	k := Layout(x)
	if k[2].Tap == nil || k[2].Tap.Kind != "slack" || k[2].Tap.ID != "" || k[3].Face.Name != "TEAM CORE" || k[3].Tap.ID != "C0ABC1234" {
		t.Fatalf("open Slack, then the channel: %+v %+v", k[2], k[3])
	}
}

// The browser page lists Dia's tabs, the ones you were on lately first, each named in a few words.
func TestBrowserPageListsRecentTabsFirst(t *testing.T) {
	cfg := testCfg(t, config.Config{Browser: "Dia"})
	x := inp(t, snapOf(), NewMemory())
	x.Cfg = cfg
	x.Apps.Browser = apps.Tabs{Browsers: []apps.BrowserRead{{App: "Dia", Running: true}}, Tabs: []apps.Tab{
		{App: "Dia", Window: "1", ID: "10", Title: "Inbox - Mail", URL: "https://mail.example.com/"},
		{App: "Dia", Window: "1", ID: "11", Title: "feat: add the export by someone · Pull Request #12 · ledgerly/api", URL: "https://github.com/ledgerly/api/pull/12", Seen: t0.Add(-time.Minute)},
		{App: "Dia", Window: "2", ID: "12", Title: "Meet - abc-defg-hij", URL: "https://meet.google.com/abc-defg-hij", Seen: t0, Front: true},
	}}
	if k := Layout(x)[11]; k.Face.Name != "DIA" || k.Face.State != "3 TABS" || k.Tap.View != "browser" {
		t.Fatalf("home key: %+v", k.Face)
	}
	x.View = View{Name: "browser"}
	k := Layout(x)
	var tabs []Key
	for _, key := range k[2:] {
		if key.Tap != nil && key.Tap.Kind == "tab" {
			tabs = append(tabs, key)
		}
	}
	if len(tabs) != 3 || tabs[0].Face.Name != "MEET CALL" || tabs[0].Face.State != "IN FRONT" || tabs[0].Tap.ID != "Dia/2/12" ||
		tabs[1].Face.Name != "API #12" || tabs[2].Face.Name != "INBOX" {
		t.Fatalf("tabs, latest first: %+v", tabs)
	}
	x.Apps.Browser = apps.Tabs{Browsers: []apps.BrowserRead{{App: "Dia", Running: true, Err: "ALLOW"}}}
	found := false
	all := Layout(x)
	for _, key := range all[2:] {
		found = found || (key.Tap != nil && key.Tap.Kind == "settings" && key.Tap.Text == "automation")
	}
	if !found {
		t.Fatal("refused: a key opens the Automation settings")
	}
}

// With Dia and Chrome listed, home has BROWSERS, counting all their tabs. Its page has a key for each open
// browser, in the order the settings name them, with its own count; a press opens that browser's tabs, the one you
// were on last first, each key in its own browser. A browser that is not open has no key. Until macOS lets the deck
// read Chrome, home says ALLOW ACCESS and Chrome's key is the one that opens the setting.
func TestEachBrowserHasItsOwnTabsPage(t *testing.T) {
	x := inp(t, snapOf(), NewMemory())
	x.Cfg = testCfg(t, config.Config{Browser: "Dia", Browsers: []string{"Dia", "Google Chrome"}})
	both := []apps.BrowserRead{{App: "Dia", Running: true}, {App: "Google Chrome", Running: true}}
	x.Apps.Browser = apps.Tabs{Browsers: both, Tabs: []apps.Tab{
		{App: "Dia", Window: "1", ID: "d1", Title: "Pull Request #10", URL: "https://github.com/acme/widgets/pull/10", Seen: t0.Add(-time.Minute)},
		{App: "Dia", Window: "1", ID: "d2", Title: "Q4 roadmap - Google Docs", URL: "https://docs.google.com/document/d/1", Seen: t0.Add(-20 * time.Minute)},
		{App: "Google Chrome", Window: "7", ID: "c1", Title: "Meet - abc-defg-hij", URL: "https://meet.google.com/abc-defg-hij", Seen: t0, Front: true},
		{App: "Google Chrome", Window: "7", ID: "c2", Title: "Inbox - Mail", URL: "https://mail.example.com/"},
		{App: "Google Chrome", Window: "7", ID: "c3", Title: "Status", URL: "https://status.example.com/"},
	}}
	if k := Layout(x)[11]; k.Face.Name != "BROWSERS" || k.Face.State != "5 TABS" || k.Tap.View != "browser" || k.Tap.ID != "" {
		t.Fatalf("home key: %+v %+v", k.Face, k.Tap)
	}
	x.View = View{Name: "browser"}
	page := Layout(x)
	if page[1].Face.Name != "BROWSERS" || page[1].Face.State != "2 OPEN · 5 TABS" {
		t.Fatalf("title: %+v", page[1].Face)
	}
	browsers := func(page [N]Key) []string {
		var got []string
		for _, k := range page[2:] {
			switch {
			case k.Tap != nil && k.Tap.Kind == "tab":
				t.Fatalf("a tab on the BROWSERS page: %+v", k.Face)
			case k.Tap != nil && k.Tap.Kind == "view" && k.Tap.View == "browser":
				got = append(got, k.Face.Name+" / "+k.Face.State+" / "+k.Tap.ID)
			case k.Tap != nil && k.Tap.Kind == "settings":
				got = append(got, k.Face.Name+" / "+k.Face.State)
			}
			if _, over := render.Draw(k.Face); len(over) > 0 {
				t.Errorf("%q draws with words left out: %+v", k.Face.Name, over)
			}
		}
		return got
	}
	if got := strings.Join(browsers(page), "\n"); got != "DIA / 2 TABS / Dia\nCHROME / 3 TABS / Google Chrome" {
		t.Fatalf("browser keys:\n%s", got)
	}

	tabsOf := func(app string) (Key, []string) {
		x.View = View{Name: "browser", ID: app}
		page := Layout(x)
		var got []string
		for _, k := range page[2:] {
			if k.Tap != nil && k.Tap.Kind == "tab" {
				got = append(got, k.Face.Name+" / "+k.Face.State+" / "+k.Tap.ID)
			}
			if _, over := render.Draw(k.Face); len(over) > 0 {
				t.Errorf("%q draws with words left out: %+v", k.Face.Name, over)
			}
		}
		return page[1], got
	}
	title, got := tabsOf("Dia")
	if title.Face.Name != "DIA" || title.Face.State != "2 TABS" ||
		strings.Join(got, "\n") != "WIDGETS #10 / GITHUB / Dia/1/d1\nQ4 ROADMAP / GOOGLE DOCS / Dia/1/d2" {
		t.Fatalf("Dia's page: %+v\n%s", title.Face, strings.Join(got, "\n"))
	}
	title, got = tabsOf("Google Chrome")
	if title.Face.Name != "CHROME" || title.Face.State != "3 TABS" || len(got) != 3 ||
		got[0] != "MEET CALL / IN FRONT / Google Chrome/7/c1" || !strings.HasPrefix(got[1], "INBOX / ") {
		t.Fatalf("Chrome's page: %+v\n%s", title.Face, strings.Join(got, "\n"))
	}

	x.Apps.Browser = apps.Tabs{Browsers: []apps.BrowserRead{both[0], {App: "Google Chrome"}}, Tabs: x.Apps.Browser.Tabs[:2]}
	x.View = View{Name: "browser"}
	if page := Layout(x); page[1].Face.State != "1 OPEN · 2 TABS" || strings.Join(browsers(page), "\n") != "DIA / 2 TABS / Dia" {
		t.Fatalf("Chrome closed: %+v %v", page[1].Face, browsers(page))
	}

	x.Apps.Browser = apps.Tabs{Browsers: []apps.BrowserRead{both[0], {App: "Google Chrome", Err: "ALLOW"}}, Tabs: x.Apps.Browser.Tabs[:2]}
	x.View = View{}
	if k := Layout(x)[11]; k.Face.State != "ALLOW ACCESS" {
		t.Fatalf("home while Chrome is not allowed: %+v", k.Face)
	}
	x.View = View{Name: "browser"}
	if got := strings.Join(browsers(Layout(x)), "\n"); got != "DIA / 2 TABS / Dia\nLET THE DECK SEE CHROME / OPENS SETTINGS" {
		t.Fatalf("Chrome not allowed:\n%s", got)
	}
	if _, got := tabsOf("Google Chrome"); len(got) != 0 {
		t.Fatalf("Chrome's page while not allowed: %v", got)
	}
}

// A tab's key shows all of its words: a long host shows its last parts that fit, then the name it was registered
// under, then that name without its ending; a PR tab with a long repo drops the repo's last words; a tab named only
// by its address shows the address without its last part, cut with "…" when even that is too long; an emoji in a
// title is taken out. Each of these lost words or characters on the deck (log, 2026-12-09).
func TestTabKeysShowAllTheirWords(t *testing.T) {
	tabs := []apps.Tab{
		{ID: "1", Title: "Broker console", URL: "https://broker.sec.acmepayments.co/queues"},
		{ID: "2", Title: "Sign in", URL: "https://auth.platform.acmepayments.co/login"},
		{ID: "3", Title: "Reports", URL: "https://insights.reporting.quarterlyledger.co.uk/r/1"},
		{ID: "4", Title: "feat: add totals · Pull Request #32 · acme/quarterly-ledger-reconciliation-engine",
			URL: "https://github.com/acme/quarterly-ledger-reconciliation-engine/pull/32"},
		{ID: "5", Title: "birdwatchingguides.com", URL: "https://www.birdwatchingguides.com/"},
		{ID: "6", Title: "quarterlyledgerreviewandreconciliation.com", URL: "https://www.quarterlyledgerreviewandreconciliation.com/"},
		{ID: "7", Title: "Inbox - Mail", URL: "https://mail.example.com/"},
		{ID: "8", Title: "\U0001F4AC Team notes - Wiki", URL: "https://wiki.example.com/notes"},
	}
	for _, tab := range tabs {
		k := browserTabKey(tab)
		host := strings.ToUpper(strings.TrimPrefix(strings.Split(strings.TrimPrefix(tab.URL, "https://"), "/")[0], "www."))
		if _, over := render.Draw(k.Face); len(over) > 0 {
			t.Errorf("%s: the key draws with words left out: %+v (name %q, site %q)", tab.URL, over, k.Face.Name, k.Face.State)
		}
		if k.Face.Name == "" || k.Face.Name == "NEW TAB" {
			t.Errorf("%s: named %q", tab.URL, k.Face.Name)
		}
		if host != "GITHUB.COM" && (k.Face.State == "" || !strings.Contains(host, strings.TrimSuffix(k.Face.State, "…"))) {
			t.Errorf("%s: site %q is not part of %s", tab.URL, k.Face.State, host)
		}
	}
	want := map[string][2]string{ // name, site
		"1": {"BROKER CONSOLE", "SEC.ACMEPAYMENTS.CO"},
		"2": {"SIGN IN", ""},
		"3": {"REPORTS", "QUARTERLYLEDGER"},
		"5": {"", "BIRDWATCHINGGUIDES"},
		"7": {"INBOX", "MAIL.EXAMPLE.COM"},
		"8": {"TEAM NOTES", "WIKI.EXAMPLE.COM"},
	}
	for _, tab := range tabs {
		w, ok := want[tab.ID]
		if !ok {
			continue
		}
		if k := browserTabKey(tab); (w[0] != "" && k.Face.Name != w[0]) || (w[1] != "" && k.Face.State != w[1]) {
			t.Errorf("%s: %q / %q, want %q / %q", tab.URL, k.Face.Name, k.Face.State, w[0], w[1])
		}
	}
	if k := browserTabKey(tabs[3]); !strings.HasPrefix(k.Face.Name, "QUARTERLY") || !strings.HasSuffix(k.Face.Name, " #32") || k.Face.State != "GITHUB" {
		t.Errorf("a PR tab keeps its repo's first words and its number: %q / %q", k.Face.Name, k.Face.State)
	}
	if k := browserTabKey(tabs[5]); !strings.HasSuffix(k.Face.Name, "…") || !strings.HasPrefix(k.Face.Name, "QUARTERLY") {
		t.Errorf("an address too long for the key is cut, not lost: %q", k.Face.Name)
	}
}

// gridWithoutMic is a home grid with no MIC or CAMERA, as the default once was, so a call takes the bottom row.
var gridWithoutMic = [][]string{
	{"chats", "chats", "chats", "allchats", "newchat"},
	{"aws", "commands", "plans", "prs", "usage"},
	{"slack", "browser", "docs", "sites", "more"},
}

// In a grid without MIC, the call row is the call: mic and camera as they are, the hand, leaving on a hold, and the
// call itself, so muting stays one press away. MORE keeps its place in the row (the call's page takes the hand and
// the call's places), and MORE lists the keys the call covers first.
func TestACallTakesTheBottomRowWithoutMicOnHome(t *testing.T) {
	x := inp(t, snapOf(), NewMemory())
	noMore := [][]string{gridWithoutMic[0], {"aws", "commands", "plans", "prs", "more"}, {"slack", "browser", "docs", "sites", "usage"}}
	x.Cfg = testCfg(t, config.Config{Grid: noMore})
	x.Apps.Call = apps.Call{App: "zoom", Mic: "on", Cam: "off", Hand: "down", Leave: true, Since: t0.Add(-5 * time.Minute)}
	k := Layout(x)
	mic, cam, hand, leave, front := k[10], k[11], k[12], k[13], k[14]
	if mic.Face.Name != "MIC ON" || mic.Tap == nil || mic.Tap.Kind != "call" || mic.Tap.Text != "mic" {
		t.Fatalf("mic: %+v %+v", mic.Face, mic.Tap)
	}
	if cam.Face.Name != "CAMERA OFF" || cam.Tap.Text != "cam" || hand.Face.Name != "RAISE HAND" || hand.Tap.Text != "hand" {
		t.Fatalf("camera and hand: %+v %+v", cam.Face, hand.Face)
	}
	if leave.Hold == nil || leave.Hold.Kind != "leave" || leave.HoldMs != int(DoHold.Milliseconds()) || leave.Tap == nil || leave.Tap.Kind != "say" {
		t.Fatalf("leaving takes a hold: %+v", leave)
	}
	if front.Face.Name != "GO TO ZOOM" || front.Tap.Kind != "callfront" || !strings.HasPrefix(front.Face.State, "IN CALL") {
		t.Fatalf("the call: %+v", front.Face)
	}

	x.Cfg = testCfg(t, config.Config{Grid: gridWithoutMic}) // MORE at the row's end
	k = Layout(x)
	if k[10].Ident != "call:mic" || k[11].Face.Name != "CAMERA OFF" || k[12].Hold == nil || k[12].Hold.Kind != "leave" {
		t.Fatalf("mic, camera and leave: %s / %+v / %+v", k[10].Ident, k[11].Face, k[12].Hold)
	}
	if k[13].Ident != "call:page" || k[13].Tap == nil || k[13].Tap.View != "call" || k[14].Ident != "more" {
		t.Fatalf("the call's page, and MORE in its place: %s %+v / %s", k[13].Ident, k[13].Tap, k[14].Ident)
	}
	x.View = View{Name: "call"}
	if keyWith(Layout(x), "call:hand") == nil || keyWith(Layout(x), "call:front") == nil {
		t.Fatalf("the hand and GO TO ZOOM are on the call's page")
	}
	x.View = View{Name: "more"}
	// DOCS and SITES draw nothing here (no docs or sites seen yet), so MORE has nothing of theirs to list.
	if p := Layout(x); p[2].Ident != "slack" || p[3].Ident != "browser" || !strings.HasPrefix(p[4].Ident, "more:awake") {
		t.Fatalf("MORE lists what the call covers first: %s %s %s", p[2].Ident, p[3].Ident, p[4].Ident)
	}
	x.View = View{}

	x.Apps.Call = apps.Call{App: "meet", URL: "https://meet.google.com/abc-defg-hij"} // a Meet tab in its waiting room
	if k := Layout(x)[10]; k.Tap != nil && k.Tap.Kind == "call" {
		t.Fatalf("not in the call yet: the row stays: %+v", k.Face)
	}
	x.Apps.Call = apps.Call{App: "zoom", Err: "ACCESSIBILITY"}
	if k := Layout(x); k[10].Tap == nil || k[10].Tap.Kind != "settings" || k[10].Tap.Text != "accessibility" || k[13].Ident != "call:page" || k[14].Ident != "more" {
		t.Fatalf("unreadable: what to turn on, the call, and MORE: %+v / %+v / %s", k[10].Face, k[13].Face, k[14].Ident)
	}
	x.Cfg = testCfg(t, config.Config{Grid: gridWithoutMic, CallRow: -1})
	x.Apps.Call = apps.Call{App: "zoom", Mic: "on", Cam: "on", Leave: true}
	if k := Layout(x)[10]; k.Tap != nil && k.Tap.Kind == "call" {
		t.Fatalf("callRow -1: never: %+v", k.Face)
	}
}

// The AWS page's sign-in key follows home's AWS key: when the sign-in ended and AWS could not be asked (offline,
// say), it says CAN'T CHECK, not EXPIRED in red, since the sign-in may be fine. A tap still signs in.
func TestAWSPageWhenItCannotCheck(t *testing.T) {
	s := snapOf()
	s.SSO, s.SSOUnsure = t0.Add(-time.Hour), true
	x := inp(t, s, NewMemory())
	x.Cfg = testCfg(t, config.Config{SSOSession: "work"})
	x.View = View{Name: "aws"}
	for _, k := range Layout(x) {
		if k.Tap != nil && k.Tap.Kind == "sso" {
			if k.Face.State != "CAN'T CHECK" || k.Face.Lane == face.Stall {
				t.Fatalf("unsure sign-in on the AWS page drawn as %q / %q, lane %v", k.Face.Name, k.Face.State, k.Face.Lane)
			}
			return
		}
	}
	t.Fatal("no sign-in key on the AWS page")
}
