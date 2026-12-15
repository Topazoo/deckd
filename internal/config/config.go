// Package config reads the deck's settings: everything that belongs to one person (GitHub login, review bot, browser,
// launchers, AWS SSO session) lives here, outside the code, so the code holds no one's details.
//
// The file is JSON at ~/.config/deckd/config.json. Every field may be left out; Load fills the defaults and
// Check reports fields that cannot work.
package config

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
)

// Config is the whole settings file.
type Config struct {
	// Easel enables the drawing service independently of the optional dashboard.
	Easel bool `json:"easel,omitempty"`
	// ConsoleTimer selects an optional extension tile for the Tools timer.
	ConsoleTimer string `json:"consoleTimer,omitempty"`
	// Console selects the live dashboard only for a desk which asked for it.
	Console      bool  `json:"console,omitempty"`
	ConsoleStill bool  `json:"consoleStill,omitempty"`
	CodexRecent  *bool `json:"codexRecent,omitempty"`
	CodexUsage   *bool `json:"codexUsage,omitempty"`
	// GitHubLogin is whose PRs the deck may merge. Empty: read from `gh api user` at start, and each minute after
	// until gh answers.
	GitHubLogin string `json:"githubLogin,omitempty"`
	// TrustedAuthors are other PR authors whose PRs the deck may merge (bots you merge for). Empty by default.
	TrustedAuthors []string `json:"trustedAuthors,omitempty"`
	// ReviewBot is a bot whose verdict since the last push must be "approved" before a merge. Empty: none.
	ReviewBot string `json:"reviewBot,omitempty"`
	// Browser is the app web links open in, such as "Dia" or "Safari". Empty: the system default.
	Browser string `json:"browser,omitempty"`
	// Browsers are the browsers whose tabs the deck lists, together on one page, such as ["Dia", "Google Chrome"].
	// Empty: the one Browser names. Links still open in Browser.
	Browsers []string `json:"browsers,omitempty"`
	// BrowserSkip are URL patterns that open with the system default even when Browser is set (Slack links, which
	// the Slack app handles).
	BrowserSkip []string `json:"browserSkip,omitempty"`
	// SSOSession is the AWS SSO session `aws sso login --sso-session` starts. Empty: the only one in ~/.aws/config.
	SSOSession string `json:"ssoSession,omitempty"`
	// Launchers are what START can begin from a copied link: a new Terminal window in Dir running Claude Code with
	// Prompt, where {link} is the link.
	Launchers []Launcher `json:"launchers,omitempty"`
	// RepoDrop are words dropped from repo names on keys ("service" in service-billing-api); RepoShort shortens words.
	RepoDrop  []string          `json:"repoDrop,omitempty"`
	RepoShort map[string]string `json:"repoShort,omitempty"`
	// JiraKeys are your ticket projects: "SHIP" finds SHIP-1234 in a chat, and a chat with no better name is named
	// by its ticket. Empty: tickets are not looked for.
	JiraKeys []string `json:"jiraKeys,omitempty"`
	// LabelDrop are words left out of the names the deck gives chats when there are others, such as your company's.
	LabelDrop []string `json:"labelDrop,omitempty"`
	// Apps are the apps a key may bring forward by name: each gets a key on MORE, and "app:<name>" puts one on home or
	// a page (an app named that way is added here). 1Password is always one: a chat's key brings it forward while a
	// commit waits to be signed.
	Apps []string `json:"apps,omitempty"`
	// Pages are pages of keys you make here, each opened by a "page:<name>" key: its title, the icon on that key and
	// its bottom line, and its keys by the names the grid takes ("link:wiki", "script:deploy", "app:Spotify", deckd's
	// own). Laid out with layouts["page:<name>"], else in order, with NEXT when they do not fit.
	Pages map[string]Page `json:"pages,omitempty"`
	// Grid is the home screen as rows of tile names (deckd doctor lists the tiles). Empty: the default MK.2 grid.
	Grid [][]string `json:"grid,omitempty"`
	// Layouts lay screens out, each as rows of names: "home" as Grid does (one of the two), and an extension's page as
	// "<extension>:<page>", whose names are "back", "title", the page's own keys by name, "blank" for a key left empty,
	// and "" for a spot the page's other keys fill in order. A screen laid out here is laid out so whatever the
	// extension's own code says.
	Layouts map[string][][]string `json:"layouts,omitempty"`
	// Place puts a key in the spot of one of deckd's on the home deckd lays out, with no grid of your own:
	// {"hello:hello": "plans"}; "blank" is the first empty spot. With a grid of your own, write the name in it
	// (customization review, E14).
	Place map[string]string `json:"place,omitempty"`
	// Scripts are keys made by your own commands: put "script:<name>" in the grid. See package scripts.
	Scripts map[string]Script `json:"scripts,omitempty"`
	// Extensions are programs in any language that add keys, pages and actions, which deckd runs for as long as it
	// runs and talks to over the extension protocol (docs/protocol.md): put "<name>:<tile>" in the grid.
	Extensions map[string]Extension `json:"extensions,omitempty"`
	// Gates turns on the hold-to-run gates: "merge" runs gh pr merge, "apply" comments "atlantis apply" on the PR
	// (only with the atlantis tool on), "run" types any other command a chat left you into that chat, which runs it,
	// and "deploy" approves a deployment a GitHub Actions run a chat linked to waits on, where GitHub says you may.
	// Empty: gate keys show their PR's status, and nothing runs from them or from COMMANDS.
	Gates []string `json:"gates,omitempty"`
	// Tools turns on the keys of tools not every developer uses (KnownTools): "atlantis" (PLANS TO APPLY, plan pages
	// and the apply gate), "aws", "slack", "browser", "docs" and "sites". A tool whose own settings are set is on
	// without being named here. Off, its keys are not on home or MORE, the deck does not check it (Atlantis's statuses
	// on a PR are still read, so a merge still waits for an unapplied plan), and an "atlantis apply" is a plain command.
	Tools []string `json:"tools,omitempty"`
	// AtlantisUser is the GitHub login Atlantis comments as when it runs with a user token (its --gh-user) rather
	// than as a GitHub App. Empty: only a GitHub App whose login names Atlantis counts as Atlantis. Setting it turns
	// the atlantis tool on.
	AtlantisUser string `json:"atlantisUser,omitempty"`

	// Docs are the pages on the DOCS page, most used first, in order with NEXT when they do not fit.
	Docs []Link `json:"docs,omitempty"`
	// Sites are pages pinned on the TEAM SITES page, after the ones your chats published or opened lately.
	Sites []Link `json:"sites,omitempty"`
	// Folders are where NEW CHAT starts a chat, most used first. Empty: the folders your recent chats ran in.
	Folders []Folder `json:"folders,omitempty"`
	// Links are named web pages a home key can open: put "link:<name>" in the grid.
	Links map[string]Link `json:"links,omitempty"`
	// AWSPortal is the AWS access portal the AWS key opens while you are signed in. Empty: the key only signs in.
	AWSPortal string `json:"awsPortal,omitempty"`
	// UsageURL is the page CLAUDE USE opens. Default: Claude's usage settings.
	UsageURL string `json:"usageUrl,omitempty"`
	// DocsTitle and SitesTitle are the words on the DOCS and SITES keys and atop their pages ("API DOCS").
	DocsTitle  string `json:"docsTitle,omitempty"`
	SitesTitle string `json:"sitesTitle,omitempty"`
	// MergeMethod is how a PR page's hold merges when no chat offered its own merge line: squash, merge or rebase.
	// Default: squash. A merge line a chat offered keeps its own method.
	MergeMethod string `json:"mergeMethod,omitempty"`
	// AwakeHours is how long KEEP AWAKE keeps the Mac awake, 1 to 24. Default: 8.
	AwakeHours int `json:"awakeHours,omitempty"`
	// FrameRate is how many frames a second a moving key is drawn at (a running action's circle, a gallery's GIF, a
	// gauge easing), MinFrameRate to MaxFrameRate (10 to 120). Default DefaultFrameRate (60): on an MK.2 a gallery's nine
	// keys and a circle looked smooth at 60, and a 5 x 2 equalizer at 120, where the app itself fell behind now and then
	// (11 to 22 frames in some 10 s, 2026-12-12). deckd drops a moving key's frame rather than queue it while the app is
	// behind; 10 keeps to Elgato's guideline for keys a plugin draws through its app.
	FrameRate int `json:"frameRate,omitempty"`
	// FrameTest puts FRAME RATE on MORE: five keys turning at 10, 20, 30, 60 and 120 frames a second, to see on your own
	// device which rate looks smooth before you choose frameRate.
	FrameTest bool `json:"frameTest,omitempty"`
	// AWS is the AWS page: which roles it lists and names for their accounts.
	AWS AWS `json:"aws,omitempty"`
	// Slack is the SLACK page: the workspace and the channels it opens.
	Slack Slack `json:"slack,omitempty"`
	// CallRow is the home row (1 to 3) a Zoom, Meet or Teams call takes while it is on: with MIC on home, one key,
	// which opens the call's page (the row's last blank key, else its last key other than MORE, MIC and CAMERA);
	// without, the row's keys other than MORE (mic, camera, hand, leave, and the call itself). What the call covers is
	// first on MORE meanwhile. 0: the bottom row; -1: never (with MIC on home, MORE then lists the call's page).
	CallRow int `json:"callRow,omitempty"`
	// AutoApprove approves a colleague's pull requests that a review bot approved, while you have it on. Off unless
	// set, and even then off until a hold on the deck turns it on.
	AutoApprove AutoApprove `json:"autoApprove,omitempty"`
	// Gallery is a page of pictures to step through, animated GIFs playing (MORE has its key). See gallery.go.
	Gallery Gallery `json:"gallery,omitempty"`
	// CalendarEmail is your address in the calendar feed, so meetings you declined stay off the deck. The feed's own
	// address is never here: it lives in the Keychain (see package calendar).
	CalendarEmail string `json:"calendarEmail,omitempty"`

	problems []string // found while loading: refused names and kinds
}

