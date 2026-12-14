package render

import (
	"image/color"
	"strconv"
	"strings"

	"github.com/topazoo/deckd/internal/face"
)

// Keep the data in the face (including failure reasons and unavailable states).
// Only the home rendering is condensed. A press still sees the full, current target.
func (d *drawer) overview(k face.Key, ink color.NRGBA) bool {
	label := func(s string, col color.NRGBA) {
		d.label(s, 72, 124, 130, 34, 24, 700, col, true)
	}
	single := func(s string, col color.NRGBA) bool {
		if Advance(s, 24, 700) > 130 {
			return false
		}
		d.brand(k, 34, 12, 76, ink)
		label(s, col)
		return true
	}
	switch k.Icon {
	case "chats-circle":
		if k.Kind != face.Count || k.State == "Partial feed" {
			return false
		}
		if k.Name == "0" {
			ink = dusk
		}
		d.label(k.Name, 72, 84, 126, 84, 39, fontNumber, ink, true)
		label("Waiting", paper)
		return true
	case "agent-claude", "agent-codex":
		if k.Kind != face.Chat {
			return false
		}
		// The mark gives the provider. A short, complete phrase gives the
		// target, with no competing clock and no scrolling session title.
		topic := overviewTopic(k.Name, k.Head)
		if k.Lane == face.Stall || k.Lane == face.Decide || k.Lane == face.Notice {
			state := k.State
			if strings.HasPrefix(state, "LIMIT TILL ") {
				state = "Limit · " + strings.TrimPrefix(state, "LIMIT TILL ")
			}
			d.brand(k, 43, 7, 58, ink)
			d.label(topic, 72, 96, 130, 30, 24, 700, paper, true)
			d.label(state, 72, 128, 128, 25, 20, 700, ink, true)
			return true
		}
		if k.Lane == face.Turn {
			return single(topic, honey)
		}
		return single(topic, paper)
	case "gauge":
		if k.Kind != face.Meter || len(k.Bars) != 2 || k.Bars[0].Label != "Claude" || k.Bars[1].Label != "Codex" {
			return false
		}
		for i, b := range k.Bars {
			icon, col := "agent-claude", hex(0xffa581)
			if i == 1 {
				icon, col = "agent-codex", ice
			}
			y := float64(13 + i*43)
			d.brand(face.Key{Icon: icon}, 12, y, 34, col)
			if b.Warn {
				col = honey
			}
			if b.Pct >= 100 {
				col = coral
			}
			if b.Reading == "—" {
				col = dusk
			}
			d.label(b.Reading, 94, y+29, 80, 33, 27, 700, col, true)
		}
		label("Week used", paper)
		return true
	case "shortcuts":
		if k.State == "0 commands" || k.State == "0 cmds" {
			return single(k.Name, paper)
		}
	case "slack-logo":
		if k.Kind == face.Count {
			return single(k.Name+" "+k.State, ink)
		}
	case "users":
		if k.Name == "No meeting" && k.State == "Controls" {
			return single(k.Name, paper)
		}
	case "github-logo":
		if k.Badge == "" || k.Name != "GitHub" {
			return false
		}
		if _, err := strconv.Atoi(k.Badge); err != nil {
			return false
		}
		if k.State == k.Badge+" open" {
			return single(k.State, paper)
		}
		d.brand(k, 42, 7, 60, ink)
		d.label(k.Badge+" open", 72, 97, 130, 32, 23, 700, paper, true)
		d.label(k.State, 72, 129, 130, 26, 20, 700, ink, true)
		return true
	case "browsers":
		if len(k.Stack) > 0 {
			return single(k.State, paper)
		}
	case "sliders":
		if k.State == "Logs clear" {
			return single(k.Name, paper)
		}
	case "cloud":
		if n, ok := strings.CutSuffix(k.State, " active"); ok {
			return single("AWS "+n, paper)
		}
	case "docker":
		if strings.HasSuffix(k.State, " running") {
			return single(k.State, paper)
		}
	case "circuit":
		return single(k.Name, paper)
	}
	return false
}

// Keep whole words. Drop a generic leading verb when there is a subject
// after it. The complete names are available in the agent directory.
func overviewTopic(s, fallback string) string {
	words := strings.Fields(strings.NewReplacer("-", " ", "_", " ").Replace(s))
	if len(words) > 1 {
		switch strings.ToLower(words[0]) {
		case "build", "design", "create", "update", "fix", "review", "implement", "debug", "investigate", "add", "check", "audit":
			words = words[1:]
		}
	}
	out := ""
	for _, word := range words {
		next := strings.TrimSpace(out + " " + word)
		if Advance(next, 24, 700) > 130 {
			break
		}
		out = next
	}
	if out == "" {
		return fallback
	}
	return out
}
