package layout

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/topazoo/deckd/internal/codexrecent"
	quota "github.com/topazoo/deckd/internal/codexusage/model"
	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/engine/model"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/logissues"
)

// The settings' grid remains authoritative. Every seat is independently movable.
func init() {
	for name, fn := range map[string]func(Input) Key{
		"consoleagents": agentOverview, "consoleclaude": claudeReturn, "consolecodex": codexReturn,
		"consolecommands": consoleCommands, "consoleusage": usageOverview, "consoleaws": consoleAWS,
		"consolebrowsers": browserOverview, "consoletools": consoleTools, "consolefun": funEntrance,
	} {
		RegisterTile(name, one(fn))
	}
	RegisterPage("consoleagents", agentDirectory)
	RegisterPage("consolecodex", codexDirectory)
	RegisterPage("consoleusage", quotaPage)
	RegisterPage("consolebrowsers", browserDirectory)
	RegisterPage("consoleissues", issueDirectory)
	RegisterPage("consolefeeds", feedDirectory)
}

func hubKey(view, icon, title, detail string, l face.Lane) Key {
	return Key{Ident: "hub:" + view, Face: face.Key{Kind: face.Tile, Icon: icon, Name: title, State: detail, Lane: l, Mark: face.MarkPage}, Tap: &Action{Kind: "view", View: view, Label: title}}
}
func nowKnown(in Input, source string) bool {
	r := in.Snap.Sources[source]
	return r.OK && !r.Stale && !r.At.IsZero() && !r.At.After(in.Now)
}
func transcriptCoverage(in Input) bool {
	if !nowKnown(in, "sessions") || !nowKnown(in, "transcripts") {
		return false
	}
	for _, s := range in.Snap.Sessions {
		if !s.Transcript {
			return false
		}
	}
	return true
}
func needsAnswer(in Input, s live.SessionSnap) bool {
	return s.Transcript && model.NeedsYou(s.Lane) && !in.Mem.setAside(s) && (!in.Mem.seen(s) || stillAsks(s))
}
func queueNumber(n int, complete bool) string {
	if complete {
		return itoa(n)
	}
	if n > 0 {
		return itoa(n) + "+"
	}
	return "—"
}
func agentOverview(in Input) Key {
	count, working := 0, 0
	for _, s := range in.Snap.Sessions {
		if needsAnswer(in, s) {
			count++
		}
		if s.Lane == model.LaneWork {
			working++
		}
	}
	current := transcriptCoverage(in)
	k := hubKey("consoleagents", "chats-circle", "Waiting", fmt.Sprintf("Claude · %d busy", working), face.Quiet)
	k.Face.Kind = face.Count
	k.Face.Name = queueNumber(count, current)
	k.Face.Lines = []string{"Waiting"}
	if !current {
		k.Face.State = "Partial feed"
	} else if working == 0 {
		k.Face.State = fmt.Sprintf("%d Claude", len(in.Snap.Sessions))
	}
	if count > 0 {
		k.Face.Lane = face.Turn
	} else if working > 0 {
		k.Face.Lane = face.Work
	}
	return k
}
func activeChats(in Input) []live.SessionSnap {
	ss := append([]live.SessionSnap(nil), in.Snap.Sessions...)
	sort.SliceStable(ss, func(i, j int) bool {
		a, b := ss[i], ss[j]
		if needsAnswer(in, a) != needsAnswer(in, b) {
			return needsAnswer(in, a)
		}
		if a.Since.Equal(b.Since) {
			return a.ID < b.ID
		}
		return a.Since.After(b.Since)
	})
	return ss
}
func claudeReturn(in Input) Key {
	if nowKnown(in, "sessions") {
		for _, s := range activeChats(in) {
			k := tabKey(in, s, DisplayName(s))
			if k.Tap == nil {
				continue
			}
			k.Face.Icon = "agent-claude"
			k.Face.Age = Age(max(0, in.Now.Sub(s.Since)))
			k.Face.Head = "Claude"
			return k
		}
	}
	k := newChatKey(in)
	k.Face.Icon = "agent-claude"
	k.Face.Name = "New Claude"
	k.Face.State = "Pick folder"
	return k
}
func codexList(in Input) []Key {
	r, _ := in.Ext[codexrecent.ExtKey].(codexrecent.Snapshot)
	if !r.Current(in.Now) {
		return nil
	}
	var items []Key
	seen := map[string]int{}
	for _, t := range r.Rows {
		seen[firstNonEmpty(t.Name, t.Project)]++
	}
	for _, t := range r.Rows {
		name := firstNonEmpty(t.Name, t.Project, "Codex")
		age := Age(max(0, in.Now.Sub(t.At)))
		if seen[name] > 1 && len(t.ID) > 4 {
			age += " · " + t.ID[len(t.ID)-4:]
		}
		items = append(items, Key{Face: face.Key{Kind: face.Chat, Icon: "agent-codex", Head: "Codex", Name: name, State: age, Mark: face.MarkOut, Lane: face.Quiet}, Tap: &Action{Kind: "codex-recent", ID: t.ID, Label: "open recent Codex chat"}, Ident: "cx:" + t.ID})
	}
	return items
}
func codexReturn(in Input) Key {
	if cs := codexList(in); len(cs) > 0 {
		return cs[0]
	}
	return hubKey("consolecodex", "agent-codex", "Codex", "Recent chats", face.Quiet)
}
func codexDirectory(in Input) (string, string, []Key) {
	cs := codexList(in)
	r, _ := in.Ext[codexrecent.ExtKey].(codexrecent.Snapshot)
	if len(cs) == 0 {
		return "Codex", firstNonEmpty(r.Status, "No index"), []Key{flatKey("agent-codex", "No recent list", "Editor chats", face.Quiet, "cx:empty")}
	}
	return "Codex", "Recent first", cs
}
func agentDirectory(in Input) (string, string, []Key) {
	var items []Key
	for _, s := range activeChats(in) {
		if needsAnswer(in, s) {
			items = append(items, chatKey(in, s, DisplayName(s)))
		}
	}
	status := queueNumber(len(items), transcriptCoverage(in)) + " waiting"
	nav := []Key{newChatKey(in), allChatsKey(in), hubKey("consolecodex", "agent-codex", "Codex", fmt.Sprintf("%d recent", len(codexList(in))), face.Quiet)}
	nav[1].Face.Kind = face.Tile
	nav[1].Face.Name = "All Claude"
	nav[1].Face.Lines = nil
	nav[1].Face.State = fmt.Sprintf("%d open", len(in.Snap.Sessions))
	if len(codexList(in)) == 0 {
		nav[2].Face.State = "Recent chats"
	}
	if !nowKnown(in, "sessions") {
		nav[1].Face.State = "Checking"
	}
	items = append(nav, items...)
	for _, s := range activeChats(in) {
		if !needsAnswer(in, s) {
			items = append(items, chatKey(in, s, DisplayName(s)))
		}
	}
	return "Agents", status, items
}
func consoleCommands(in Input) Key {
	k := commandsKey(in)
	n := 0
	for _, c := range commandsOf(in) {
		n += keysOf(c)
	}
	k.Face.Name = queueNumber(n, transcriptCoverage(in))
	k.Face.Icon = "terminal"
	k.Face.Dim = false
	k.Face.Mark = face.MarkPage
	k.Face.Lines = []string{"Commands"}
	if !transcriptCoverage(in) {
		k.Face.State = "Partial feed"
	} else {
		k.Face.State = itoa(len(plansOf(in))) + plural(len(plansOf(in)), " plan", " plans")
		if !atlantisOn(in) {
			k.Face.State = "From chats"
		}
	}
	k.Tap = &Action{Kind: "view", View: "commands", Label: "commands"}
	return k
}