// Page is a page of keys from your settings (Pages).
type Page struct {
	Title string   `json:"title,omitempty"` // atop the page and on the key that opens it; default: its name
	Icon  string   `json:"icon,omitempty"`  // on the key that opens it; default: a folder
	State string   `json:"state,omitempty"` // that key's bottom line
	Keys  []string `json:"keys"`            // by the grid's names
	Stay  bool     `json:"stay,omitempty"`  // stays on show until a press leaves it, where a page goes home in a minute
}

// Link is a named web page, file or folder a key opens.
type Link struct {
	Name  string `json:"name"`            // the words on the key
	URL   string `json:"url,omitempty"`   // https only
	Path  string `json:"path,omitempty"`  // a file or a folder to open in place of url: a full path or ~/
	Icon  string `json:"icon,omitempty"`  // an icon name (deckd doctor lists them); empty for words alone
	Image string `json:"image,omitempty"` // a picture where the icon would go: a full path, ~/ or https
	State string `json:"state,omitempty"` // a small line under the words
}

// Folder is a place NEW CHAT starts a chat.
type Folder struct {
	Name string `json:"name"` // the words on the key; empty: the folder's name
	Dir  string `json:"dir"`  // ~ is your home
}

// webURL is a link the deck may open: https, no spaces, quotes or control characters.
var webURL = regexp.MustCompile(`^https://[A-Za-z0-9.-]+(?::\d+)?(?:/[A-Za-z0-9./_?=&%:+~#!,@;-]*)?$`)

