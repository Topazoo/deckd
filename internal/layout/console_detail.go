package layout

import (
	"strings"
	"time"

	"github.com/topazoo/deckd/internal/face"
)

// Only expose manual rereads for sources the action handler actually accepts.
// A failed read is distinct from waiting for a first report.
func feedDirectory(in Input) (string, string, []Key) {
	var items []Key
	current := 0
	for _, s := range []struct {
		id, name, icon string
		retry          bool
	}{
		{"sessions", "Sessions", "chats-circle", false},
		{"transcripts", "Chat logs", "logbook", false},
		{"agents", "Background", "agent-claude", true},
		{"github", "Chat PRs", "github-logo", true},
		{"usage", "Claude use", "gauge", false},
		{"focus", "Front app", "browsers", true},
		{"procs", "Processes", "terminal", false},
		{"sso", "SSO", "key", false},
	} {
		x, exists := in.Snap.Sources[s.id]
		if !exists {
			continue
		}
		label, lane := "Checking", face.Quiet
		switch {
		case x.Stale:
			label, lane = "Stale", face.Warn
		case !x.OK && (!x.At.IsZero() || x.Error != ""):
			label, lane = "Read failed", face.Stall
		case nowKnown(in, s.id):
			current++
			label, lane = "Just read", face.OK
			if elapsed := in.Now.Sub(x.At); elapsed >= time.Minute {
				label = Age(elapsed) + " ago"
			}
		}
		k := flatKey(s.icon, s.name, label, lane, "feed:"+s.id)
		if s.retry {
			k.Face.Kind = face.Tile
			k.Tap = &Action{Kind: "refresh", Text: s.id, Label: "recheck " + s.name}
		}
		items = append(items, k)
	}
	detail := "No reports"
	if len(items) > 0 {
		detail = itoa(current) + "/" + itoa(len(items)) + " fresh"
	}
	items = append([]Key{refreshSourcesKey()}, items...)
	if extras := consoleExtras(in); len(extras) > 0 && atlantisOn(in) && focusTimer(in).Tap != nil {
		items = append(items, hubKey("more", "stack", "Extras", itoa(len(extras))+" keys", face.Quiet))
	}
	return "Core feeds", detail, items
}

func refreshSourcesKey() Key {
	return Key{Ident: "tools:refresh", Face: face.Key{Kind: face.Tile, Icon: "clock-counter-clockwise", Name: "Refresh", State: "Apps + PRs", Lane: face.Quiet}, Tap: &Action{Kind: "refresh", Label: "refresh sources"}}

}

// Shorten fixed legends, preserving proper names, user settings, live states
// and the actual labels used by action guards.
func compactConsoleKey(k *Key) {
	f := &k.Face
	if f.Kind == face.Chat && f.Icon != "agent-codex" {
		f.Name = captionSpaces.Replace(f.Name)
		if strings.HasPrefix(f.State, "LIMIT TILL ") {
			f.State = "Limit · " + strings.TrimPrefix(f.State, "LIMIT TILL ")
		}
	}
	if f.Title {
		switch f.Name {
		case "ALL CHATS":
			f.Name = "All chats"
		case "CLOSED CHATS":
			f.Name = "Closed"
			f.State = "Tap to open"
		case "NEW CHAT":
			f.Name = "New chat"
			f.State = "Pick folder"
		case "MY PRS":
			f.Name = "My PRs"
		case "MEETINGS":
			f.Name = "Agenda"
			f.State = "Next 24h"
		case "COMMANDS":
			f.Name = "Commands"
			if f.State == "TAP: COPY. HOLD: RUN" {
				f.State = "Tap copy Hold run"
			}
		case "PLANS TO APPLY":
			f.Name = "Plans"
		case "CLAUDE ARTIFACTS":
			f.Name = "Artifacts"
		case "AUTO-APPROVE":
			f.Name = "Auto approve"
		}
		if strings.HasPrefix(f.Name, "AUTO-APPROVE ") {
			f.Name = "Auto approve"
			f.State = strings.TrimPrefix(k.Ident, "title:AUTO-APPROVE ") + " · " + f.State
		}
		return
	}
	switch k.Ident {
	case "auto:on":
		f.Name = "Enable " + strings.TrimSuffix(strings.TrimPrefix(f.Name, "TURN ON FOR "), " HOURS") + "h"
		f.State = "Hold 1s"
	case "auto:off":
		f.Name = "Turn off"
		f.State = "Hold 1s"
	case "gallery:previous":
		f.Name = "Previous"
	case "gallery:next":
		f.Name = "Next"
	}
	if k.Tap != nil && k.Tap.Kind == "view" {
		switch k.Tap.View {
		case "newchat":
			if f.Name == "NEW CHAT" {
				f.Name = "New chat"
			}
		case "closed":
			if f.Name == "CLOSED CHATS" {
				f.Name = "Closed"
			}
		case "docs":
			if f.Name == "DOCS" {
				f.Name = "Docs"
			}
		case "sites":
			if f.Name == "SITES" {
				f.Name = "Sites"
			}
		}
	}
}
