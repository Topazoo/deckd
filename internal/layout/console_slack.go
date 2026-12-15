package layout

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/render"
)

func init() {
	RegisterTile("consoleslack", one(consoleSlack))
	RegisterPage("consoleslack", consoleSlackPage)
}

// The poller checks every five seconds. Drop the count and the names after
// three missed reads (for example, immediately after waking the Mac).
func slackReading(in Input) (apps.Slack, string, face.Lane) {
	s := in.Apps.Slack
	if !s.Observed.IsZero() && (s.Observed.After(in.Now) || in.Now.Sub(s.Observed) > 15*time.Second) {
		return apps.Slack{}, "Checking", face.Warn
	}
	badge, lane := slackBadge(s)
	return s, badge, lane
}

// The Dock badge can aggregate several workspaces, mentions, DMs and configured
// alerts. A dot, a missing badge and an app that isn't running are distinct.
func slackBadge(s apps.Slack) (string, face.Lane) {
	switch {
	case !s.Running:
		return "Not open", face.Quiet
	case s.Badge == "" || s.Badge == "0":
		return "No badge", face.Quiet
	case s.Mentions() == 1:
		return "1 alert", face.Turn
	case s.Mentions() > 0:
		return itoa(s.Mentions()) + " alerts", face.Turn
	case s.Badge == "•" || s.Badge == "●":
		return "New posts", face.Work
	}
	return "Activity", face.Work
}

func consoleSlack(in Input) Key {
	s, badge, lane := slackReading(in)
	k := hubKey("consoleslack", "slack-logo", "Slack", badge, lane)
	if n := s.Mentions(); s.Running && n > 0 {
		k.Face.Kind, k.Face.Name = face.Count, itoa(n)
		k.Face.Lines, k.Face.State = []string{"Slack"}, plural(n, "alert", "alerts")
	}
	return k
}

func slackNav(id, icon, name, state string) Key {
	return Key{Ident: "consoleslack:" + id,
		Face: face.Key{Kind: face.Tile, Icon: icon, Name: name, State: state, Mark: face.MarkOut, Lane: face.Quiet},
		Tap:  &Action{Kind: "slacknav", Text: id, Label: "Slack " + name}}
}

// Slack's web client uses a base64-encoded search path. Use the two fixed
// modifiers for which Slack's desktop app has no dedicated shortcut.
func slackSearch(team, name, icon, query string) Key {
	q := url.QueryEscape(query)
	path := base64.StdEncoding.EncodeToString([]byte(fmt.Sprintf(`{"d":"%s","r":"%s"}`, q, q)))
	return urlKey(icon, name, "", "https://app.slack.com/client/"+team+"/search/search-"+path, "consoleslack:"+query)
}

// Channel families often share the same prefix. Keep the name's ending
// visible when two lines are too short, especially for numbered channels.
func slackCaption(name, id string) string {
	name = render.Drawable(name)
	if name == "" {
		return id
	}
	words := strings.Fields(name)
	if len(words) <= 6 {
		_, _, used, ok := render.Pack(words, []float64{24}, 700, 124)
		if ok && used == len(words) {
			return name
		}
	}
	fits := func(s string) bool { return render.Advance(s, 24, 700) <= 124 }
	if len(words) > 1 {
		first, last := words[0], words[len(words)-1]
		if !fits(first) {
			first = cutToFit(first, fits)
		}
		if fits(last) && first != "" {
			if len(words) > 2 && !strings.HasSuffix(first, "…") && fits(first+"…") {
				first += "…"
			}
			return first + " " + last
		}
	}
	runes := []rune(name)
	if len(runes) > 6 {
		suffix := string(runes[len(runes)-4:])
		text := cutToFit(string(runes[:min(len(runes)-4, 16)]), fits)
		if text != "" && fits(suffix) {
			return text + " " + suffix
		}
	}
	return listCaption(name, id)
}

