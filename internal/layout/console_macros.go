package layout

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/dockerview"
	"github.com/topazoo/deckd/internal/engine/github"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/prinbox"
)

func init() {
	RegisterTile("consolemacros", one(macroOverview))
	RegisterPage("consolemacros", macroPage)
}

func focusTimer(in Input) Key {
	if in.Cfg == nil || in.Cfg.ConsoleTimer == "" {
		return Key{}
	}
	name := in.Cfg.ConsoleTimer
	ext, part, _ := strings.Cut(name, ":")
	if _, ok := in.Cfg.Extensions[ext]; !ok || part == "" {
		return Key{}
	}
	if t, ok := tile(name); ok {
		if rows := safeKeys(t, in, 1, name); len(rows) > 0 {
			return rows[0]
		}
	}
	return Key{}
}

// MacroState belongs to a single running deckd. The preview has its own clock.
const MacroStateKey = "consoleMacroState"

type MacroState struct {
	Minutes      int
	Until        time.Time
	Last, Result string
	FocusRef     string
	Failed       bool
}

func macroState(in Input) MacroState {
	s, _ := in.Ext[MacroStateKey].(MacroState)
	if s.Minutes == 0 {
		s.Minutes = 25
	}
	return s
}
func (s MacroState) remaining(now time.Time) string {
	n := int((s.Until.Sub(now) + time.Second - 1) / time.Second)
	return fmt.Sprintf("%02d:%02d", max(0, n/60), max(0, n%60))
}
func activeFocus(in Input, s MacroState) (Key, Key) {
	target := flatKey("git-pull-request", "In focus", firstNonEmpty(s.FocusRef, "Pull request"), face.Work, "macro:target")
	timer := macroHold("stop", MacroTarget{Clock: s.Until}, face.Key{Icon: "timer", Name: s.remaining(in.Now), State: "Hold to stop", Lane: face.Work})
	return target, timer
}

func macroOverview(in Input) Key {
	s := macroState(in)
	state, lane := "", face.Quiet
	if in.Now.Before(s.Until) {
		state, lane = "Focus "+s.remaining(in.Now), face.Work
	} else if s.Result == "Time up" {
		state, lane = "Time up", face.Turn
	}
	return hubKey("consolemacros", "shortcuts", "Macros", state, lane)
}

type macroRecipe struct{ name, icon, copy, open string }

var macroRecipes = map[string]macroRecipe{
	"ci":     {"Fix CI", "x-circle", "Fix prompt", "Checks"},
	"review": {"Review", "review-request", "Checklist", "PR diff"},
	"resume": {"Resume", "browsers", "PR brief", "PR tab"},
	"docker": {"Debug", "stack", "Log command", "Docker"},
	"focus":  {"Focus PR", "timer", "Work plan", "PR + timer"},
	"prep":   {"Call prep", "calendar-soon", "", "Calendar"},
	"stop":   {"End focus", "timer", "", ""},
}

// Targets are reconstructed from fresh data before dispatch. An action carries
// only a recipe name and opaque identity, never a command or a URL supplied by a key.
type MacroTarget struct {
	PR        prinbox.PR
	Tab       apps.Tab
	Container dockerview.Container
	Minutes   int
	Notes     string
	Clock     time.Time
}

func (m MacroTarget) id(recipe string) string {
	h := sha256.New()
	// Include the control state and exact tab URL, never the observation time.
	// The same fresh reading must not reset the hold guard.
	fmt.Fprintf(h, "%s|%#v|%q|%q|%#v|%d|%q|%d", recipe, m.PR, m.Tab.Ref(), m.Tab.URL, m.Container, m.Minutes, m.Notes, m.Clock.UnixNano())
	return fmt.Sprintf("%x", h.Sum(nil))
}

func (m MacroTarget) FocusRef() string {
	return inboxPRRefWidth(m.PR, 122)
}

func validMacroPR(p prinbox.PR) bool {
	owner, repo, _, ok := github.SplitKey(github.Key(p.Repo, p.Number))
	return ok && owner != "." && owner != ".." && repo != "." && repo != ".."
}

