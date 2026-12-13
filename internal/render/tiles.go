package render

import (
	"image/color"
	"strconv"
	"strings"

	"github.com/topazoo/deckd/internal/face"
)

// The key styles of 2026-12-08, the pages-and-menus design: Tile, Chat, Count, Meter and Flat. Each is drawn
// full-bleed on the key (the device's own bezel rounds the corners). Geometry is the design mock's CSS turned into
// baselines: words in DIN Condensed Bold, numbers in DIN Alternate Bold, an icon above the words, the corner mark
// top right. The rules, each checked with first-time readers:
//   - a key that needs you is filled amber; broken is filled red; working is blue; done is green; a zero count is grey;
//   - a chevron in the corner opens a page of keys; an arrow opens something on the Mac;
//   - a key you only read (Flat) is text on black, with no box.

var (
	tInk      = hex(0xefe9de)
	tInkDark  = hex(0x1e1505) // everything on an amber key
	tBlue     = hex(0x8dbcff)
	tGreen    = hex(0x79d79a)
	tRedInk   = hex(0xff9d92)
	tAmber    = hex(0xf6c35e) // a warning's words on a grey key (the amber fill's top)
	chipRed   = hex(0x8e1c10) // a bad fact on an amber key: light words on this chip
	holdTrack = hex(0xc4862a) // the empty part of a hold's bar on amber
	tGrey     = hex(0x6c7078) // a zero count
	tGreyLine = hex(0xa6aab1) // a flat key's small line
	tFlat     = hex(0x000000) // the same black as an empty key: a label has no box
	tTrack    = hex(0x3a3b40)

	plainTop, plainBottom = hex(0x3a3d44), hex(0x26282d)
	litTop, litBottom     = hex(0xf6c35e), hex(0xe39b2b)
	badTop, badBottom     = hex(0x5a1c17), hex(0x3a100d)
)

// Widths text may take: words 4 px in from each side, the state line 2 px.
const (
	wordsW = 136.0
	stateW = 140.0
)

// tone is what a key's lane looks like in these styles.
type tone int

const (
	tonePlain  tone = iota
	toneLit         // needs you: amber fill
	toneWork        // working: blue accents
	toneGood        // done or passed: green accents
	toneBad         // broken, a press fixes it: red fill
	toneNotice      // nothing to press, worth knowing: red words, no fill
	toneWarn        // nothing to press, close to a limit: amber accents, no fill
)

func toneOf(l face.Lane) tone {
	switch l {
	case face.Turn, face.Decide:
		return toneLit
	case face.Work:
		return toneWork
	case face.OK:
		return toneGood
	case face.Stall:
		return toneBad
	case face.Notice:
		return toneNotice
	case face.Warn:
		return toneWarn
	}
	return tonePlain
}

// isTileKind reports whether a kind is one of the 2026-12-08 styles, or the dial drawn in them.
func isTileKind(k face.Kind) bool { return k >= face.Tile && k <= face.Flat || k == face.Dial }

// gradient fills the key top to bottom from one colour to another, as CSS linear-gradient(180deg) does.
func (d *drawer) gradient(top, bottom color.NRGBA) {
	for y := 0; y < keySize; y++ {
		t := (float64(y) + 0.5) / keySize
		mix := func(a, b uint8) uint8 { return uint8(float64(a) + (float64(b)-float64(a))*t + 0.5) }
		d.c.fillRect(0, float64(y), keySize, 1, color.NRGBA{R: mix(top.R, bottom.R), G: mix(top.G, bottom.G), B: mix(top.B, bottom.B), A: 0xff})
	}
}

// background paints a key's tone and returns the colours for its icon, its words and its state line.
func (d *drawer) background(t tone, flat bool) (iconCol, wordCol, stateCol color.NRGBA) {
	switch {
	case flat:
		d.c.fillRect(0, 0, keySize, keySize, tFlat)
	case t == toneLit:
		d.gradient(litTop, litBottom)
		return tInkDark, tInkDark, tInkDark
	case t == toneBad:
		d.gradient(badTop, badBottom)
		return tRedInk, tInk, tRedInk
	default:
		d.gradient(plainTop, plainBottom)
	}
	switch t {
	case toneWork:
		return tBlue, tInk, tBlue
	case toneGood:
		return tGreen, tGreen, tGreen
	case toneNotice:
		return tRedInk, tInk, tRedInk
	case toneWarn:
		return tAmber, tInk, tAmber
	}
	return tInk, tInk, tInk
}

// center draws one line centred on x = 72 with its baseline at y, if it fits in w; otherwise it records an overflow
// and draws nothing.
func (d *drawer) center(s string, y, size float64, col color.NRGBA, font int, w float64, where string) bool {
	adv := Advance(s, size, font)
	if adv > w {
		d.overflow(where, s, size, adv-w)
		return false
	}
	d.c.text(s, 72-adv/2, y, size, col, font, anchorStart)
	return true
}

// baseline is where a line's baseline falls when a block of lines at size, line-height lh (in ems), has its top at
// top: CSS's half-leading over DIN Condensed's ascent of 0.712 and descent of 0.288.
func baseline(top, size, lh float64, i int) float64 {
	return top + float64(i)*lh*size + (lh-1)/2*size + 0.712*size
}