// WebURL reports whether the deck may open u.
func WebURL(u string) bool { return len(u) <= 2000 && webURL.MatchString(u) }

// KnownTools are the tools whose keys are off until the settings turn them on (see Tools).
var KnownTools = []string{"atlantis", "aws", "slack", "browser", "docs", "sites"}

// EaselEnabled allows a custom grid to opt in without dashboard data sources.
func (c *Config) EaselEnabled() bool { return c != nil && (c.Easel || c.Console) }

// ToolOn reports whether a tool is on in settings.
func (c *Config) ToolOn(name string) bool {
	if c == nil {
		return false
	}
	if slices.Contains(c.Tools, name) {
		return true
	}
	switch name {
	case "atlantis":
		return c.AtlantisUser != ""
	case "aws":
		return c.SSOSession != "" || c.AWSPortal != "" || len(c.AWS.Roles) > 0
	case "slack":
		return c.Slack.Team != "" || len(c.Slack.Channels) > 0
	case "browser":
		return len(c.TabBrowsers()) > 0
	case "docs":
		return len(c.Docs) > 0
	case "sites":
		return len(c.Sites) > 0
	}
	return false
}

// GateOn reports whether a kind of gate ("merge", "apply") is turned on. An apply needs the atlantis tool as well.
func (c *Config) GateOn(kind string) bool {
	if c == nil || kind == "apply" && !c.ToolOn("atlantis") {
		return false
	}
	for _, g := range c.Gates {
		if g == kind {
			return true
		}
	}
	return false
}