func slackConversation(id, name, state string, unread bool) Key {
	icon := "hash"
	if strings.HasPrefix(id, "D") {
		icon = "chat-circle-dots"
	} else {
		name = captionSpaces.Replace(strings.TrimPrefix(name, "#"))
	}
	name = slackCaption(name, id)
	lane := face.Quiet
	if unread {
		lane = face.Turn
	}
	return Key{Ident: "consoleslack:" + id,
		Face: face.Key{Kind: face.Tile, Icon: icon, Name: name, State: state, Lane: lane, Mark: face.MarkOut},
		Tap:  &Action{Kind: "slack", ID: id, Label: "Slack conversation"}}
}

var (
	slackMessageLink = regexp.MustCompile(`^https://[a-zA-Z0-9-]+\.slack\.com/archives/([CDG][A-Z0-9]{6,12})/p[0-9]{16}$`)
	slackDMTitle     = regexp.MustCompile(`(?i)^(?:\([0-9]+\) )?([^|\r\n]{1,60}?) \(DM\)(?: [|—-] .*)?$`)
)

// An already-open Slack web tab can identify a DM even when the desktop
// sidebar is unavailable. Its age describes the last visit on this Mac.
func slackWebDMs(in Input) []apps.Tab {
	var tabs []apps.Tab
	for _, b := range in.Apps.Browser.Browsers {
		if !b.Running || !liveBrowser(b, in.Now) {
			continue
		}
		for _, tab := range tabsIn(in.Apps.Browser, b.App) {
			age := in.Now.Sub(tab.Seen)
			if age >= 0 && age < 24*time.Hour && strings.HasPrefix(tab.URL, "https://app.slack.com/client/"+in.Cfg.Slack.Team+"/D") {
				tabs = append(tabs, tab)
			}
		}
	}
	slices.SortStableFunc(tabs, func(a, b apps.Tab) int { return b.Seen.Compare(a.Seen) })
	return tabs
}

// Recent message links already in open chats are useful when Slack hasn't
// exposed its sidebar. Only show links to conversations in this workspace's
// settings. Their age is the age of the link in chat, never an unread claim.
func slackConversations(in Input) []Key {
	cfg := in.Cfg.Slack
	var out []Key
	seen := map[string]bool{}
	for _, item := range in.Apps.Slack.Inbox {
		if seen[item.ID] || config.SlackChannelURL(cfg.Team, item.ID) == "" {
			continue
		}
		state := "DM"
		if item.Unread {
			state = "Unread"
			if item.ID[0] == 'D' {
				state = "Unread DM"
			}
		}
		out = append(out, slackConversation(item.ID, item.Name, state, item.Unread))
		seen[item.ID] = true
	}
	for _, tab := range slackWebDMs(in) {
		path := strings.TrimPrefix(tab.URL, "https://app.slack.com/client/"+cfg.Team+"/")
		id, _, _ := strings.Cut(path, "/")
		name := slackDMTitle.FindStringSubmatch(tab.Title)
		if len(name) == 0 || seen[id] || config.SlackChannelURL(cfg.Team, id) == "" {
			continue
		}
		out = append(out, slackConversation(id, name[1], "DM · "+Age(in.Now.Sub(tab.Seen)), false))
		seen[id] = true
	}
	type recent struct {
		id, url string
		at      time.Time
	}
	var links []recent
	for _, chat := range in.Snap.Sessions {
		for _, link := range chat.Links {
			if link.Kind != "slack" || link.At.After(in.Now) || in.Now.Sub(link.At) > 24*time.Hour {
				continue
			}
			if m := slackMessageLink.FindStringSubmatch(link.URL); m != nil {
				links = append(links, recent{m[1], link.URL, link.At})
			}
		}
	}
	slices.SortStableFunc(links, func(a, b recent) int { return b.at.Compare(a.at) })
	for _, l := range links {
		if seen[l.id] || config.SlackChannelURL(cfg.Team, l.id) == "" {
			continue
		}
		for _, ch := range cfg.Channels {
			if ch.ID == l.id {
				k := slackConversation(ch.ID, ch.Name, "Linked · "+Age(in.Now.Sub(l.at)), false)
				k.Face.Icon = "link"
				k.Tap = &Action{Kind: "url", URL: l.url, Label: "Slack message"}
				k.Ident = "consoleslack:" + l.url
				out = append(out, k)
				seen[ch.ID] = true
				break
			}
		}
	}
	for _, ch := range cfg.Channels {
		if seen[ch.ID] || config.SlackChannelURL(cfg.Team, ch.ID) == "" {
			continue
		}
		state := "Channel"
		if ch.ID[0] == 'D' {
			state = "DM"
		}
		out = append(out, slackConversation(ch.ID, ch.Name, state, false))
		seen[ch.ID] = true
	}
	return out
}

