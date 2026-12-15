package layout

import (
	"fmt"
	"strings"

	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/prinbox"
)

// Briefs use counts and canonical links only. No browser titles or query
// strings, chat contents, credentials, or PR descriptions enter the clipboard.
func briefKeys(in Input, d macroData) (Key, Key) {
	g, _ := in.Ext[prinbox.Key].(prinbox.Snapshot)
	v, dockerStatus := dockerSnapshot(in)
	var standup, stack []string
	if dockerStatus == "" {
		running, faults, checked := dockerCounts(v)
		standup = append(standup, fmt.Sprintf("- Docker — %d running, %d faults, %d health reports", running, faults, checked))
		for _, c := range v.Rows {
			var ports []string
			for _, p := range c.Ports {
				ports = append(ports, p.Host+" → "+p.Target+"/"+p.Protocol)
			}
			state, _ := dockerState(c)
			list := strings.Join(ports, ", ")
			if list == "" {
				list = "no published ports"
			}
			stack = append(stack, fmt.Sprintf("- %s · %s · %s", c.Name, state, list))
		}
	}
	if nowKnown(in, "sessions") {
		standup = append(standup, fmt.Sprintf("- Claude — %d sessions", len(in.Snap.Sessions)))
	}
	if g.Authored.Fresh(in.Now) {
		standup = append(standup, fmt.Sprintf("- Open PRs — %s, failing CI — %s", queueNumber(len(g.Authored.Rows), !g.Authored.Partial), queueNumber(len(d.ci), !g.Authored.Partial)))
	}
	if g.Reviews.Fresh(in.Now) {
		standup = append(standup, "- Direct review requests — "+queueNumber(len(d.review), !g.Reviews.Partial))
	}
	for i, rows := range [][]MacroTarget{d.ci, d.review, d.resume} {
		if len(rows) == 0 {
			continue
		}
		standup = append(standup, "", []string{"### Failing checks", "### Reviews", "### Open in browser"}[i])
		for _, m := range rows[:min(len(rows), 5)] {
			standup = append(standup, "- "+m.PR.URL())
		}
		if len(rows) > 5 {
			standup = append(standup, "- "+itoa(len(rows)-5)+" more")
		}
	}
	state := "No readings"
	if len(standup) > 0 {
		state = "Copy brief"
		standup = append([]string{"## Current work · " + in.Now.Local().Format("Mon 15:04")}, standup...)
	}
	brief := macroCopy("receipt", "Standup", state, "standup", standup)
	if len(stack) == 0 {
		return brief, flatKey("stack", "Port map", firstNonEmpty(dockerStatus, "No containers"), face.Quiet, "macro:ports")
	}
	return brief, macroCopy("stack", "Port map", "Copy "+itoa(len(stack))+" rows", "ports", stack)
}
