package apps

import (
	"regexp"
	"slices"
	"strings"

	"github.com/topazoo/deckd/internal/config"
)

// SlackItem is a conversation Slack actually labels in the Home sidebar.
// An individual row can establish an unread, never a workspace-wide total.
type SlackItem struct {
	ID, Name string
	Unread   bool
}

type sidebarRow struct {
	id, label string
}

var (
	sidebarID     = regexp.MustCompile(`(?:^|[^A-Z0-9])([CDG][A-Z0-9]{6,12})(?:$|[^A-Z0-9])`)
	sidebarSignal = regexp.MustCompile(`(?i)^(?:[1-9][0-9]*\+? )?(?:unread(?: messages?)?|mentions?|notifications?)(?: in .+)?[.!]?$|^new (?:messages?|activity)$`)
	sidebarPrefix = regexp.MustCompile(`(?i)^(?:direct message(?: with)?|(?:private |public )?channel|dm|unread)[: ]+\s*`)
)

// Keep only rows with a checked conversation id or a precise match to a configured
// channel. Sidebar sorting is a Slack preference, so we never call it recency.
func slackItems(cfg config.Slack, rows []sidebarRow) (inbox [5]SlackItem) {
	var found []SlackItem
	seen := map[string]bool{}
	for _, row := range rows {
		var name, id string
		unread := false
		for _, part := range strings.Split(row.label, ",") {
			part = strings.TrimSpace(part)
			if sidebarSignal.MatchString(part) {
				unread = true
				continue
			}
			if strings.HasPrefix(strings.ToLower(part), "unread ") {
				unread = true
			}
			part = strings.TrimPrefix(sidebarPrefix.ReplaceAllString(part, ""), "#")
			switch strings.ToLower(part) {
			case "", "channel", "dm", "direct message", "private channel", "public channel", "away", "active", "offline", "online":
				continue
			}
			if name == "" {
				name = part
			}
		}
		if name == "" {
			continue
		}
		if match := sidebarID.FindStringSubmatch(row.id); match != nil {
			id = match[1]
		} else {
			for _, ch := range cfg.Channels {
				if strings.HasPrefix(ch.ID, "C") && strings.EqualFold(name, strings.TrimPrefix(ch.Name, "#")) {
					id = ch.ID
					break
				}
			}
		}
		if seen[id] || config.SlackChannelURL(cfg.Team, id) == "" || (!unread && id[0] != 'D') {
			continue
		}
		seen[id] = true
		found = append(found, SlackItem{ID: id, Name: name, Unread: unread})
	}
	// Unread DMs, other unread conversations, then DMs in Slack's own order.
	rank := func(i SlackItem) int {
		if !i.Unread {
			return 2
		}
		if i.ID[0] == 'D' {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(found, func(a, b SlackItem) int { return rank(a) - rank(b) })
	copy(inbox[:], found)
	return inbox
}
