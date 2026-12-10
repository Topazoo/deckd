package apps

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/config"
)

// A tool that is off is never read: no Slack badge, no browser tabs (so no "control Dia?" question from macOS) and no
// AWS role checks for someone who never turned them on (2026-12-08: "Atlantis is not a feature every developer
// uses"). A tool turned on is read as before.
func TestToolsThatAreOffAreNotRead(t *testing.T) {
	for _, tc := range []struct {
		name string
		cfg  config.Config
		want bool
	}{
		{"off", config.Config{}, false},
		{"on", config.Config{Tools: []string{"slack", "aws"}, Browser: "Dia"}, true},
	} {
		f := &fake{rules: []rule{{match: "lsappinfo", out: `"StatusLabel"={ "label"="3" }`}}}
		cfg := tc.cfg
		p := New(&cfg, f.run, func() string { return "" }, nil).Only("slack", "browser", "aws")
		p.now = func() time.Time { return t0 }
		p.awsCLI = func() string { return "/usr/local/bin/aws" }
		p.awsRoles = func() []string { return []string{"dev-admin"} }
		p.Poll(context.Background())
		idle(t, p, "slack", "browser", "aws")
		ran := map[string]bool{}
		for _, c := range f.ran {
			switch {
			case strings.Contains(c, "lsappinfo"):
				ran["slack"] = true
			case strings.Contains(c, "osascript"):
				ran["browser"] = true
			case strings.Contains(c, "sts"):
				ran["aws"] = true
			}
		}
		for _, tool := range []string{"slack", "browser", "aws"} {
			if ran[tool] != tc.want {
				t.Errorf("%s: %s read %v, want %v (ran %q)", tc.name, tool, ran[tool], tc.want, f.ran)
			}
		}
	}
}