var (
	appName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._-]{0,63}$`) // an app's name, never an option
	ssoName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
	login   = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$`)
	jiraKey = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,9}$`) // a ticket project, as SHIP in SHIP-1234
)

// Script is one script tile.
type Script struct {
	Command []string    `json:"command"`        // the program and its arguments, run without a shell; ~ is your home
	Every   string      `json:"every"`          // how often, such as "30s" or "5m"; default 1m, at least 5s
	Hold    *ScriptHold `json:"hold,omitempty"` // what a hold runs while the script says "armed": true
	// A script with a hold and no command is a key that runs the hold's command, always armed: its words and icon
	// come from here (customization review, S2).
	Title string `json:"title,omitempty"`
	Icon  string `json:"icon,omitempty"` // an icon name (deckd doctor lists them); default: a terminal
}

// HoldOnly says whether the script is only a key whose hold runs a command: it has no command of its own to run.
func (s Script) HoldOnly() bool { return len(s.Command) == 0 && s.Hold != nil }

// Extension is a program deckd runs for as long as it runs, an extension in any language.
type Extension struct {
	Command  []string        `json:"command"`            // the program and its arguments, run without a shell; ~ is your home
	Settings json.RawMessage `json:"settings,omitempty"` // a JSON object deckd hands it as it starts
}

// extensionName is a name an extension may have: it is the prefix of its tiles in the grid.
var extensionName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// ScriptHold is the command a script tile's hold runs. It lives only here, never in a script's output.
type ScriptHold struct {
	Run   []string `json:"run"`
	Label string   `json:"label"`
	Ms    int      `json:"ms"` // how long to hold, in milliseconds; at least one second, which is also the default
}

// Interval is Every as a duration.
func (s Script) Interval() time.Duration {
	d, err := time.ParseDuration(s.Every)
	if err != nil || d == 0 {
		return time.Minute
	}
	if d < 5*time.Second {
		return 5 * time.Second
	}
	return d
}

// programDirs are where Program looks: Homebrew on Apple silicon and on Intel, then the system's own.
var programDirs = []string{"/opt/homebrew/bin", "/usr/local/bin", "/usr/bin", "/bin"}

// Program is the full path of a program named with no folder ("node", "python3"): the Stream Deck app starts deckd
// with a short PATH, so deckd looks in /opt/homebrew/bin, /usr/local/bin, /usr/bin and /bin, in that order. A name
// with a slash, or one found in none of them, is as it is.
func Program(name string) string {
	if strings.Contains(name, "/") {
		return name
	}
	for _, dir := range programDirs {
		p := filepath.Join(dir, name)
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
			return p
		}
	}
	return name
}

// Expand turns a leading ~/ into your home folder.
func Expand(p string) string {
	if strings.HasPrefix(p, "~/") {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, p[2:])
	}
	return p
}

// ExpandArgs is a command with ~/ at the start of the program or any argument as your home: what the settings say
// for a command (script keys, a script's hold, extensions), which runs without a shell to do it.
func ExpandArgs(argv []string) []string {
	out := make([]string, len(argv))
	for i, a := range argv {
		out[i] = Expand(a)
	}
	return out
}

// Launcher starts a Claude Code session from a copied link.
type Launcher struct {
	Name   string `json:"name"`   // shown on START, such as "Support case"
	Match  string `json:"match"`  // a regular expression the whole link must match; none: a chat with a fixed prompt
	Dir    string `json:"dir"`    // the folder the session starts in; ~ is your home
	Prompt string `json:"prompt"` // the first prompt; {link} is replaced by the link
	re     *regexp.Regexp
}

// Fixed says whether the launcher starts its chat with its prompt as it is, from a tap, where one with a match starts
// it from a copied link (customization review, S9).
func (l *Launcher) Fixed() bool { return l.Match == "" }

// LauncherNamed is the launcher by its name, or nil.
func (c *Config) LauncherNamed(name string) *Launcher {
	for i := range c.Launchers {
		if c.Launchers[i].Name == name {
			return &c.Launchers[i]
		}
	}
	return nil
}

// Matches reports whether the launcher takes this link. A link with a quote, a space, a backslash or a shell
// character never matches, whatever the pattern says, because it is typed into a shell.
func (l *Launcher) Matches(link string) bool {
	if l.re == nil || !safeLink.MatchString(link) {
		return false
	}
	return l.re.MatchString(link)
}

var safeLink = regexp.MustCompile(`^https://[A-Za-z0-9./_?=&%:+~#-]{1,400}$`)

// Path is where the config lives: DECKD_CONFIG, else ~/.config/deckd/config.json. CLAUDE_DECK_CONFIG, the old
// name, still counts, so a script written for it never falls through to your real settings.
func Path() string {
	for _, env := range []string{"DECKD_CONFIG", "CLAUDE_DECK_CONFIG"} {
		if p := os.Getenv(env); p != "" {
			return p
		}
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "deckd", "config.json")
}

// Load reads the config file; a missing file gives the defaults, a bad one gives the defaults and the error.
func Load(path string) (*Config, error) {
	c := &Config{}
	b, err := os.ReadFile(path) // #nosec G304 -- the settings file; private() checks who can write it
	switch {
	case errors.Is(err, os.ErrNotExist):
		err = nil
	case err == nil:
		if perr := private(path); perr != nil {
			c, err = &Config{}, perr
		} else if jerr := json.Unmarshal(b, c); jerr != nil {
			c, err = &Config{}, fmt.Errorf("%s: %w", path, jerr)
		}
	}
	c.fill()
	return c, err
}

// Parse reads settings from data, as Load reads them from the settings file but without the file's checks: for
// settings built in code, such as the scenes the README's pictures are drawn from, tests, or an extension's own tool.
func Parse(data []byte) (*Config, error) {
	c := &Config{}
	err := json.Unmarshal(data, c)
	if err != nil {
		c = &Config{}
	}
	c.fill()
	return c, err
}

// private refuses a settings file someone else could have written. The file names commands the deck runs
// (launchers, script holds) and which gates are on, so, as ssh does with its keys, the file and its folder must be
// yours and writable by no one else. A symlinked file is checked where it really lives.
func private(path string) error {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	for _, p := range []string{real, filepath.Dir(real)} {
		st, err := os.Stat(p)
		if err != nil {
			return err
		}
		if st.Mode().Perm()&0o022 != 0 {
			return fmt.Errorf("%s can be written by other users, so the deck ignores the settings: run chmod go-w %s", p, p)
		}
		if sys, ok := st.Sys().(*syscall.Stat_t); ok && int(sys.Uid) != os.Getuid() {
			return fmt.Errorf("%s belongs to another user, so the deck ignores the settings", p)
		}
	}
	return nil
}