type quotaItem struct {
	label   string
	pct     int
	reset   time.Time
	current bool
}

func quotas(in Input) []quotaItem {
	u := in.Snap.Usage
	v, _ := in.Ext["codexUsage"].(quota.Snapshot)
	rows := []quotaItem{{label: "Claude"}, {label: "Codex"}, {label: "Claude 5h"}, {label: "Codex 5h"}}
	if u != nil {
		fresh := nowKnown(in, "usage") && !u.At.After(in.Now) && !u.At.IsZero() && in.Now.Sub(u.At) <= 20*time.Minute
		rows[0] = quotaItem{"Claude", u.Pct, u.ResetsAt, fresh && !u.NoWeek && u.ResetsAt.After(in.Now)}
		if u.Five != nil {
			rows[2] = quotaItem{"Claude 5h", *u.Five, u.FiveResetsAt, fresh && u.FiveResetsAt.After(in.Now)}
		}
	}
	for i, w := range []*quota.Window{v.Week, v.Five} {
		if w != nil {
			j := 1 + 2*i
			rows[j].pct = int(math.Round(w.Used))
			rows[j].reset = w.ResetsAt
			rows[j].current = v.WindowState(w, in.Now) == "current"
		}
	}
	return rows
}
func usageOverview(in Input) Key {
	k := hubKey("consoleusage", "gauge", "Week used", "", face.Quiet)
	k.Face.Kind = face.Meter
	for _, w := range quotas(in)[:2] {
		b := face.Bar{Label: w.label, Reading: "—"}
		if w.current {
			b.Pct = w.pct
			b.Reading = itoa(w.pct) + "%"
			b.Warn = w.pct >= 80
		}
		k.Face.Bars = append(k.Face.Bars, b)
	}
	return k
}

