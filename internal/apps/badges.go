package apps

import (
	"context"
	"maps"
	"strings"
	"time"
)

// Badge is what an app shows on its Dock icon: whether it runs, and its badge (a count, "•", or "" for none). It needs
// no permission: lsappinfo reads it, as it reads Slack's (customization review, S8).
type Badge struct {
	Running bool   `json:"running"`
	Label   string `json:"label"`
}

// Count is the badge's number: 0 for none or a dot.
func (b Badge) Count() int { return Slack{Badge: b.Label}.Mentions() }

// readBadges reads the Dock badge of each app the deck has a key for, one lsappinfo each.
func (p *Poller) readBadges(ctx context.Context) bool {
	names := p.cfg.BadgeApps()
	got := make(map[string]Badge, len(names))
	for _, name := range names {
		got[name] = p.readBadge(ctx, name)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	changed := !maps.Equal(p.st.Badges, got)
	p.st.Badges = got
	return changed
}

func (p *Poller) readBadge(ctx context.Context, name string) Badge {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	out, err := p.run(ctx, "/usr/bin/lsappinfo", "info", "-only", "StatusLabel", name)
	b := Badge{}
	if err == nil && strings.Contains(string(out), "StatusLabel") {
		b.Running = true
		if m := badgeLabel.FindStringSubmatch(string(out)); m != nil {
			b.Label = strings.TrimSpace(m[1])
		}
	}
	return b
}