// Only the middle row pages. The views at the top and the tools along the
// bottom stay under the same fingers, even as conversations arrive.
func consoleSlackPage(in Input) (string, string, []Key) {
	s, status, _ := slackReading(in)
	in.Apps.Slack = s
	convs := slackConversations(in)
	// Sidebar observations are a sample of conversations, not a complete
	// message count. A lower bound is useful. An inferred zero is unsafe.
	dmState, unreadState := "Recent", ""
	dms, unread := 0, 0
	for _, k := range convs {
		if k.Face.Lane == face.Turn && k.Tap != nil && k.Tap.Kind == "slack" {
			unread++
			if strings.HasPrefix(k.Tap.ID, "D") {
				dms++
			}
		}
	}
	if dms > 0 {
		dmState = itoa(dms) + "+ unread"
	}
	if unread > 0 {
		unreadState = itoa(unread) + "+ chats"
	}
	items := []Key{
		slackNav("dms", "chat-circle-dots", "DMs", dmState),
		slackNav("threads", "chats-circle", "Threads", ""),
		slackNav("activity", "slack-logo", "Activity", ""),
	}
	page, pages := in.View.Page, max(1, (len(convs)+Cols-1)/Cols)
	if page < 0 || page >= pages {
		page = 0
	}
	start := page * Cols
	items = append(items, convs[start:min(start+Cols, len(convs))]...)

	open := Key{Ident: "consoleslack:open", Face: face.Key{Kind: face.Tile, Icon: "slack-logo", Name: "Open Slack", Mark: face.MarkOut, Lane: face.Quiet}, Tap: &Action{Kind: "slack", Label: "open Slack"}}
	extras := []Key{
		slackNav("channels", "hash", "Channels", "Browse"),
		slackNav("people", "users", "People", "Directory"),
		slackNav("details", "list-checks", "Details", "Current chat"),
		slackNav("back", "clock-counter-clockwise", "Previous", "History"),
		slackNav("forward", "arrow-up-right", "Forward", "History"),
	}
	items = append(items, extras[:8-len(items)]...)
	items = append(items, slackNav("unreads", "list-checks", "Unreads", unreadState))
	if team := in.Cfg.Slack.Team; config.SlackOpenURL(team) != "slack://open" {
		items = append(items, slackSearch(team, "Saved", "notebook", "is:saved"), slackSearch(team, "Pins", "link", "has:pin"))
	} else {
		items = append(items, slackNav("find", "file-text", "Find", "Current chat"),
			Key{Ident: "consoleslack:refresh", Face: face.Key{Kind: face.Tile, Icon: "circle-notch", Name: "Refresh", State: "Dock badge", Lane: face.Quiet}, Tap: &Action{Kind: "refresh", Text: "slack", Label: "refresh Slack"}})
	}
	items = append(items, slackNav("search", "globe", "Search", ""))
	if pages == 1 {
		items = append(items, open)
	} else {
		name, icon := "Next", "caret-double-right"
		if page+1 == pages {
			name, icon = "First", "caret-double-left"
		}
		items = append(items, Key{Ident: "page:consoleslack:next",
			Face: face.Key{Kind: face.Tile, Icon: icon, Name: name, State: fmt.Sprintf("%d of %d", page+1, pages), Lane: face.Quiet},
			Tap:  &Action{Kind: "page", Page: (page + 1) % pages, Label: "Slack conversations"}})
	}
	return "Slack", status, items
}