type macroData struct {
	ci, review, resume, focus, docker                           []MacroTarget
	failStatus, reviewStatus, tabStatus, prStatus, dockerStatus string
}

func (d macroData) list(recipe string) ([]MacroTarget, string) {
	switch recipe {
	case "ci":
		return d.ci, d.failStatus
	case "review":
		return d.review, d.reviewStatus
	case "resume":
		return d.resume, d.tabStatus
	case "docker":
		return d.docker, d.dockerStatus
	case "focus":
		return d.focus, d.prStatus
	}
	return nil, "Unavailable"
}
func macroInputs(in Input) macroData {
	var d macroData
	g, _ := in.Ext[prinbox.Key].(prinbox.Snapshot)
	d.failStatus, d.reviewStatus = inboxStatus(g.Authored, in.Now), inboxStatus(g.Reviews, in.Now)
	d.prStatus = d.failStatus
	_, ts, complete := browserInfo(in)
	if !complete || d.failStatus != "" || d.reviewStatus != "" {
		d.tabStatus = "Partial"
	}
	// Match exact PR path components. Ignore fragments for digest purposes,
	// but retain exact window, tab and URL for the Resume guard.
	tabs := map[string]apps.Tab{}
	for _, t := range ts {
		if !apps.GuardsTabURL(t.App) {
			continue
		}
		if _, _, _, ok := apps.ParseRef(t.Ref()); !ok {
			continue
		}
		root, _, _ := strings.Cut(t.URL, "?")
		root, _, _ = strings.Cut(root, "#")
		parts := strings.Split(strings.TrimPrefix(root, "https://github.com/"), "/")
		if len(parts) < 4 || parts[2] != "pull" || !strings.HasPrefix(root, "https://github.com/") {
			continue
		}
		url := "https://github.com/" + strings.Join(parts[:4], "/")
		if prev, ok := tabs[url]; !ok || t.Front && !prev.Front || t.Front == prev.Front && t.Seen.After(prev.Seen) {
			tabs[url] = t
		}
	}
	s := macroState(in)
	for i, l := range []prinbox.List{g.Authored, g.Reviews} {
		if !l.Fresh(in.Now) {
			continue
		}
		for _, p := range l.Rows {
			if !validMacroPR(p) {
				continue
			}
			m := MacroTarget{PR: p}
			if i == 0 {
				if p.Checks == "fail" {
					d.ci = append(d.ci, m)
				}
				if !in.Now.Before(s.Until) {
					d.focus = append(d.focus, MacroTarget{PR: p, Minutes: s.Minutes})
				}
			} else if !p.Draft {
				d.review = append(d.review, m)
			}
			if tab, ok := tabs[p.URL()]; ok {
				m.Tab = tab
				d.resume = append(d.resume, m)
				delete(tabs, p.URL())
			}
		}
	}
	if in.Now.Before(s.Until) {
		d.prStatus = "In focus"
	}
	v, status := dockerSnapshot(in)
	d.dockerStatus = status
	for _, c := range v.Rows {
		if c.LogsCommand() != "" {
			d.docker = append(d.docker, MacroTarget{Container: c})
		}
	}
	return d
}
func prepTarget(in Input) MacroTarget {
	if in.Apps.Granola.Installed {
		return MacroTarget{Notes: "Granola"}
	}
	return MacroTarget{Notes: "Notes"}
}
func ResolveMacro(in Input, recipe, id string) (MacroTarget, bool) {
	if _, ok := macroRecipes[recipe]; !ok || id == "" {
		return MacroTarget{}, false
	}
	switch recipe {
	case "prep":
		m := prepTarget(in)
		return m, m.id(recipe) == id
	case "stop":
		m := MacroTarget{Clock: macroState(in).Until}
		return m, in.Now.Before(m.Clock) && m.id(recipe) == id
	}
	rows, _ := macroInputs(in).list(recipe)
	for _, m := range rows {
		if m.id(recipe) == id {
			return m, true
		}
	}
	return MacroTarget{}, false
}