// fitLines picks the lines for some words: the caller's own lines when given, else one line at one1 if it fits,
// else up to two lines at the first of two that holds them. ok is false when nothing fits; the caller records it.
func fitLines(words []string, given []string, one1 float64, two []float64, font int, w float64) (lines []string, size float64, ok bool) {
	if len(given) > 0 {
		cut := len(given) > 2 // a key holds two given lines: a third is left out, and that is an overflow, not a fit
		if cut {
			given = given[:2]
		}
		for _, sz := range append([]float64{map[bool]float64{true: one1, false: two[0]}[len(given) == 1]}, two...) {
			fit := true
			for _, l := range given {
				if Advance(l, sz, font) > w {
					fit = false
				}
			}
			if fit {
				return given, sz, !cut
			}
		}
		return given, two[len(two)-1], false
	}
	one := strings.Join(words, " ")
	if one == "" {
		return nil, 0, true
	}
	if Advance(one, one1, font) <= w {
		return []string{one}, one1, true
	}
	ls, sz, used, fits := Pack(words, two, font, w)
	if !fits || used < len(words) {
		return ls, sz, false
	}
	return ls, sz, true
}

func upperWords(s string) []string { return strings.Fields(strings.ToUpper(s)) }

func upperLines(ls []string) []string {
	out := make([]string, 0, len(ls))
	for _, l := range ls {
		if l = strings.TrimSpace(strings.ToUpper(l)); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// mark draws the corner mark: a chevron (opens a page of keys) or an arrow (opens something on the Mac).
func (d *drawer) mark(m string, col color.NRGBA) {
	col.A = 230 // opacity .9
	switch m {
	case face.MarkPage:
		d.c.icon("caret-right", 109, 7, 28, col)
	case face.MarkOut:
		d.c.icon("arrow-up-right", 109, 7, 28, col)
	}
}

// stateLine draws the bottom line of a Tile or Chat: 24 px, or 21 then 19 when it is long.
func (d *drawer) tileState(s string, col color.NRGBA) { d.tileStateUpTo(s, col, 24) }

// tileStateUpTo is tileState no larger than most px: under two lines of words it matches them, so three lines of
// equal weight (a plan's add, change and destroy counts) read as equals.
func (d *drawer) tileStateUpTo(s string, col color.NRGBA, most float64) {
	s = strings.ToUpper(strings.TrimSpace(s))
	if s == "" {
		return
	}
	for _, sz := range []float64{24, 21, 19} {
		if sz > most && sz != 19 {
			continue
		}
		if Advance(s, sz, fontLabel) <= stateW {
			d.c.text(s, 72-Advance(s, sz, fontLabel)/2, 144-9-sz+0.712*sz, sz, col, fontLabel, anchorStart)
			return
		}
	}
	d.overflow("state", s, 19, Advance(s, 19, fontLabel)-stateW)
}

// drawLines draws lines centred, line i on its own baseline.
func (d *drawer) drawLines(lines []string, ys []float64, size float64, col color.NRGBA, where string) {
	for i, l := range lines {
		if i < len(ys) {
			d.center(l, ys[i], size, col, fontLabel, wordsW, where)
		}
	}
}

// tile is a button: an icon, its words, and a state line that says why it matters now.
func (d *drawer) tile(k face.Key) {
	t := toneOf(k.Lane)
	iconCol, wordCol, stateCol := d.background(t, false)
	if t == tonePlain && !k.Dim {
		stateCol = laneInk(k.StateLane, stateCol)
	}
	if k.Quote {
		d.quoted(k.Name, wordCol)
		d.mark(k.Mark, wordCol)
		return
	}
	words, given := upperWords(k.Name), upperLines(k.Lines)
	if k.HoldFill > 0 { // the press answers: keep holding, letting go cancels, and a bar fills as the hold goes on
		d.holdFrame(k, iconCol, wordCol)
		return
	}
	hasState := strings.TrimSpace(k.State) != ""
	answering := inlineAnswer(k) // the check where the icon was, the word in green on the bottom line
	state := k.State
	if answering {
		hasState, state, stateCol = true, answerWord(k), answerInk(t, wordCol)
	}
	if k.Logo && (k.Icon != "" || k.Image != "") && !answering { // the picture large, one line of words under it
		d.logoTile(k, words, iconCol, wordCol)
		d.mark(k.Mark, wordCol)
		return
	}
	if k.Icon == "" && k.Image == "" && k.HoldFill == 0 && (len(words) > 0 || len(given) > 0) {
		d.wordsTile(words, given, k.State, hasState, wordCol, stateCol)
		d.mark(k.Mark, wordCol)
		return
	}
	if k.Icon != "" || k.Image != "" {
		x, y, s := 43.0, 16.0, 58.0
		if hasState {
			x, y, s = 49, 10, 46
		}
		switch {
		case answering && !k.AnswerPicture: // the key's own answer is its Image, drawn below
			d.answerCheck(x, y, s, answerProgress(k), answerInk(t, wordCol))
		case k.Image != "": // a picture stands where the icon would
			d.iconPicture(k, x, y, s)
		case !d.keyIcon(k, k.Icon, x, y, s, iconCol):
			d.overflow("icon", k.Icon, 0, 0)
		}
	}
	if hasState {
		lines, sz, ok := fitLines(words, given, 24, []float64{21, 19}, fontLabel, wordsW)
		if !ok {
			d.overflow("words", strings.Join(append(words, given...), " "), sz, 0)
		}
		switch len(lines) {
		case 1:
			d.drawLines(lines, []float64{144 - 39 - 0.95*sz + 0.687*sz}, sz, wordCol, "words")
		case 2:
			l2 := 144 - 38 - 0.95*sz + 0.687*sz
			d.drawLines(lines, []float64{l2 - 0.95*sz, l2}, sz, wordCol, "words")
		}
		most := 24.0
		if len(lines) == 2 {
			most = sz
		}
		d.tileStateUpTo(state, stateCol, most)
	} else {
		lines, sz, ok := fitLines(words, given, 27, []float64{24, 21}, fontLabel, wordsW)
		if !ok {
			d.overflow("words", strings.Join(append(words, given...), " "), sz, 0)
		}
		switch len(lines) {
		case 1:
			d.drawLines(lines, []float64{144 - 16 - 0.95*sz + 0.687*sz}, sz, wordCol, "words")
		case 2:
			l2 := 144 - 11 - 0.95*sz + 0.687*sz
			d.drawLines(lines, []float64{l2 - 0.95*sz, l2}, sz, wordCol, "words")
		}
	}
	d.mark(k.Mark, wordCol)
}

// laneInk is the colour a quiet tile's state line takes from its StateLane, as a count's does: one more thing the key
// says, in that lane's colour on a grey key (MORE's HOLD TO UNMUTE MIC in amber). It drew grey whatever StateLane said
// (2026-12-08). None keeps col.
func laneInk(l face.Lane, col color.NRGBA) color.NRGBA {
	switch l {
	case face.Stall, face.Notice:
		return tRedInk
	case face.Turn, face.Decide, face.Warn:
		return tAmber
	case face.Work:
		return tBlue
	case face.OK:
		return tGreen
	}
	return col
}

// LinkNameFits reports whether a button with no icon and a state line (a link a chat touched) shows name whole.
func LinkNameFits(name string) bool {
	_, _, ok := fitLines(upperWords(name), nil, 30, []float64{27, 24, 21}, fontLabel, wordsW)
	return ok
}

// wordsTile is a button with no icon (a docs page, a site): its words set as large as they fit and centred, on up to
// three lines, a little higher when a state line sits under them (then at most two lines, clear of the corner mark).
func (d *drawer) wordsTile(words, given []string, state string, hasState bool, wordCol, stateCol color.NRGBA) {
	if hasState {
		lines, sz, ok := fitLines(words, given, 30, []float64{27, 24, 21}, fontLabel, wordsW)
		if !ok {
			d.overflow("words", strings.Join(append(words, given...), " "), sz, 0)
		}
		top := 62 - float64(len(lines))*0.95*sz/2
		for i, l := range lines {
			d.center(l, baseline(top, sz, 0.95, i), sz, wordCol, fontLabel, wordsW, "words")
		}
		d.tileState(state, stateCol)
		return
	}
	lines, sz, lh := flatLines(words, given)
	if lines == nil {
		d.overflow("words", strings.Join(append(words, given...), " "), 19, 0)
	}
	top := 76 - float64(len(lines))*lh*sz/2
	for i, l := range lines {
		d.center(l, baseline(top, sz, lh, i), sz, wordCol, fontLabel, wordsW, "words")
	}
}

// holdFrame is a hold under way: the key's icon, KEEP HOLDING, a bar that fills left to right as the hold goes on,
// and LET GO = CANCEL. A bar, not a darker band rising behind the words: the band's hard edge looked like a
// drawing fault until the reader read the caption.
func (d *drawer) holdFrame(k face.Key, iconCol, wordCol color.NRGBA) {
	if w := strings.ToUpper(strings.TrimSpace(k.HoldWord)); w != "" {
		// what the hold does, on a key whose own words do not say it: one sentence, KEEP HOLDING TO SET ASIDE
		d.center("KEEP HOLDING", 40, 23, wordCol, fontLabel, wordsW, "words")
		d.center("TO "+w, 72, 23, wordCol, fontLabel, wordsW, "hold word")
	} else {
		if k.Icon != "" && !d.keyIcon(k, k.Icon, 54, 8, 36, iconCol) {
			d.overflow("icon", k.Icon, 0, 0)
		}
		d.center("KEEP HOLDING", 72, 23, wordCol, fontLabel, wordsW, "words")
	}
	var track path
	track.roundRect(14, 84, 116, 14, 7, 7, false)
	d.c.fill(&track, holdTrack)
	if w := 116 * min(max(k.HoldFill, 0), 1); w > 0 {
		r := 7.0
		if w < 2*r {
			r = w / 2
		}
		var bar path
		bar.roundRect(14, 84, w, 14, r, r, false)
		d.c.fill(&bar, wordCol)
	}
	d.center("LET GO = CANCEL", 144-11-19+0.712*19, 19, wordCol, fontLabel, stateW, "state")
}

// Words a chat's name drops when it needs two lines: they carry no meaning on a key.
var fillerWords = map[string]bool{"AND": true, "THE": true, "OF": true, "FOR": true, "A": true, "TO": true}

// chatLines fits a chat's name as the keys show names: capitals, hyphens and underscores as spaces. It is one line
// at 30 or 27 px when it fits, else two lines at 27, 25 or 22 px without filler words, else one line at 23 px; later
// words are dropped when even that does not hold them, and dropped reports it.
// ChatNameFits reports whether a chat key can show name whole, every word at a readable size.
func ChatNameFits(name string) bool {
	lines, _, dropped := chatLines(name)
	return len(lines) > 0 && !dropped
}

func chatLines(name string) (lines []string, size float64, dropped bool) {
	split := strings.FieldsFunc(strings.ToUpper(name), func(r rune) bool { return r == '-' || r == '_' || r == ' ' || r == '/' })
	if len(split) == 0 {
		return nil, 0, false
	}
	one := strings.Join(split, " ")
	for _, sz := range []float64{30, 27} {
		if Advance(one, sz, fontLabel) <= wordsW {
			return []string{one}, sz, false
		}
	}
	var words []string
	for _, w := range split {
		if !fillerWords[w] {
			words = append(words, w)
		}
	}
	if len(words) == 0 {
		words = split
	}
	if ls, sz, used, ok := Pack(words, []float64{27, 25, 22}, fontLabel, wordsW); ok && used == len(words) {
		return ls, sz, false
	}
	if Advance(one, 23, fontLabel) <= wordsW {
		return []string{one}, 23, false
	}
	ls, sz, used, ok := Pack(words, []float64{27, 25, 22}, fontLabel, wordsW)
	if !ok {
		return []string{words[0]}, 22, true
	}
	return ls, sz, used < len(words)
}

// chat is one Claude Code chat: the bubble (its kind follows the lane, or Icon when set) with a spark, how long at the top, the chat's
// own name large, and the state. With a Badge (a new chat in a folder) the badge replaces the spark and the name sits
// lower, as there is no state.
func (d *drawer) chat(k face.Key) {
	t := toneOf(k.Lane)
	iconCol, wordCol, stateCol := d.background(t, false)
	if k.HoldFill > 0 { // a held chat answers as a held tile does (it drew nothing: audit 2026-12-08)
		d.holdFrame(k, iconCol, wordCol)
		return
	}
	bubble := "chat-circle"
	switch k.Lane {
	case face.Turn, face.Decide:
		bubble = "chat-circle-text"
	case face.Work:
		bubble = "chat-circle-dots"
	}
	if k.Icon != "" { // a chat shown out of its lane (OPEN CHAT on a PR page) or a closed one
		bubble = k.Icon
	}
	answering := inlineAnswer(k) // the check where the bubble was, the word in green on the bottom line
	switch {
	case k.AnswerPicture && k.Image != "": // the key's own answer where the bubble was
		d.iconPicture(k, 10, 9, 30)
	case answering:
		d.answerCheck(10, 9, 30, answerProgress(k), answerInk(t, wordCol))
	case !d.c.icon(bubble, 10, 9, 30, iconCol):
		d.overflow("icon", bubble, 0, 0)
	}
	switch {
	case answering: // the check stands alone where the bubble and its spark were
	case k.Badge != "":
		if !d.c.icon(k.Badge, 32, 4, 18, iconCol) {
			d.overflow("icon", k.Badge, 0, 0)
		}
	default:
		d.c.icon("sparkle", 34, 5, 16, iconCol)
	}
	if age := strings.ToUpper(strings.TrimSpace(k.Age)); age != "" {
		ageCol := wordCol
		if t == toneWork {
			ageCol = stateCol
		}
		// between the bubble (to x 50) and the mark (from x 108)
		if adv := Advance(age, 23, fontLabel); adv <= 56 {
			d.c.text(age, 79-adv/2, 12+0.712*23, 23, ageCol, fontLabel, anchorStart)
		} else {
			d.overflow("age", age, 23, adv-56)
		}
	}
	lines, sz, dropped := chatLines(k.Name)
	if dropped {
		d.overflow("dropped words", k.Name, sz, 0)
	}
	mid := 74.0
	if strings.TrimSpace(k.State) == "" && !answering {
		mid = 84
	}
	top := mid - float64(len(lines))*0.95*sz/2
	for i, l := range lines {
		d.center(l, baseline(top, sz, 0.95, i), sz, wordCol, fontLabel, wordsW, "name")
	}
	st := strings.ToUpper(strings.TrimSpace(k.State))
	if answering {
		st, stateCol = answerWord(k), answerInk(t, wordCol)
	}
	if st != "" {
		for _, s := range []float64{26, 22, 19} {
			if adv := Advance(st, s, fontLabel); adv <= stateW {
				d.c.text(st, 72-adv/2, 144-9-s+0.712*s, s, stateCol, fontLabel, anchorStart)
				break
			} else if s == 19 {
				d.overflow("state", st, s, adv-stateW)
			}
		}
	}
	d.mark(firstMark(k.Mark, face.MarkOut), wordCol)
}

func firstMark(m, def string) string {
	if m == "" {
		return def
	}
	return m
}

// count is a number and what it counts. A zero is grey: nothing waits there.
func (d *drawer) count(k face.Key) {
	t := toneOf(k.Lane)
	// A grey zero with no mark does nothing, so it is drawn as a label is, with no box; a zero with a mark (0 PRS TO
	// MERGE, 2 OPEN) still opens its page and keeps its box.
	_, wordCol, stateCol := d.background(t, k.Dim && k.Mark == "")
	numCol := wordCol
	if t == toneWork {
		numCol = stateCol
	}
	if k.Dim {
		numCol, wordCol = tGrey, tGrey
	}
	num := strings.TrimSpace(k.Name)
	if given, small := upperLines(k.Lines), strings.ToUpper(strings.TrimSpace(k.State)); len(given) > 0 && small != "" {
		d.countWithLine(k, num, given, small, numCol, wordCol, stateCol)
		return
	}
	size, base := 64.0, 72.8
	if len([]rune(num)) >= 3 {
		size, base = 52, 68.5
	}
	d.center(num, base, size, numCol, fontNumber, wordsW, "number")
	words, given := upperWords(k.State), upperLines(k.Lines)
	lines, sz, ok := fitLines(words, given, 25, []float64{22, 20}, fontLabel, wordsW)
	if !ok {
		d.overflow("words", strings.Join(append(words, given...), " "), sz, 0)
	}
	switch len(lines) {
	case 1:
		d.drawLines(lines, []float64{144 - 14 - 0.95*sz + 0.687*sz}, sz, wordCol, "words")
	case 2:
		l2 := 144 - 10 - 0.95*sz + 0.687*sz
		d.drawLines(lines, []float64{l2 - 0.95*sz, l2}, sz, wordCol, "words")
	}
	mc := wordCol
	if k.Dim {
		mc = tInk
	}
	d.mark(k.Mark, mc)
}

// countWithLine is a count in three parts: the number, what it counts (Lines), and a small line under them (State)
// that says one more thing, in the StateLane colour when set ("1 FAILING" in red).
func (d *drawer) countWithLine(k face.Key, num string, given []string, small string, numCol, wordCol, stateCol color.NRGBA) {
	lines, sz, ok := fitLines(nil, given, 24, []float64{21, 19}, fontLabel, wordsW)
	if !ok {
		d.overflow("words", strings.Join(given, " "), sz, 0)
	}
	size, base, l1 := 56.0, 60.0, 92.0
	if len([]rune(num)) >= 3 {
		size, base = 46, 56
	}
	if len(lines) == 2 {
		size, base, l1 = 46, 50, 78
	}
	d.center(num, base, size, numCol, fontNumber, wordsW, "number")
	for i, l := range lines {
		d.center(l, l1+float64(i)*0.95*sz, sz, wordCol, fontLabel, wordsW, "words")
	}
	col := stateCol
	switch {
	case k.Dim && k.StateLane == face.None:
		col = tGrey
	case k.StateLane == face.Stall || k.StateLane == face.Notice:
		col = tRedInk
		if toneOf(k.Lane) == toneLit {
			// On amber: light words on a red chip. Dark red words on amber were the hardest line to read in rounds 5,
			// 6 and 7, at every darkness tried.
			for _, s := range []float64{20, 19, 17} {
				if adv := Advance(small, s, fontLabel); adv+14 <= 124 {
					y := 144 - 11 - s + 0.712*s
					var chip path
					chip.roundRect(72-adv/2-7, y-0.712*s-5, adv+14, 0.712*s+10, 5, 5, false)
					d.c.fill(&chip, chipRed)
					d.c.text(small, 72-adv/2, y, s, tInk, fontLabel, anchorStart)
					d.mark(k.Mark, wordCol)
					return
				}
			}
			d.overflow("state", small, 17, Advance(small, 17, fontLabel)+14-124)
			col = hex(0x5e0c05)
		}
	case k.StateLane == face.Work:
		col = tBlue
	case k.StateLane == face.OK:
		col = tGreen
	}
	for _, s := range []float64{21, 19} {
		if adv := Advance(small, s, fontLabel); adv <= stateW {
			d.c.text(small, 72-adv/2, 144-11-s+0.712*s, s, col, fontLabel, anchorStart)
			break
		} else if s == 19 {
			d.overflow("state", small, s, adv-stateW)
		}
	}
	mc := wordCol
	if k.Dim {
		mc = tInk
	}
	d.mark(k.Mark, mc)
}

// meter is a gauge: its title at the top left, the reading set large (the percent unless Reading says otherwise), a
// bar under it filled as far as Pct (a stretch sliding along it while Loading) and the bottom line; with Bars, rows
// (Claude use). The mark is the key's own: a meter opens nothing unless its key says so.
func (d *drawer) meter(k face.Key) {
	t := toneOf(k.Lane)
	accent, wordCol, _ := d.background(t, false)
	if k.HoldFill > 0 {
		d.holdFrame(k, accent, wordCol)
		return
	}
	if len(k.Bars) > 0 {
		d.meterBars(k, t, wordCol)
		return
	}
	v, has := gaugeValue(k)
	ink := gaugeInk(k, t, accent, v, has)
	titled := d.gaugeTitle(k.Name, k.Mark, wordCol)
	state := strings.TrimSpace(k.State) != ""
	// The reading and the bar move down into the room a missing title or bottom line leaves.
	readY, barY := 84.0, 97.0
	switch {
	case titled && !state:
		readY, barY = 88, 111
	case !titled && state:
		readY, barY = 70, 88
	case !titled && !state:
		readY, barY = 78, 100
	}
	if rd := gaugeReading(k); rd != "" {
		d.fitCenter(rd, readY, []float64{46, 40, 34, 28}, ink, fontNumber, wordsW, "reading")
	} else { // nothing to read (still loading): the bar alone, halfway between the title and the bottom line
		top, bottom := 14.0, 130.0
		if titled {
			top = 31
		}
		if state {
			bottom = 118
		}
		barY = (top+bottom)/2 - 4
	}
	d.gaugeBar(14, barY, 116, 8, k.Pct, k.Loading, k.SlidePhase, ink)
	d.bottomLine(k.State, wordCol)
	d.mark(k.Mark, wordCol)
}

// meterBars draws a Meter key as a title and one row per limit, at most two: the limit's name on the left, the share
// used (or the row's Reading) on the right, its bar under them; amber words and bar when near the limit. A small line
// at the bottom says when the nearer limit resets. Each limit keeps its place, so the key never swaps one number for
// another (readers asked whether 36% was used or left, and read the switch to the 5-hour limit as a jump).
func (d *drawer) meterBars(k face.Key, t tone, wordCol color.NRGBA) {
	d.gaugeTitle(k.Name, k.Mark, wordCol)
	bars := k.Bars
	if len(bars) > 2 {
		d.overflow("bars", strconv.Itoa(len(bars))+" bars", 0, 0)
		bars = bars[:2]
	}
	rows := []float64{62, 99}
	if len(bars) == 1 {
		rows = []float64{80}
	}
	for i, b := range bars {
		col := gaugeInk(k, t, tInk, float64(b.Pct)/100, true)
		if b.Warn {
			col = tAmber
		} else if c, ok := laneInkOf(b.Lane); ok && t != toneLit && t != toneBad {
			col = c
		}
		label, num := strings.ToUpper(strings.TrimSpace(b.Label)), strconv.Itoa(b.Pct)+"%"
		if r := strings.ToUpper(strings.TrimSpace(b.Reading)); r != "" {
			num = r
		}
		y, fit := rows[i], false
		for _, sz := range []float64{22, 21, 20, 19} {
			if Advance(label, sz, fontLabel)+8+Advance(num, sz, fontLabel) <= 116 {
				d.c.text(label, 14, y, sz, wordCol, fontLabel, anchorStart)
				d.c.text(num, 130, y, sz, col, fontLabel, anchorEnd)
				fit = true
				break
			}
		}
		if !fit {
			d.overflow("bar label", label+" "+num, 19, 0)
		}
		var track path
		track.roundRect(14, y+7, 116, 7, 3.5, 3.5, false)
		d.c.fill(&track, tTrack)
		if w := 116 * float64(min(max(b.Pct, 0), 100)) / 100; w > 0 {
			r := 3.5
			if w < 2*r {
				r = w / 2
			}
			var bar path
			bar.roundRect(14, y+7, w, 7, r, r, false)
			d.c.fill(&bar, col)
		}
	}
	d.bottomLine(k.State, wordCol)
	d.mark(k.Mark, wordCol)
}

// flat is information, not a button: words on black, an optional icon, a small line under them.
func (d *drawer) flat(k face.Key) {
	t := toneOf(k.Lane)
	iconCol, wordCol, _ := d.background(t, true)
	stateCol := tGreyLine
	if t == toneGood || t == toneWork || t == toneBad || t == toneNotice {
		stateCol = iconCol
	}
	words, given := upperWords(k.Name), upperLines(k.Lines)
	hasState := strings.TrimSpace(k.State) != ""
	state := strings.ToUpper(strings.TrimSpace(k.State))
	if k.Title {
		d.heading(words, given, state, wordCol)
		return
	}
	if k.Icon != "" {
		y := 18.0
		if hasState {
			y = 12
		}
		if !d.keyIcon(k, k.Icon, 49, y, 46, iconCol) {
			d.overflow("icon", k.Icon, 0, 0)
		}
		if hasState {
			lines, sz, ok := fitLines(words, given, 26, []float64{22, 20}, fontLabel, wordsW)
			if !ok {
				d.overflow("words", strings.Join(append(words, given...), " "), sz, 0)
			}
			if len(lines) > 0 {
				d.drawLines(lines[:1], []float64{144 - 42 - 0.95*sz + 0.687*sz}, sz, wordCol, "words")
			}
			if len(lines) > 1 { // one line fits between the icon and the state: the rest was left out unseen
				d.overflow("words", strings.Join(lines[1:], " "), sz, 0)
			}
			if Advance(state, 21, fontLabel) <= stateW {
				d.center(state, 109+0.712*21, 21, stateCol, fontLabel, stateW, "state")
			} else {
				d.center(state, 109+0.712*21, 19, stateCol, fontLabel, stateW, "state")
			}
			return
		}
		lines, sz, ok := fitLines(words, given, 24, []float64{24, 21}, fontLabel, wordsW)
		if !ok {
			d.overflow("words", strings.Join(append(words, given...), " "), sz, 0)
		}
		switch len(lines) {
		case 1:
			d.drawLines(lines, []float64{144 - 14 - 0.95*sz + 0.687*sz}, sz, wordCol, "words")
		case 2:
			l2 := 144 - 14 - 0.95*sz + 0.687*sz
			d.drawLines(lines, []float64{l2 - 0.95*sz, l2}, sz, wordCol, "words")
		}
		return
	}
	// No icon: the largest size that holds the words, on one or two lines; a long title (a PR's) may take three at
	// 19 px. The block is centred, a little higher when a small line sits under it.
	mid := 72.0
	if hasState {
		mid = 57.6
	}
	lines, sz, lh := flatLines(words, given)
	if lines == nil && len(words)+len(given) > 0 {
		d.overflow("words", strings.Join(append(words, given...), " "), 19, 0)
	}
	top := mid - float64(len(lines))*lh*sz/2
	for i, l := range lines {
		d.center(l, baseline(top, sz, lh, i), sz, wordCol, fontLabel, wordsW, "words")
	}
	if hasState {
		sz := 22.0
		for _, s := range []float64{22, 19, 17} {
			if sz = s; Advance(state, s, fontLabel) <= stateW {
				break
			}
		}
		d.center(state, 144-14-sz+0.712*sz, sz, stateCol, fontLabel, stateW, "state")
	}
}

// heading is a page's title: its words large, a short rule under them so it reads as a heading and not as a key to
// press, and a small line at the bottom in the words' colour (it was the rule's grey, the hardest text on the page to
// read, and on some pages the only word on how its keys work).
func (d *drawer) heading(words, given []string, state string, wordCol color.NRGBA) {
	lines, sz, lh := flatLines(words, given)
	if lines == nil && len(words)+len(given) > 0 {
		d.overflow("words", strings.Join(append(words, given...), " "), 19, 0)
	}
	block := float64(len(lines)) * lh * sz
	mid := 56.0
	if state == "" {
		mid = 64
	}
	top := mid - block/2
	for i, l := range lines {
		d.center(l, baseline(top, sz, lh, i), sz, wordCol, fontLabel, wordsW, "words")
	}
	rule := tGreyLine
	d.c.fillRect(44, top+block+9, 56, 3, rule)
	if state != "" {
		for _, s := range []float64{21, 19, 17} {
			if adv := Advance(state, s, fontLabel); adv <= stateW || s == 17 {
				d.center(state, 144-14-s+0.712*s, s, wordCol, fontLabel, stateW, "state")
				break
			}
		}
	}
}

// Fits reports whether s, in capitals, fits on one line of a key at px pixels: layout uses it to choose between a
// longer and a shorter way to say something before it draws.
func Fits(s string, px float64) bool {
	return Advance(strings.ToUpper(strings.TrimSpace(s)), px, fontLabel) <= stateW
}

// TileNameFits reports whether s fits a tile's name under its icon, above a state line: two lines at 19 px or larger,
// as the tile fits it.
func TileNameFits(s string) bool {
	_, _, ok := fitLines(upperWords(s), nil, 24, []float64{21, 19}, fontLabel, wordsW)
	return ok
}

// WordsTileFits reports whether s fits a tile with no icon above a state line, as a browser tab's key: one line at
// 30 px, else two at 21 px or larger, as the tile fits it.
func WordsTileFits(s string) bool {
	_, _, ok := fitLines(upperWords(s), nil, 30, []float64{27, 24, 21}, fontLabel, wordsW)
	return ok
}

// FlatFits reports whether words fit a flat key with no icon (up to three lines at 19 px or larger).
func FlatFits(s string) bool {
	lines, _, _ := flatLines(upperWords(s), nil)
	return lines != nil
}

// flatLines fits a flat key's words: one line at 30 or 27, two at 27, 24 or 21, then up to three at 21 or 19 with
// line-height 1.05. It returns nil when even that does not hold them.
func flatLines(words, given []string) (lines []string, size, lh float64) {
	if len(given) > 0 {
		lines, sz, ok := fitLines(nil, given, 30, []float64{27, 24, 21, 19}, fontLabel, wordsW)
		if !ok {
			return nil, 0, 0
		}
		return lines, sz, 0.95
	}
	one := strings.Join(words, " ")
	for _, sz := range []float64{30, 27} {
		if Advance(one, sz, fontLabel) <= wordsW {
			return []string{one}, sz, 0.95
		}
	}
	if ls, sz, used, ok := Pack(words, []float64{27, 24, 21}, fontLabel, wordsW); ok && used == len(words) {
		return ls, sz, 0.95
	}
	for _, sz := range []float64{21, 19} {
		if out := threeLines(words, sz); out != nil {
			return out, sz, 1.05
		}
	}
	return nil, 0, 0
}

// threeLines breaks words into at most three lines at sz, or returns nil.
func threeLines(words []string, sz float64) []string {
	var out []string
	cur := ""
	for _, w := range words {
		cand := strings.TrimSpace(cur + " " + w)
		if Advance(cand, sz, fontLabel) <= wordsW {
			cur = cand
			continue
		}
		if cur != "" {
			out = append(out, cur)
		}
		cur = w
		if Advance(w, sz, fontLabel) > wordsW || len(out) >= 3 {
			return nil
		}
	}
	if cur != "" {
		out = append(out, cur)
	}
	if len(out) > 3 {
		return nil
	}
	return out
}

// tileFlash shows what an action did, over the whole key: under way (a blue ring, the word), done (a green tick on
// black) or not done (a red key with the reason). The key's own name goes under the word.
func (d *drawer) tileFlash(k face.Key) {
	name := strings.ToUpper(strings.TrimSpace(firstNonEmptyStr(k.Subject, k.Name)))
	if k.Kind == face.Chat && k.Subject == "" { // the chat's name as its key showed it (chatLines)
		name = strings.NewReplacer("-", " ", "_", " ").Replace(name)
	}
	if name == "" && len(k.Lines) > 0 {
		name = strings.ToUpper(strings.Join(k.Lines, " "))
	}
	var icon string
	var bg tone
	var iconCol, wordCol, nameCol color.NRGBA
	flat := false
	switch {
	case k.FlashBusy:
		icon, bg, iconCol, wordCol, nameCol = "circle-notch", tonePlain, tBlue, tInk, tBlue
	case k.FlashOK:
		icon, bg, iconCol, wordCol, nameCol, flat = "check-circle", toneGood, tGreen, tGreen, tInk, true
	default:
		icon, bg, iconCol, wordCol, nameCol = "x-circle", toneBad, tRedInk, tInk, tRedInk
	}
	d.c.fillRect(0, 0, keySize, keySize, colBlack)
	d.background(bg, flat)
	if k.FlashBusy {
		d.keyIcon(k, icon, 49, 12, 46, iconCol) // the running circle turns while the key spins
	} else {
		d.c.icon(icon, 49, 12, 46, iconCol)
	}
	word := strings.ToUpper(strings.TrimSpace(k.Flash))
	lines, sz, ok := fitLines(strings.Fields(word), nil, 26, []float64{22, 20}, fontLabel, wordsW)
	if !ok {
		d.overflow("flash", word, sz, 0)
	}
	if len(lines) == 1 || name == "" {
		d.drawLines(lines[:min(len(lines), 1)], []float64{144 - 42 - 0.95*sz + 0.687*sz}, sz, wordCol, "flash")
	} else {
		l2 := 144 - 42 - 0.95*sz + 0.687*sz
		d.drawLines(lines, []float64{l2 - 0.95*sz, l2}, sz, wordCol, "flash")
	}
	if name != "" {
		for _, s := range []float64{21, 19, 17} {
			if Advance(name, s, fontLabel) <= stateW {
				d.center(name, 109+0.712*21, s, nameCol, fontLabel, stateW, "flash name")
				return
			}
		}
	}
}

// quoted draws a title in curly quotes, centred, on up to 3 lines at 21 px (19 when that is too much).
func (d *drawer) quoted(title string, col color.NRGBA) {
	words := strings.Fields(strings.ToUpper(strings.TrimSpace(title)))
	if len(words) == 0 {
		return
	}
	words[0] = "\u201c" + words[0]
	words[len(words)-1] += "\u201d"
	for _, sz := range []float64{21, 19} {
		var lines []string
		cur := ""
		fits := true
		for _, w := range words {
			cand := strings.TrimSpace(cur + " " + w)
			if Advance(cand, sz, fontLabel) <= 128 {
				cur = cand
				continue
			}
			if cur != "" {
				lines = append(lines, cur)
			}
			cur = w
			if Advance(w, sz, fontLabel) > 128 {
				fits = false
				break
			}
		}
		if cur != "" {
			lines = append(lines, cur)
		}
		if !fits || len(lines) > 3 {
			continue
		}
		top := 74 - float64(len(lines))*1.02*sz/2
		for i, l := range lines {
			d.center(l, baseline(top, sz, 1.02, i), sz, col, fontLabel, 128, "title")
		}
		return
	}
	d.overflow("title", title, 19, 0)
}

func firstNonEmptyStr(vs ...string) string {
	for _, v := range vs {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// logoSide is a logo key's picture: 96 px, two thirds of the key, and 48 device pixels on a Stream Deck MK.2.
const logoSide = 96.0

// logoTile draws a logo key: the picture (or icon) logoSide square near the top, the words as one line under it, on
// the lane's own background, so an amber key still says it needs you. Words that do not fit one line are left out
// and reported, as everywhere.
func (d *drawer) logoTile(k face.Key, words []string, iconCol, wordCol color.NRGBA) {
	x, y := (keySize-logoSide)/2, 10.0
	if len(words) == 0 {
		y = (keySize - logoSide) / 2
	}
	if k.Image != "" {
		d.iconPicture(k, x, y, logoSide)
	} else if !d.keyIcon(k, k.Icon, x, y, logoSide, iconCol) {
		d.overflow("icon", k.Icon, 0, 0)
	}
	if len(words) == 0 {
		return
	}
	one, sz := strings.Join(words, " "), 0.0
	for _, s := range []float64{21, 19, 17} {
		if Advance(one, s, fontLabel) <= wordsW {
			sz = s
			break
		}
	}
	if sz == 0 {
		d.overflow("words", one, 17, 0)
		return
	}
	d.drawLines([]string{one}, []float64{keySize - 12 - 0.95*sz + 0.687*sz}, sz, wordCol, "words")
}
