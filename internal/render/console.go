package render

import (
	"github.com/topazoo/deckd/internal/face"
	"image/color"
	"math"
	"strconv"
	"strings"
)

var (
	paper = hex(0xfff7e6)
	ice   = hex(0x44edff)
	mint  = hex(0x75ecb0)
	dusk  = hex(0xacc5d8)
	coral = hex(0xff5663)
	honey = hex(0xffdf38)
	lilac = hex(0xbbabff)
)

func consoleMix(a, b color.NRGBA, t float64) color.NRGBA {
	lerp := func(x, y byte) byte { return byte(float64(x)*(1-t) + float64(y)*t + .5) }
	return color.NRGBA{R: lerp(a.R, b.R), G: lerp(a.G, b.G), B: lerp(a.B, b.B), A: 255}
}
func consoleInk(k face.Key) color.NRGBA {
	switch k.Lane {
	case face.Stall, face.Notice:
		return coral
	case face.Turn, face.Warn, face.Decide:
		return honey
	case face.OK:
		return mint
	case face.Work:
		return ice
	}
	switch k.Icon {
	case "agent-claude":
		return hex(0xffa078)
	case "shortcuts", "circuit", "sliders", "terminal", "terminal-window", "gear":
		return lilac
	case "coffee", "cloud", "hourglass-medium":
		return honey
	case "users", "calendar-day", "calendar-soon":
		return hex(0x95b5ff)
	}
	return ice
}
func (d *drawer) consolePanel(k face.Key, ink color.NRGBA) {
	base := hex(0x050914)
	top := .066
	if k.Dock {
		top = .08
	}
	if k.Kind == face.Flat {
		top = .04
	}
	if k.Lane == face.Stall || k.Lane == face.Turn || k.Lane == face.Decide {
		top = .16
	}
	if k.Lane == face.Stall || k.Lane == face.Notice {
		top = .27
	}
	if k.Anim == "alert" {
		top += .085 * math.Sin(2*math.Pi*k.Phase)
	}
	if k.Pressed {
		top = .52
	}
	d.gradient(consoleMix(base, ink, top), base)
	if k.Pressed {
		d.c.strokeLines([][][2]float64{{{6, 31}, {6, 7}, {30, 7}}, {{113, 137}, {138, 137}, {138, 113}}}, 5, paper)
	}
}
func trimWidth(s string, w, sz float64, font int) string {
	s = strings.TrimSpace(s)
	if Advance(s, sz, font) <= w {
		return s
	}
	rs := []rune(s)
	lo, hi := 0, len(rs)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if Advance(string(rs[:mid])+"…", sz, font) <= w {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	if lo == 0 {
		return ""
	}
	return strings.TrimSpace(string(rs[:lo])) + "…"
}
func (d *drawer) label(s string, x, y, width, sz, least float64, font int, c color.NRGBA, center bool) {
	if s == "" {
		return
	}
	for sz > least && Advance(s, sz, font) > width {
		sz--
	}
	s = trimWidth(s, width, sz, font)
	if center {
		x -= Advance(s, sz, font) / 2
	}
	d.c.text(s, x, y, sz, c, font, anchorStart)
}
func (d *drawer) blockLabel(s string, x, y, w, sz float64, rows int, c color.NRGBA, center bool) {
	if s == "" {
		return
	}
	s = strings.Join(strings.Fields(s), " ")
	if rows == 1 || Advance(s, sz, 700) <= w {
		d.label(s, x, y, w, sz, 20, 700, c, center)
		return
	}
	words := strings.Fields(s)
	if len(words) > 12 {
		words = words[:12]
	}
	ls, size, used, ok := Pack(words, []float64{sz, sz - 2, max(20, sz-4), 20}, 700, w)
	if !ok || len(ls) == 0 {
		d.label(s, x, y, w, sz, 20, 700, c, center)
		return
	}
	if used < len(words) {
		i := len(ls) - 1
		ls[i] = trimWidth(ls[i]+" "+strings.Join(words[used:], " "), w, size, 700)
	}
	for i, l := range ls {
		d.label(l, x, y+float64(i)*size-size*float64(len(ls)-1)/2, w, size, 20, 700, c, center)
	}
}
func (d *drawer) consoleKey(k face.Key) {
	ink := consoleInk(k)
	if k.StaleMin != nil {
		ink = dusk
		k.State = "Stale · " + strconv.Itoa(*k.StaleMin) + "m"
	}
	d.consolePanel(k, ink)
	if k.HoldFill > 0 {
		d.holdFrame(k, ink, paper)
		return
	}
	// Only the lead tile explains an idle or ambiguous meeting. A lock
	// in the action corner keeps the remaining seats visually predictable.
	if k.Kind == face.Flat && k.Dim && k.Icon != "" {
		d.brand(k, 48, 15, 48, dusk)
		d.c.scale(.55)
		d.c.icon("lock-key", 110, 9, 24, dusk)
		d.label(k.Name, 72, 96, 130, 29, 21, 700, dusk, true)
		d.label(k.State, 72, 131, 130, 24, 20, 700, dusk, true)
		return
	}
	if k.Kind == face.Flat && (k.State == "No meeting" || k.State == "Multiple calls") && k.Icon != "" {
		d.c.icon("lock-key", 109, 9, 24, dusk)
		d.brand(k, 42, 23, 60, dusk)
		d.c.scale(.67)
		d.label(k.Name, 72, 120, 128, 30, 21, 700, dusk, true)
		return
	}
	if k.Diagram != nil {
		d.easelCell(k)
		return
	}
	if k.Icon == "macro-hint" {
		for i, line := range k.Lines[:min(3, len(k.Lines))] {
			c := paper
			if i == 2 {
				c = ice
			}
			d.label(line, 72, 38+float64(i)*44, 132, 27, 18, 700, c, true)
		}
		return
	}
	if k.Icon == "easel-text" {
		c := paper
		if k.N == 0 {
			d.plate(9, 9, 28, 4, 2, ice)
		}
		for i, line := range k.Lines[:min(len(k.Lines), 4)] {
			d.label(line, 9, 40+float64(i)*30, 126, 24, 22, 700, c, false)
		}
		return
	}
	if k.Icon == "easel-sketch" {
		d.drawSketch(k)
		return
	}
	if k.Icon == "sky-choice" {
		d.skyChoice(k)
		return
	}
	if k.Icon == "skyline" || k.Icon == "scenery" {
		d.skyline(k)
		return
	}
	if k.Icon == "circuit-cell" {
		d.brand(k, 0, 0, 144, ink)
		return
	}
	if k.Kind == face.Tile && !k.HoldHint && k.StaleMin == nil && !inlineAnswer(k) {
		// These destinations need no second instruction. Readings, permission
		// errors, and hold hints always retain their dedicated status line.
		switch {
		case k.Icon == "calendar-day" && k.State == "Open agenda",
			k.Icon == "gear" && k.State == "Apps + access",
			k.Icon == "granola" && k.State == "Open notes",
			k.Icon == "hand-palm" && k.State == "Hand down",
			k.Icon == "meet" && k.State == "Open",
			k.Icon == "zoom" && k.State == "Open",
			k.Icon == "input-settings" && k.State == "Mac settings",
			k.Icon == "teams" && k.State == "Open",
			k.Icon == "copy" && k.State == "Copy only",
			k.Name == "Reset" && k.State == "This stage",
			k.Name == "Full city" && k.State == "Tap to return",
			k.Name == "Full deck" && k.State == "Tap to return",
			k.Name == "Refresh" && k.State == "Containers",
			k.Name == "Logs" && k.State == "Open log",
			k.Name == "Desktop" && k.State == "Open Docker",
			k.Name == "Open Slack" && k.State == "Open",
			k.State == "Mac access", k.State == "Open log":
			k.State = ""
		}
	}
	// Granola is using an input. This is a status lamp, not a level meter.
	if k.Rec {
		for j, height := range []float64{11, 21, 15} {
			d.plate(12+float64(j)*7, 46-height/2, 4, height, 2, mint)
		}
	}
	if k.HoldHint {
		y := 12.0
		d.plate(114, y, 17, 4, 2, ink)
		d.plate(114, y+7, 10, 4, 2, ink)
	}
	if k.Overview && k.StaleMin == nil && !inlineAnswer(k) && !k.HoldHint && d.overview(k, ink) {
		return
	}
	title, state := k.Name, k.State
	if k.Kind != face.Count && len(k.Lines) > 0 {
		title = strings.Join(k.Lines, " ")
	}
	if inlineAnswer(k) {
		state = answerWord(k)
		ink = mint
	}
	sub := ink
	if k.StateLane != "" {
		sub = consoleInk(face.Key{Lane: k.StateLane})
	} else if k.Lane == face.Quiet || k.Lane == face.None {
		sub = dusk
	}
	if inlineAnswer(k) {
		sub = mint
	}
	if k.Kind == face.Count && k.Icon == "slack-logo" {
		k.Badge = title
		title = "Slack"
		state = strings.ToUpper(state)
		k.Kind = face.Tile
	}
	switch {
	case k.Pct != nil && (k.Icon == "agent-codex" || k.Icon == "agent-claude") && !inlineAnswer(k):
		d.brand(k, 10, 12, 34, ink)
		d.label(title, 50, 39, 87, 25, 21, 700, paper, false)
		d.label(state, 72, 98, 130, 53, 39, fontNumber, ink, true)
		d.plate(10, 118, 124, 10, 5, hex(0x293148))
		if *k.Pct > 0 {
			d.plate(10, 118, 124*float64(min(*k.Pct, 100))/100, 10, 5, ink)
		}
	case k.Kind == face.Count:
		if k.Dim || title == "0" || title == "—" {
			ink = dusk
		}
		label := strings.Join(k.Lines, " ")
		if label == "" {
			label, state = state, ""
		}
		if state == "" {
			d.label(title, 72, 83, 129, 78, 38, fontNumber, ink, true)
			d.label(label, 72, 124, 131, 32, 22, 700, paper, true)
		} else {
			d.label(title, 72, 69, 128, 66, 36, fontNumber, ink, true)
			d.label(label, 72, 103, 130, 29, 22, 700, paper, true)
			d.label(state, 72, 132, 130, 24, 20, 700, sub, true)
		}
	case k.Kind == face.Chat || k.Head != "":
		// The first and last baselines each get the full key width. A repo
		// number or a failure state is more useful than a repeated arrow.
		headWidth := 126.0
		if k.HoldHint {
			headWidth = 102
		}
		if k.Kind == face.Chat {
			if k.Icon == "" {
				k.Icon = "bubble"
			}
			d.brand(k, 9, 6, 35, ink)
			age := k.Age
			if k.Icon == "agent-codex" {
				age, state = state, ""
			}
			if age == "" && k.Head != "Claude" && k.Head != "Codex" {
				age = k.Head
			}
			if age == "" {
				age = k.Head
			}
			d.label(age, 50, 33, headWidth-41, 24, 20, 700, ink, false)
		} else {
			d.label(k.Head, 9, 32, headWidth, 26, 22, 700, ink, false)
		}
		y := 81.0
		if state == "" {
			y = 95
		}
		d.blockLabel(title, 9, y, 126, 29, 2, paper, false)
		d.label(state, 9, 133, 126, 25, 21, 700, sub, false)
	case k.Kind == face.Meter && len(k.Bars) > 0 && len(k.Bars) <= 2:
		d.label(title, 10, 29, 104, 23, 17, 700, paper, false)
		for i, b := range k.Bars {
			y := 58 + float64(i)*41
			cc := ice
			if i == 0 {
				cc = hex(0xffa581)
			}
			if b.Warn {
				cc = honey
			}
			if b.Pct >= 100 {
				cc = coral
			}
			v := firstNonEmptyStr(b.Reading, strconv.Itoa(b.Pct)+"%")
			d.label(b.Label, 10, y, 70, 21, 16, 700, dusk, false)
			d.label(v, 109, y, 49, 21, 16, 700, cc, true)
			d.plate(10, y+8, 124, 7, 3.5, hex(0x2c4154))
			if b.Pct > 0 {
				d.plate(10, y+8, max(5, 124*float64(b.Pct)/100), 7, 3, cc)
			}
		}
		d.label(state, 72, 137, 126, 17, 15, 700, sub, true)
	case k.Kind == face.Flat && k.Title:
		d.plate(10, 12, 36, 5, 2, ice)
		d.blockLabel(title, 9, 64, 126, 32, 2, paper, false)
		d.blockLabel(state, 9, 118, 126, 24, 2, dusk, false)
	case k.Icon == "" && k.Image == "" && len(k.Stack) == 0:
		d.blockLabel(title, 72, 67, 128, 29, 2, paper, true)
		d.blockLabel(state, 72, 119, 128, 22, 2, sub, true)
	default:
		n := 60.0
		two := state != "" && Advance(title, 22, 700) > 128
		if two {
			n = 44
		}
		if state == "" {
			n = 73
		}
		if k.Badge != "" {
			n = 54
			dy := 14.0
			if two || len(k.Badge) > 3 {
				n = 42
				dy = 9
			}
			d.brand(k, 11, dy, n, ink)
			if two || len(k.Badge) > 3 {
				d.label(k.Badge, 96, 51, 76, 32, 19, fontNumber, ink, true)
			} else {
				d.label(k.Badge, 100, 65, 64, 41, 22, fontNumber, ink, true)
			}
		} else {
			d.brand(k, 72-n/2, 8, n, ink)
		}
		if state != "" {
			// Single-word labels take the full width. Long action names keep two lines.
			if two {
				d.blockLabel(title, 72, 87, 128, 24, 2, paper, true)
			} else {
				d.label(title, 72, 99, 128, 30, 22, 700, paper, true)
			}
			d.label(state, 72, 131, 129, 25, 19, 700, sub, true)
		} else {
			if Advance(title, 23, 700) <= 130 {
				d.label(title, 72, 119, 130, 31, 23, 700, paper, true)
			} else {
				d.blockLabel(title, 72, 113, 126, 25, 2, paper, true)
			}
		}
	}
}
