package config

import (
	"strings"
	"testing"
)

// A tool not every developer uses (Atlantis, AWS, Slack, a browser's tabs, docs and team-site links) is on only when
// "tools" names it or its own settings are there (2026-12-08: "Atlantis is not a feature every developer uses").
func TestToolOnByListOrByItsOwnSettings(t *testing.T) {
	dir := t.TempDir()
	c, _ := Load(write(t, dir, `{}`, 0o600))
	for _, tool := range KnownTools {
		if c.ToolOn(tool) {
			t.Errorf("%s on with no settings", tool)
		}
	}
	c, _ = Load(write(t, dir, `{"tools":["atlantis","aws"]}`, 0o600))
	if !c.ToolOn("atlantis") || !c.ToolOn("aws") || c.ToolOn("slack") {
		t.Errorf("by list: atlantis %v aws %v slack %v", c.ToolOn("atlantis"), c.ToolOn("aws"), c.ToolOn("slack"))
	}
	c, _ = Load(write(t, dir, `{"ssoSession":"work","slack":{"team":"T0ABC1234"},"browser":"Dia",
		"docs":[{"name":"Guide","url":"https://docs.example.com/guide"}],"sites":[{"name":"Team","url":"https://team.example.com"}]}`, 0o600))
	for _, tool := range []string{"aws", "slack", "browser", "docs", "sites"} {
		if !c.ToolOn(tool) {
			t.Errorf("%s off although its settings are there", tool)
		}
	}
	if c.ToolOn("atlantis") {
		t.Error("atlantis on with no word of it")
	}
}

// An apply runs from the deck only for someone who uses Atlantis, whatever "gates" says.
func TestApplyGateNeedsAtlantis(t *testing.T) {
	dir := t.TempDir()
	c, _ := Load(write(t, dir, `{"gates":["merge","apply"]}`, 0o600))
	if !c.GateOn("merge") || c.GateOn("apply") {
		t.Fatalf("without atlantis: merge %v apply %v", c.GateOn("merge"), c.GateOn("apply"))
	}
	c, _ = Load(write(t, dir, `{"gates":["merge","apply"],"tools":["atlantis"]}`, 0o600))
	if !c.GateOn("apply") {
		t.Fatal("with atlantis: apply off")
	}
}

// A tool name the deck does not know is reported and left out, and so is a browser tool with no browser to read.
func TestUnknownToolIsReported(t *testing.T) {
	c, _ := Load(write(t, t.TempDir(), `{"tools":["atlantis","jenkins","browser"]}`, 0o600))
	p := strings.Join(c.Check(), "\n")
	if !strings.Contains(p, `tools: "jenkins"`) || !strings.Contains(p, `tools: "browser" lists tabs only`) {
		t.Errorf("Check misses the unknown tool or the browser with no name:\n%s", p)
	}
	// A title alone gives a key nothing to list.
	if titles, _ := Load(write(t, t.TempDir(), `{"docsTitle":"HANDBOOK","sitesTitle":"TEAM"}`, 0o600)); titles.ToolOn("docs") || titles.ToolOn("sites") {
		t.Errorf("docs %v sites %v from titles alone", titles.ToolOn("docs"), titles.ToolOn("sites"))
	}
	if !c.ToolOn("atlantis") || c.ToolOn("jenkins") {
		t.Errorf("atlantis %v jenkins %v", c.ToolOn("atlantis"), c.ToolOn("jenkins"))
	}
}
