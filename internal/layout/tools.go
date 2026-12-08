package layout

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/face"
)

// Some keys belong to a tool that not every developer uses: Atlantis, AWS sign-in, Slack, a browser's tabs, and
// docs and team-site links. Each is off until the settings turn it on (config.Config.ToolOn), so a deck with no
// settings shows chats, commands, PRs, Claude use and MORE, and nothing about tools you do not have.

// toolOf names the tool a home tile belongs to; a tile not listed here needs nothing.
var toolOf = map[string]string{"plans": "atlantis", "aws": "aws", "slack": "slack", "browser": "browser",
	"docs": "docs", "sites": "sites"}

// tileOn says whether a tile may show: any tile that is not a tool's, and a tool's once its tool is on.
func tileOn(name string, c *config.Config) bool {
	tool, ok := toolOf[name]
	return !ok || c.ToolOn(tool)
}

// atlantisOn says whether the deck shows plans and their applies.
func atlantisOn(in Input) bool { return in.Cfg.ToolOn("atlantis") }

// defaultGrid is DefaultGrid without the keys of tools that are off: the keys after them move up, MORE stays last,
// and what is left over is blank. With every tool on it is DefaultGrid itself.
func defaultGrid(c *config.Config) [][]string {
	g := [][]string{append([]string(nil), DefaultGrid[0]...)}
	var rest []string
	for _, row := range DefaultGrid[1:] {
		for _, name := range row {
			if name != "more" && tileOn(name, c) {
				rest = append(rest, name)
			}
		}
	}
	for len(rest) < (Rows-1)*Cols-1 {
		rest = append(rest, "blank")
	}
	rest = append(rest, "more")
	for r := 1; r < Rows; r++ {
		g = append(g, rest[(r-1)*Cols:r*Cols])
	}
	return g
}

// toolOffKey stands in your own grid for a tool's key while the tool is off: it says so, and a press opens the
// settings file, where "tools" turns it on (the words match the apply key's "TURN ON IN SETTINGS").
func toolOffKey(tool string) Key {
	k := flatKey("gear", strings.ToUpper(tool)+" IS OFF", "TURN ON IN SETTINGS", face.Quiet, "tooloff:"+tool)
	if p := config.Path(); filepath.IsAbs(p) {
		if _, err := os.Stat(p); err == nil {
			k.Face.Kind, k.Face.Mark = face.Tile, face.MarkOut
			k.Tap = &Action{Kind: "file", Path: p, Label: "open the settings"}
		}
	}
	return k
}