// Both limits use the same columns. Never show a stale percentage, even
// when a feed still has a previous report with a future reset time.
func quotaPage(in Input) (string, string, []Key) {
	rows := quotas(in)
	cx, _ := in.Ext["codexUsage"].(quota.Snapshot)
	var clAt time.Time
	if in.Snap.Usage != nil {
		clAt = in.Snap.Usage.At
	}
	report := func(name, icon string, at time.Time, valid bool) Key {
		status := "No report"
		lane := face.Quiet
		if !at.IsZero() {
			if valid {
				status = Age(in.Now.Sub(at))
				if status != "now" {
					status += " ago"
				}
			} else {
				status = "Stale"
				lane = face.Warn
			}
		}
		k := flatKey(icon, name, status, lane, "report:"+name)
		if name == "Claude" && in.Cfg.UsageURL != "" {
			k.Face.Kind = face.Tile
			k.Tap = &Action{Kind: "url", URL: in.Cfg.UsageURL, Label: "Claude usage"}
		}
		return k
	}
	total := 0
	for _, w := range rows {
		if w.current {
			total++
		}
	}
	summary := flatKey("gauge", "Limits", itoa(total)+" of 4 read", face.Quiet, "limit:read")
	if u := in.Snap.Usage; u != nil && nowKnown(in, "usage") && !u.At.IsZero() && !u.At.After(in.Now) && in.Now.Sub(u.At) <= 20*time.Minute {
		if u.Spend != nil && (u.Spend.ResetsAt.IsZero() || u.Spend.ResetsAt.After(in.Now)) {
			summary.Face.Name, summary.Face.State = "Spend", itoa(u.Spend.Pct)+"% used"
		} else if u.Extra {
			summary.Face.Name, summary.Face.State = "Extra use", "Enabled"
		}
	}
	out := []Key{report("Claude", "agent-claude", clAt, rows[0].current || rows[2].current), report("Codex", "agent-codex", cx.At, rows[1].current || rows[3].current), summary}
	for i, span := range []string{"Weekly", "5 hours"} {
		out = append(out, titleKey(span, "Used"))
		for j, name := range []string{"Claude", "Codex"} {
			w := rows[2*i+j]
			k := flatKey([]string{"agent-claude", "agent-codex"}[j], name, "No report", face.Quiet, "limit:"+w.label)
			reset := flatKey("clock-counter-clockwise", "Resets", "Unknown", face.Quiet, "reset:"+w.label)
			if w.current {
				k.Face.Pct = &w.pct
				k.Face.State = itoa(w.pct) + "%"
				if w.pct >= 100 {
					k.Face.Lane = face.Stall
				} else if w.pct >= 80 {
					k.Face.Lane = face.Warn
				}
				remaining := w.reset.Sub(in.Now)
				reset.Face.Name = "In " + Age(remaining)
				if remaining < time.Minute {
					reset.Face.Name = "< 1 min"
				} else if remaining >= time.Hour && remaining < 48*time.Hour {
					reset.Face.Name = "In " + itoa(int(remaining.Round(time.Hour)/time.Hour)) + "h"
				}
				reset.Face.State = w.reset.Local().Format("Mon 3:04pm")
			} else if !w.reset.IsZero() {
				k.Face.State = "Stale"
				if !w.reset.After(in.Now) {
					k.Face.State = "Reset passed"
				}
			}
			out = append(out, k, reset)
		}
	}
	return "Usage", "Report age", out
}