func macroCopy(icon, title, summary, id string, lines []string) Key {
	if len(lines) == 0 {
		k := flatKey(icon, title, summary, face.Quiet, "macro:"+id)
		k.Face.Dim = true
		return k
	}
	return Key{Face: face.Key{Kind: face.Tile, Icon: icon, Name: title, State: summary, Lane: face.Work}, Tap: &Action{Kind: "copy", Text: strings.Join(lines, "\n"), Label: title}, Ident: "macro:" + id}
}
func macroCount(recipe string, rows []MacroTarget, status string) string {
	if len(rows) == 0 && status != "" {
		return status
	}
	if status != "" {
		return itoa(len(rows)) + "+ found"
	}
	n := len(rows)
	switch recipe {
	case "ci":
		return itoa(n) + " failing"
	case "review":
		return itoa(n) + plural(n, " request", " requests")
	case "resume":
		return itoa(n) + plural(n, " PR tab", " PR tabs")
	case "docker":
		return itoa(n) + plural(n, " container", " containers")
	default:
		return itoa(n) + " open"
	}
}
func macroPickerLink(d macroData, recipe string) Key {
	r := macroRecipes[recipe]
	rows, status := d.list(recipe)
	count := macroCount(recipe, rows, status)
	if len(rows) == 0 {
		k := flatKey(r.icon, r.name, count, face.Quiet, "macro:empty:"+recipe)
		k.Face.Dim = true
		return k
	}
	k := hubKey("consolemacros", r.icon, r.name, count, face.Work)
	k.Tap.ID = recipe
	k.Ident += ":" + recipe
	return k
}
func macroHold(recipe string, m MacroTarget, f face.Key) Key {
	r := macroRecipes[recipe]
	f.Kind, f.HoldWord = face.Tile, "RUN"
	hint := []string{"COPY " + r.copy, "OPEN " + r.open, "HOLD 1S"}
	switch recipe {
	case "prep":
		hint = []string{"CALENDAR", "+ " + m.Notes, "NO RECORDING"}
	case "stop":
		hint = []string{"HOLD 1S", "STOP TIMER"}
	}
	id := m.id(recipe)
	return Key{Face: f, Tap: &Action{Kind: "say", Lines: hint}, Hold: &Action{Kind: "macro", Want: recipe, ID: id, Label: r.name}, HoldMs: int(DoHold.Milliseconds()), Ident: "macro:run:" + id}
}