// HomeGrid is home as the settings lay it out: layouts' "home", else grid; nil when neither does.
func (c *Config) HomeGrid() [][]string {
	if c == nil {
		return nil
	}
	if g := c.Layouts["home"]; len(g) > 0 {
		return g
	}
	return c.Grid
}

func (c *Config) fill() {
	c.fillGallery()
	if len(c.Grid) > 0 && len(c.Layouts["home"]) > 0 {
		c.problems = append(c.problems, `grid and layouts' "home" both lay out home: layouts' "home" is used`)
	}
	switch {
	case c.FrameRate == 0:
		c.FrameRate = DefaultFrameRate
	case c.FrameRate < MinFrameRate || c.FrameRate > MaxFrameRate:
		c.problems = append(c.problems, fmt.Sprintf("frameRate %d is not %d to %d frames a second; %d is used", c.FrameRate, MinFrameRate, MaxFrameRate, DefaultFrameRate))
		c.FrameRate = DefaultFrameRate
	}
	switch c.MergeMethod {
	case "":
		c.MergeMethod = "squash"
	case "squash", "merge", "rebase":
	default:
		c.problems = append(c.problems, fmt.Sprintf("mergeMethod %q is not squash, merge or rebase; squash is used", c.MergeMethod))
		c.MergeMethod = "squash"
	}
	for _, t := range []*string{&c.DocsTitle, &c.SitesTitle} {
		if len([]rune(*t)) > 24 || strings.IndexFunc(*t, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0 {
			c.problems = append(c.problems, fmt.Sprintf("%q is too long for a key title (24 letters); left out", *t))
			*t = ""
		}
	}
	c.fillPages() // before the apps the pages name join Apps: a page left out names none
	// 1Password always: a chat's key brings it forward while a commit waits to be signed, and an apps list without it
	// made that key say NOT ALLOWED (customization review of 2026-12-12). Apps the keys name come too, and are checked
	// as app names with the rest, just below.
	for _, a := range append([]string{"1Password"}, c.namedApps()...) {
		if !slices.Contains(c.Apps, a) {
			c.Apps = append(c.Apps, a)
		}
	}
	if c.Browser != "" && !appName.MatchString(c.Browser) {
		c.problems = append(c.problems, fmt.Sprintf("browser %q is not an app name; links open in the system default", c.Browser))
		c.Browser = ""
	}
	browsers := c.Browsers[:0:0]
	for _, b := range c.Browsers {
		switch {
		case !appName.MatchString(b):
			c.problems = append(c.problems, fmt.Sprintf("browsers: %q is not an app name and is left out", b))
		case !slices.Contains(browsers, b):
			browsers = append(browsers, b)
		}
	}
	c.Browsers = browsers
	apps := c.Apps[:0:0]
	for _, a := range c.Apps {
		if appName.MatchString(a) {
			apps = append(apps, a)
		} else {
			c.problems = append(c.problems, fmt.Sprintf("apps: %q is not an app name and is left out", a))
		}
	}
	c.Apps = apps
	kinds := c.Gates[:0:0]
	for _, g := range c.Gates {
		if g == "merge" || g == "apply" || g == "run" || g == "deploy" {
			kinds = append(kinds, g)
		} else {
			c.problems = append(c.problems, fmt.Sprintf("gates: %q is not a kind of gate (merge, apply, run, deploy) and is left out", g))
		}
	}
	c.Gates = kinds
	tools := c.Tools[:0:0]
	for _, t := range c.Tools {
		if slices.Contains(KnownTools, t) {
			tools = append(tools, t)
		} else {
			c.problems = append(c.problems, fmt.Sprintf("tools: %q is not a tool the deck knows (%s) and is left out", t, strings.Join(KnownTools, ", ")))
		}
	}
	c.Tools = tools
	if slices.Contains(c.Tools, "browser") && len(c.TabBrowsers()) == 0 {
		c.problems = append(c.problems, `tools: "browser" lists tabs only from the browsers "browsers" or "browser" name (Dia, Chrome, Safari...)`)
	}
	if c.SSOSession != "" && !ssoName.MatchString(c.SSOSession) {
		c.problems = append(c.problems, fmt.Sprintf("ssoSession %q is not a session name; SSO sign-in is off", c.SSOSession))
	}
	home, _ := os.UserHomeDir()
	for i := range c.Launchers {
		l := &c.Launchers[i]
		if strings.HasPrefix(l.Dir, "~/") {
			l.Dir = filepath.Join(home, l.Dir[2:])
		}
		if l.Match != "" {
			l.re, _ = regexp.Compile("^(?:" + l.Match + ")$")
		}
	}
	if c.UsageURL == "" {
		c.UsageURL = "https://claude.ai/settings/usage"
	}
	for _, u := range []*string{&c.UsageURL, &c.AWSPortal} {
		if *u != "" && !WebURL(*u) {
			c.problems = append(c.problems, fmt.Sprintf("%q is not an https link the deck opens; left out", *u))
			*u = ""
		}
	}
	c.Docs = c.keepLinks("docs", c.Docs)
	c.Sites = c.keepLinks("sites", c.Sites)
	c.fillApps()
	c.fillAuto()
	if c.CalendarEmail != "" && !email.MatchString(c.CalendarEmail) {
		c.problems = append(c.problems, fmt.Sprintf("calendarEmail %q is not an email address; declined meetings will show", c.CalendarEmail))
		c.CalendarEmail = ""
	}
	for name, l := range c.Links {
		if kept := c.keepLinks("links."+name, []Link{l}); len(kept) == 1 {
			c.Links[name] = kept[0]
		} else {
			delete(c.Links, name)
		}
	}
	folders := c.Folders[:0:0]
	for _, f := range c.Folders {
		f.Dir = Expand(f.Dir)
		if !filepath.IsAbs(f.Dir) || strings.IndexFunc(f.Dir, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0 {
			c.problems = append(c.problems, fmt.Sprintf("folders: %q is not a full folder path; left out", f.Dir))
			continue
		}
		folders = append(folders, f)
	}
	c.Folders = folders
}

// keepLinks drops links with no name or a link the deck does not open, and says so.
func (c *Config) keepLinks(where string, ls []Link) []Link {
	out := ls[:0:0]
	for _, l := range ls {
		switch {
		case strings.TrimSpace(l.Name) == "":
			c.problems = append(c.problems, fmt.Sprintf("%s: a link with no name is left out", where))
		case l.URL == "" && l.Path == "":
			c.problems = append(c.problems, fmt.Sprintf("%s: %q has no url and no path; left out", where, l.Name))
		case l.URL != "" && !WebURL(l.URL):
			c.problems = append(c.problems, fmt.Sprintf("%s: %q is not an https link the deck opens; left out", where, l.URL))
		case l.URL == "" && !fullPath(Expand(l.Path)):
			c.problems = append(c.problems, fmt.Sprintf("%s: %q is not a full path or one under ~/; left out", where, l.Path))
		default:
			if l.URL != "" && l.Path != "" {
				c.problems = append(c.problems, fmt.Sprintf("%s: %q has a url and a path; the url is used", where, l.Name))
				l.Path = ""
			}
			l.Path = Expand(l.Path)
			if l.Image != "" && !PictureAddress(l.Image) {
				c.problems = append(c.problems, fmt.Sprintf("%s: image %q is not a full path, ~/ or an https address; the icon shows", where, l.Image))
				l.Image = ""
			}
			out = append(out, l)
		}
	}
	return out
}

// Check lists the problems that would stop a setting from working.
func (c *Config) Check() []string {
	out := append([]string(nil), c.problems...)
	if c.ConsoleTimer != "" {
		ext, key, _ := strings.Cut(c.ConsoleTimer, ":")
		if _, ok := c.Extensions[ext]; !ok || !extensionName.MatchString(key) {
			out = append(out, "consoleTimer must name a configured extension tile (extension:tile)")
		}
	}
	for _, k := range c.JiraKeys {
		if !jiraKey.MatchString(k) {
			out = append(out, fmt.Sprintf("jiraKeys: %q is not a project key (capitals and digits, like SHIP)", k))
		}
	}
	for _, l := range c.Launchers {
		if !l.Fixed() && l.re == nil {
			out = append(out, fmt.Sprintf("launcher %q: match is not a valid pattern", l.Name))
		}
		if st, err := os.Stat(l.Dir); err != nil || !st.IsDir() {
			out = append(out, fmt.Sprintf("launcher %q: folder %s not found", l.Name, l.Dir))
		}
		switch has := strings.Contains(l.Prompt, "{link}"); {
		case !l.Fixed() && !has:
			out = append(out, fmt.Sprintf("launcher %q: prompt has no {link}", l.Name))
		case l.Fixed() && has:
			out = append(out, fmt.Sprintf("launcher %q: prompt has {link}, but no match to take a link", l.Name))
		}
	}
	for name, sc := range c.Scripts {
		switch {
		case len(sc.Command) == 0 && sc.Hold == nil:
			out = append(out, fmt.Sprintf("script %q: no command, and no hold", name))
		case len(sc.Command) > 0:
			if _, err := exec.LookPath(Expand(sc.Command[0])); err != nil {
				out = append(out, fmt.Sprintf("script %q: %s not found", name, sc.Command[0]))
			}
		}
		if sc.Hold != nil && len(sc.Hold.Run) == 0 {
			out = append(out, fmt.Sprintf("script %q: hold has no run command", name))
		} else if sc.Hold != nil {
			if _, err := exec.LookPath(Expand(sc.Hold.Run[0])); err != nil {
				out = append(out, fmt.Sprintf("script %q: hold: %s not found", name, sc.Hold.Run[0]))
			}
		}
	}
	for name, x := range c.Extensions {
		switch {
		case !extensionName.MatchString(name) || ReservedName(name):
			out = append(out, fmt.Sprintf("extension %q: a name is lower-case letters, digits and dashes, and not script, link, app, page, launcher, folder or deck", name))
		case len(x.Command) == 0:
			out = append(out, fmt.Sprintf("extension %q: no command", name))
		default:
			if _, err := exec.LookPath(Program(Expand(x.Command[0]))); err != nil {
				out = append(out, fmt.Sprintf("extension %q: %s not found", name, x.Command[0]))
			}
		}
		if len(x.Settings) > 0 && !isObject(x.Settings) {
			out = append(out, fmt.Sprintf("extension %q: settings is not a JSON object", name))
		}
	}
	return out
}

// Launcher returns the first launcher that takes the link.
func (c *Config) Launcher(link string) *Launcher {
	for i := range c.Launchers {
		if c.Launchers[i].Matches(link) {
			return &c.Launchers[i]
		}
	}
	return nil
}

// TabBrowsers are the browsers whose tabs the deck lists: Browsers, else the one Browser names, else none.
func (c *Config) TabBrowsers() []string {
	if len(c.Browsers) > 0 {
		return c.Browsers
	}
	if c.Browser != "" {
		return []string{c.Browser}
	}
	return nil
}

// OpensInBrowser reports whether a web link goes to the configured browser.
func (c *Config) OpensInBrowser(url string) bool {
	if c.Browser == "" {
		return false
	}
	for _, p := range c.BrowserSkip {
		if strings.Contains(url, p) {
			return false
		}
	}
	return true
}

// SSOProfile is the first profile in ~/.aws/config that signs in through the session SSO names. Empty when none
// does.
func (c *Config) SSOProfile() string {
	if ps := c.SSOProfiles(); len(ps) > 0 {
		return ps[0]
	}
	return ""
}

// SSOProfiles are the profiles in ~/.aws/config that sign in through the session SSO names, in the file's order:
// the deck's sign-in check asks them in turn. Names that are not plain profile names are left out.
func (c *Config) SSOProfiles() []string {
	session := c.SSO()
	if session == "" {
		return nil
	}
	f, err := os.Open(AWSConfigPath()) // #nosec G304 -- the person's own AWS config; only profile and session names are read
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []string
	profile := ""
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case strings.HasPrefix(line, "[profile ") && strings.HasSuffix(line, "]"):
			profile = strings.TrimSpace(line[len("[profile ") : len(line)-1])
		case line == "[default]":
			profile = "default"
		case strings.HasPrefix(line, "["):
			profile = ""
		case profile != "":
			k, v, ok := strings.Cut(line, "=")
			if ok && strings.TrimSpace(k) == "sso_session" && strings.TrimSpace(v) == session && profileName.MatchString(profile) {
				out = append(out, profile)
				profile = "" // once each
			}
		}
	}
	return out
}