func consoleTools(in Input) Key {
	label := "Logs unread"
	lane := face.Quiet
	if v, ok := in.Ext["actionIssues"].(logissues.Snapshot); ok {
		switch {
		case len(v.Rows) > 0:
			label = itoa(len(v.Rows)) + plural(len(v.Rows), " issue", " issues")
			lane = face.Stall
		case v.Status == "":
			label = "Logs clear"
		default:
			label = v.Status
		}
	}
	if settingsProblem() != "" {
		lane = face.Stall
		label = "Settings error"
	} else if lane != face.Stall && in.Auto.On {
		label = "Auto on"
		lane = face.Work
	} else if lane != face.Stall && awakeNow(in) {
		label = "Till " + clock(in.AwakeUntil)
		lane = face.Work
	}
	return hubKey("consolesystem", "sliders", "Tools", label, lane)
}
func issueDirectory(in Input) (string, string, []Key) {
	v, ok := in.Ext["actionIssues"].(logissues.Snapshot)
	var items []Key
	for _, i := range v.Rows {
		items = append(items, Key{Ident: "log:" + i.ID, Face: face.Key{Kind: face.Tile, Icon: "warning", Name: i.Action, State: i.Reason, Lane: face.Stall, Mark: face.MarkOut, Head: i.At.Format("15:04")}, Tap: &Action{Kind: "file", Path: i.Path, Label: "open affected log"}})
	}
	for _, f := range v.Files {
		k := flatKey("receipt", f.Label, firstNonEmpty(f.Status, "Open log"), face.Quiet, "file:"+f.Label)
		if f.Status == "" || f.Status == "PARTIAL" {
			k.Face.Kind = face.Tile
			k.Face.Mark = face.MarkOut
			k.Tap = &Action{Kind: "file", Path: f.Path, Label: "open " + f.Label}
		}
		items = append(items, k)
	}
	if !ok || v.Status != "" {
		items = append(items, flatKey("warning", "Coverage", firstNonEmpty(v.Status, "Unavailable"), face.Warn, "log:status"))
	} else if len(v.Rows) == 0 {
		items = append(items, flatKey("check-circle", "No faults", "Last 30 min", face.OK, "log:clear"))
	}
	return "Deck logs", "Last 30 min", items
}
func consoleSystemPage(in Input) [N]Key {
	awake := awakeKey(in)
	awake.Face.Name = "Stay awake"
	awake.Face.State = "Hold · " + itoa(in.Cfg.KeepAwakeHours()) + "h"
	if awakeNow(in) {
		awake.Face.Name = "Till " + clock(in.AwakeUntil)
		awake.Face.State = "Hold to stop"
	}
	auto, ok := autoKey(in)
	if !ok {
		auto = hubKey("autoapprove", "shield-check", "Auto approve", "Not set up", face.Quiet)
	} else {
		auto.Face.Name = "Auto approve"
		auto.Face.State = in.Auto.Name + " · Off"
		if in.Auto.On {
			auto.Face.State = "Till " + clock(in.Auto.Until)
		}
	}
	logs := consoleTools(in)
	logs.Face.Name = "Logs"
	logs.Face.Icon = "logbook"
	logs.Ident = "tools:logs"
	logs.Tap = &Action{Kind: "view", View: "consoleissues", Label: "deck logs"}
	if v, ok := in.Ext["actionIssues"].(logissues.Snapshot); ok && len(v.Rows) == 0 {
		logs.Face.State = firstNonEmpty(v.Status, "Clear · 30m")
		logs.Face.Lane = face.Quiet
	}
	audio := hubKey("consoleaudio", "input-settings", "Mac audio", outputLabel(in), face.Quiet)
	if audioFresh(in) && in.Apps.MacMic.OutputMute == "on" {
		audio.Face.Lane = face.Turn
	}
	profile := previousProfileKey()
	profile.Face.Name, profile.Face.State = "Prev profile", "Hold 1s"
	settings, ok := settingsKey(in)
	if !ok {
		settings = flatKey("gear", "Settings", "No file", face.Quiet, "tools:missing")
	} else {
		settings.Face.Name = "Settings"
		settings.Face.State = "Open file"
		if settings.Face.Lane == face.Stall {
			settings.Face.State = "File error"
		}
	}
	_, detail, _ := feedDirectory(in)
	feeds := hubKey("consolefeeds", "broadcast", "Feeds", detail, face.Quiet)
	// The first ten positions are stable, including with extensions disabled.
	items := []Key{homeModeKey(in.Mem != nil && in.Mem.ReducedHome), awake, auto,
		logs, audio, hubKey("frames", "gauge", "Frame rate", itoa(in.Cfg.Frames())+" fps", face.Quiet), settings, feeds,
		consoleCommands(in)}
	if atlantisOn(in) {
		if transcriptCoverage(in) {
			items[len(items)-1].Face.State = ""
		}
		k := plansKey(in)
		k.Tap = &Action{Kind: "view", View: "plans", Label: "plans"}
		k.Face.Icon, k.Face.Dim, k.Face.Mark = "stack", false, face.MarkPage
		k.Face.Lines = []string{plural(len(plansOf(in)), "Plan", "Plans")}
		if k.Face.State != "" {
			k.Face.State = strings.ToLower(k.Face.State)
		}
		items = append(items, k)
	}
	if f := focusTimer(in); f.Tap != nil {
		if f.Face.Name == "FOCUS" {
			f.Face.Name = "Focus"
		}
		if n, ok := strings.CutPrefix(f.Face.State, "TAP FOR "); ok && strings.HasSuffix(n, " MIN") {
			f.Face.State = "Tap · " + strings.TrimSuffix(n, " MIN") + "m"
		}
		items = append(items, f)
	}
	if extras := consoleExtras(in); len(extras) > 0 && len(items) < N-4 {
		items = append(items, hubKey("more", "stack", "Extras", itoa(len(extras))+plural(len(extras), " key", " keys"), face.Quiet))
	}
	items = append(items, easelMenuKey(in))
	return listPage(in, "Tools", "This Mac", items, &profile)
}
func consoleFinish(in Input, keys *[N]Key) {
	if in.View.Name != "home" && in.View.Name != "" && keys[0].Ident == "back" {
		keys[0].Hold = &Action{Kind: "home", Label: "Home"}
		keys[0].HoldMs = int(DoHold.Milliseconds())
		keys[0].Face.HoldWord = "HOME"
		keys[0].Face.Name = "Back"
		keys[0].Face.State = "Hold · Home"
	}
	consoleBackdrop(in, keys)
	for i := range keys {
		k := &keys[i]
		if k.Tap != nil && k.Tap.Kind == "macMic" {
			if k.Tap.InputTarget == "" {
				*k = macControl(in)
			}
		}
		f := &k.Face
		if k.Ident == "hub:consoledocker" {
			f.Icon = "docker"
		}

		if f.Icon == "skyline" {
			f.Console = true
			continue
		}
		if f.Kind == face.Blank || f.Kind == face.Picture || f.Kind == face.Levels {
			continue
		}
		f.Console = true
		f.HoldHint = k.Hold != nil
		if in.View.Name == "home" || in.View.Name == "" {
			f.Overview = strings.HasPrefix(k.Ident, "hub:console") || k.Ident == "call:consolemeeting" ||
				f.Kind == face.Chat && (f.Icon == "agent-codex" || f.Icon == "agent-claude") ||
				strings.HasPrefix(k.Ident, "mic:") || strings.HasPrefix(k.Ident, "call:mic:") || strings.HasPrefix(k.Ident, "call:cam:")
		}
		if in.View.Name != "" && in.View.Name != "home" {
			compactConsoleKey(k)
		}
		if f.Kind == face.Chat && f.Icon == "" {
			f.Icon = "agent-claude"
			f.Head = "Claude"
		}
		if f.Dock {
			f.Anim = ""
			f.Fps = 0
			continue
		}
		if f.Icon == "github-logo" && k.Tap != nil && k.Tap.View == "consolegithub" && !in.Cfg.ConsoleStill {
			f.Anim = "orbit"
			f.Fps = min(in.Cfg.Frames(), 20)
		}
		if strings.HasPrefix(k.Ident, "hub:") && f.Lane == face.Stall && !in.Cfg.ConsoleStill && f.Anim == "" {
			f.Anim = "alert"
			f.Fps = min(8, in.Cfg.Frames())
		}
	}
}