func macroPicker(in Input, d macroData) (string, string, []Key) {
	recipe := in.View.ID
	if s := macroState(in); recipe == "focus" && in.Now.Before(s.Until) {
		target, timer := activeFocus(in, s)
		return "Focus PR", "Timer on", []Key{
			target, flatKey("clock-counter-clockwise", "Ends", s.Until.Local().Format("15:04"), face.Quiet, "macro:until"), timer,
		}
	}
	r := macroRecipes[recipe]
	rows, status := d.list(recipe)
	tip := "Pick below"
	if recipe == "focus" {
		tip = itoa(macroState(in).Minutes) + " min"
	}
	items := []Key{
		flatKey("copy", "1 Copy", r.copy, face.Quiet, "macro:step:copy"),
		flatKey("arrow-square-out", "2 Open", r.open, face.Quiet, "macro:step:open"),
		flatKey("timer", tip, "Hold 1s", face.Work, "macro:step:hold"),
	}
	// Build only visible target keys. Every page keeps all steps above
	// the choices, even deep in a long queue.
	summary := macroCount(recipe, rows, status)
	var nav []Key
	if len(rows) > N-5 {
		const per = N - 7
		count := (len(rows) + per - 1) / per
		page := max(0, min(in.View.Page, count-1))
		from := page * per
		rows = rows[from:min(from+per, len(rows))]
		for i, name := range []string{"Previous", "Next"} {
			dest := (page + 2*i - 1 + count) % count
			icon := []string{"caret-double-left", "caret-double-right"}[i]
			if count == 2 && i == 0 {
				continue
			}
			if i == 1 && dest == 0 {
				name, icon = "First", "caret-double-left"
			}
			if i == 0 && page == 0 {
				name = "Last"
			}
			nav = append(nav, Key{Ident: "page:consolemacros:" + itoa(i), Face: face.Key{Kind: face.Tile, Icon: icon, Name: name, State: fmt.Sprintf("%d of %d", dest+1, count), Lane: face.Quiet}, Tap: &Action{Kind: "page", Page: dest, Label: name}})
		}
	}
	labels := map[string]string{}
	if recipe == "docker" {
		v, _ := dockerSnapshot(in)
		labels = dockerLabels(v.Rows)
	}
	for _, m := range rows {
		var f face.Key
		if recipe == "docker" {
			c := m.Container
			state, lane := dockerState(c)
			ref := "#" + c.ID[:6]
			if len(c.Ports) > 0 {
				ref = "Port " + c.Ports[0].Host
			}
			f = face.Key{Icon: "stack", Name: labels[c.ID], Head: ref, State: state, Lane: lane}
		} else {
			f = inboxPRKey(m.PR, true).Face
			f.Head = inboxPRRefWidth(m.PR, 102)
			f.Mark = ""
		}
		items = append(items, macroHold(recipe, m, f))
	}
	if len(rows) == 0 {
		items = append(items, flatKey("warning", "No targets", firstNonEmpty(status, "Check again"), face.Quiet, "macro:gone"))
	}
	if len(nav) > 0 {
		for len(items) < N-2-len(nav) {
			items = append(items, blank())
		}
		items = append(items, nav...)
	}
	return r.name, summary, items
}

func macroPage(in Input) (string, string, []Key) {
	d := macroInputs(in)
	if in.View.ID != "" {
		return macroPicker(in, d)
	}
	s := macroState(in)
	items := []Key{macroPickerLink(d, "ci"), macroPickerLink(d, "review"), macroPickerLink(d, "resume")}
	for i, recipe := range []string{"ci", "review", "resume"} {
		rows, status := d.list(recipe)
		var lines []string
		for _, m := range rows {
			p := m.PR
			if recipe == "resume" {
				lines = append(lines, p.URL())
			} else {
				lines = append(lines, fmt.Sprintf("%s #%d · %s · %s", p.Repo, p.Number, firstNonEmpty(p.Checks, "unknown"), p.URL()))

			}
		}
		summary := macroCount(recipe, rows, status)
		if len(lines) > 0 {
			summary = itoa(len(lines)) + plural(len(lines), " link", " links")
		}
		items = append(items, macroCopy("copy", []string{"Copy CI", "Copy queue", "Copy tabs"}[i], summary, recipe, lines))
	}
	work, stack := briefKeys(in, d)
	items = append(items, work, stack, macroPickerLink(d, "docker"))
	prep := prepTarget(in)
	items = append(items, macroHold("prep", prep, face.Key{Icon: "calendar-soon", Name: "Call prep", State: "Hold 1s", Lane: face.Quiet}), macroPickerLink(d, "focus"))
	timer := Key{Ident: "macro:duration", Face: face.Key{Kind: face.Tile, Icon: "clock-counter-clockwise", Name: "Set timer", State: itoa(s.Minutes) + " min"}, Tap: &Action{Kind: "macroMinutes", Label: "change focus duration"}}
	if in.Now.Before(s.Until) {
		items[len(items)-1], timer = activeFocus(in, s)
	}
	lane := face.Quiet
	if s.Failed {
		lane = face.Warn
	} else if s.Result != "" {
		lane = face.OK
	}
	items = append(items, timer, flatKey("receipt", firstNonEmpty(s.Last, "Last run"), firstNonEmpty(s.Result, "None yet"), lane, "macro:last"))
	return "Macros", "Pick a task", items
}