var profileName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,63}$`)

// SSO returns the SSO session name: the configured one, else the only [sso-session ...] in ~/.aws/config.
func (c *Config) SSO() string {
	if c.SSOSession != "" {
		if !ssoName.MatchString(c.SSOSession) {
			return "" // refused at load; never fall back to another session
		}
		return c.SSOSession
	}
	f, err := os.Open(AWSConfigPath()) // #nosec G304 -- the person's own AWS config; only session names are read
	if err != nil {
		return ""
	}
	defer f.Close()
	var names []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "[sso-session ") && strings.HasSuffix(line, "]") {
			names = append(names, strings.TrimSpace(line[len("[sso-session "):len(line)-1]))
		}
	}
	if len(names) == 1 && ssoName.MatchString(names[0]) {
		return names[0]
	}
	return ""
}

// LinkHosts are the hosts of the team sites and docs pages in the settings: a link a chat mentions on one of them
// shows on that page.
func (c *Config) LinkHosts() (sites, docs []string) {
	if c == nil {
		return nil, nil
	}
	hosts := func(ls []Link) []string {
		var hs []string
		seen := map[string]bool{}
		for _, l := range ls {
			u, err := url.Parse(l.URL)
			if err != nil || u.Scheme != "https" || u.Hostname() == "" {
				continue
			}
			if h := strings.ToLower(u.Hostname()); !seen[h] {
				seen[h] = true
				hs = append(hs, h)
			}
		}
		return hs
	}
	return hosts(c.Sites), hosts(c.Docs)
}

// Login returns the GitHub login: the configured one, else the one gh is signed in as.
func (c *Config) Login(gh string) string {
	if c.GitHubLogin != "" {
		return c.GitHubLogin
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second) // a stuck gh must not hold up the start
	defer cancel()
	out, err := exec.CommandContext(ctx, gh, "api", "user", "--jq", ".login").Output()
	if err != nil {
		return ""
	}
	if l := strings.TrimSpace(string(out)); login.MatchString(l) {
		return l
	}
	return ""
}

// MinFrameRate and MaxFrameRate bound frameRate: Elgato's guideline for keys drawn through its app, and the most
// frames a second a moving key is drawn at (120, raised from 60 on 2026-12-12). A key is sent only when its picture
// changes (a still picture never, a GIF at its own pace), so the rate costs only what moves; a turning circle at 60
// looked smooth on an MK.2, and one frame of it takes well under a millisecond to draw. DefaultFrameRate stays at 60
// until 120 is measured through the Stream Deck app; FRAME RATE (frameTest) shows both side by side.
const (
	MinFrameRate     = 10
	DefaultFrameRate = 60
	MaxFrameRate     = 120
)

// Frames is how many frames a second a moving key is drawn at: the settings' frameRate, or the default.
func (c *Config) Frames() int {
	if c == nil || c.FrameRate < MinFrameRate || c.FrameRate > MaxFrameRate {
		return DefaultFrameRate
	}
	return c.FrameRate
}

// KeepAwakeHours is KEEP AWAKE's length: the settings' awakeHours, or 8 when unset or out of range.
func (c *Config) KeepAwakeHours() int {
	if c == nil || c.AwakeHours < 1 || c.AwakeHours > 24 {
		return 8
	}
	return c.AwakeHours
}

// isObject reports whether b is a JSON object.
func isObject(b json.RawMessage) bool {
	var m map[string]json.RawMessage
	return json.Unmarshal(b, &m) == nil && m != nil
}

// ReservedName says whether a name is deckd's own family of keys (script:, link:, app:, page:, launcher:, folder:) or
// the library's (deck), which no extension may take.
func ReservedName(name string) bool {
	switch name {
	case "script", "link", "app", "page", "launcher", "folder", "deck":
		return true
	}
	return false
}

// pageName is a page's name in the settings: what "page:<name>" says.
var pageName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// fillPages checks the pages from the settings: a name, a title that fits a key, keys named, at most 60, and not the
// page itself. It runs before the apps the pages name join Apps, so a page left out adds none.
func (c *Config) fillPages() {
	for name, p := range c.Pages {
		if !pageName.MatchString(name) {
			c.problems = append(c.problems, fmt.Sprintf("pages: %q is not a page name (lower-case letters, digits, - and _); left out", name))
			delete(c.Pages, name)
			continue
		}
		if p.Title == "" {
			p.Title = strings.ToUpper(name)
		}
		if len([]rune(p.Title)) > 24 || strings.IndexFunc(p.Title, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0 {
			c.problems = append(c.problems, fmt.Sprintf("pages.%s: title %q is too long for a key (24 letters); its name is used", name, p.Title))
			p.Title = strings.ToUpper(name)
		}
		keys := p.Keys[:0:0]
		for _, k := range p.Keys {
			switch {
			case k == "page:"+name:
				c.problems = append(c.problems, fmt.Sprintf("pages.%s: a key that opens the page itself is left out", name))
			case strings.TrimSpace(k) == "":
			default:
				keys = append(keys, k)
			}
		}
		if len(keys) > 60 {
			c.problems = append(c.problems, fmt.Sprintf("pages.%s: %d keys; the first 60 are shown", name, len(keys)))
			keys = keys[:60]
		}
		p.Keys = keys
		c.Pages[name] = p
	}
}

// BadgeApps are the apps whose Dock badges the deck reads: those it has keys for (apps, which app: keys join), but not
// 1Password, whose key is a chat's signing prompt.
func (c *Config) BadgeApps() []string {
	var out []string
	for _, a := range c.Apps {
		if a != "1Password" {
			out = append(out, a)
		}
	}
	return out
}

// namedApps are the apps a grid, a layout or a page names as "app:<name>".
func (c *Config) namedApps() []string {
	var out []string
	add := func(names []string) {
		for _, n := range names {
			if a, ok := strings.CutPrefix(n, "app:"); ok && a != "" && !slices.Contains(out, a) {
				out = append(out, a)
			}
		}
	}
	for _, row := range c.Grid {
		add(row)
	}
	for _, rows := range c.Layouts {
		for _, row := range rows {
			add(row)
		}
	}
	for _, p := range c.Pages {
		add(p.Keys)
	}
	slices.Sort(out)
	return out
}

// fullPath is an absolute path with no control characters.
func fullPath(p string) bool {
	return filepath.IsAbs(p) && strings.IndexFunc(p, func(r rune) bool { return r < 0x20 || r == 0x7f }) < 0
}

// PictureAddress says whether a picture's address in the settings is one deckd reads: a full path, ~/ or an https
// address. A data: address is not: the picture store reads one only when a library's key brings it.
func PictureAddress(a string) bool {
	if strings.HasPrefix(a, "https://") {
		return WebURL(a)
	}
	return strings.HasPrefix(a, "/") || strings.HasPrefix(a, "~/")
}
