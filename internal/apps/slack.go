package apps

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Slack's Dock badge needs no permission or token. A number counts alerts
// across workspaces. A missing badge need not mean everything is read.
type Slack struct {
	Running bool   `json:"running"`
	Badge   string `json:"badge"`
	// Inbox is a small, volatile sample of the current workspace's sidebar.
	// It requires existing Accessibility access. Keep names out of dumps
	// and the extension protocol.
	Inbox    [5]SlackItem `json:"-"`
	Observed time.Time    `json:"-"`
}

var badgeLabel = regexp.MustCompile(`"label"="([^"]*)"`)
var slackPID = regexp.MustCompile(`(?m)^"pid"=([0-9]+)$`)

func (p *Poller) readSlack(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	out, err := p.run(ctx, "/usr/bin/lsappinfo", "info", "-only", "pid", "-only", "StatusLabel", "com.tinyspeck.slackmacgap")
	s := Slack{}
	if err == nil && strings.Contains(string(out), "StatusLabel") {
		s.Running = true
		if m := badgeLabel.FindStringSubmatch(string(out)); m != nil {
			s.Badge = strings.TrimSpace(m[1])
		}
		if p.wantsSlackSidebar() {
			s.Observed = p.now()
			if m := slackPID.FindSubmatch(out); m != nil {
				pid, _ := strconv.Atoi(string(m[1]))
				s.Inbox = slackItems(p.cfg.Slack, slackSidebar(pid, p.cfg.Slack.Team))
			}
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	previous := p.st.Slack
	previous.Observed = s.Observed
	changed := previous != s
	p.st.Slack = s
	return changed
}

// Ordinary Slack tiles and decks out of view need only the Dock badge.
func (p *Poller) wantsSlackSidebar() bool {
	if p.cfg == nil || p.cfg.Slack.Team == "" || p.quietNow() {
		return false
	}
	for _, row := range p.cfg.HomeGrid() {
		if slices.Contains(row, "consoleslack") {
			return true
		}
	}
	return false
}

// Mentions is the badge's number: mentions and direct messages; 0 for none or a dot.
func (s Slack) Mentions() int {
	n := 0
	for _, r := range s.Badge {
		if r < '0' || r > '9' {
			return 0
		}
		n = n*10 + int(r-'0')
	}
	return n
}
