package apps

import (
	"context"
	"regexp"
	"strings"
	"time"
)

// Slack is what the Slack app shows on its Dock icon: a number for mentions and direct messages, a dot for unread
// channels, nothing when all is read. It needs no permission and no token.
type Slack struct {
	Running bool   `json:"running"`
	Badge   string `json:"badge"`
}

var badgeLabel = regexp.MustCompile(`"label"="([^"]*)"`)

func (p *Poller) readSlack(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	out, err := p.run(ctx, "/usr/bin/lsappinfo", "info", "-only", "StatusLabel", "Slack")
	s := Slack{}
	if err == nil && strings.Contains(string(out), "StatusLabel") {
		s.Running = true
		if m := badgeLabel.FindStringSubmatch(string(out)); m != nil {
			s.Badge = strings.TrimSpace(m[1])
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	changed := p.st.Slack != s
	p.st.Slack = s
	return changed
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
