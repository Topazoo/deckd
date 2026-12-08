// Package label makes short session labels for a 144 px key, the way ui/label.mjs does: at most 2 lines, never cut
// mid-word, at least 25 px. Distinct makes the labels on one deck differ from each other.
//
// The text rules follow JavaScript exactly where they differ from Go: \s and \S mean JavaScript's white space set,
// \b and \w are ASCII, case-insensitive parts match ASCII letters only, and lower case is String.toLowerCase (so
// U+0130 becomes "i" with a dot above, and a capital sigma at the end of a word becomes a final sigma). One JS bug
// is not copied: label.mjs throws on the word "constructor" (it finds Object.prototype.constructor in SHORT); here
// that word is an ordinary word.
package label

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/topazoo/deckd/internal/render"
)

// STOP words are left out of labels.
var STOP = set("the", "a", "an", "and", "of", "in", "for", "to", "on", "with", "from", "into", "about", "via", "at", "by",
	"over", "versus", "vs", "other", "last", "my", "our")

// GENERIC words say little about a session; they are dropped when a label has other words.
var GENERIC = set("questions", "question", "review", "requests", "request", "thread", "threads", "plan", "decisions",
	"setup", "session", "notes", "followup", "handoff", "ticket", "tickets", "slack", "escalation", "customer", "open",
	"pull", "flows", "layer", "hour", "data", "old", "support", "up", "md", "xlsm", "xlsx", "pdf",
	"csv")

// SHORT holds plain engineering short forms for words too long for a 72 px key.
var SHORT = map[string]string{"documentation": "docs", "configuration": "config", "reconciliation": "recon",
	"transactions": "txns", "transaction": "txn", "verification": "verify", "architecture": "arch",
	"investigations": "cases", "investigation": "case", "enrollment": "enroll", "environment": "env",
	"provisioning": "provision", "optimization": "tuning", "integration": "integ", "granularity": "grain",
	"notifications": "alerts", "deactivation": "deactivate"}

// AddGeneric adds words to GENERIC, such as your company's name (the settings' labelDrop). Call it once at start,
// before any label is made.
func AddGeneric(ws ...string) {
	for _, w := range ws {
		if w = strings.ToLower(strings.TrimSpace(w)); w != "" {
			GENERIC[w] = true
		}
	}
}

func set(ws ...string) map[string]bool {
	m := make(map[string]bool, len(ws))
	for _, w := range ws {
		m[w] = true
	}
	return m
}

// jsSpace is the character class of \s in a JavaScript regular expression.
const jsSpace = `\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}`

// ci is a case-insensitive match of an ASCII word, as /i without the u flag matches it.
func ci(w string) string {
	var b strings.Builder
	for _, r := range w {
		b.WriteString("[" + string(r) + string(unicode.ToUpper(r)) + "]")
	}
	return b.String()
}

var (
	reURL    = regexp.MustCompile(`https?://[^` + jsSpace + `]+`)
	reDomain = regexp.MustCompile(`\b([a-zA-Z0-9-]+)\.(` + ci("co") + `|` + ci("com") + `|` + ci("rocks") + `|` + ci("io") + `|` +
		ci("net") + `|` + ci("md") + `)\b`)
	reTag    = regexp.MustCompile(`(?:^|[` + jsSpace + `])#[A-Za-z0-9_-]+`)
	rePunct  = regexp.MustCompile(`[_./]+`)
	reJira   = regexp.MustCompile(`\b([A-Z]{2,6})-([0-9]{2,6})\b`)
	reAuto   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*-[0-9a-f]{2}$`) // Claude Code's auto names: repo plus two hex digits
	reSmall  = regexp.MustCompile(`^[0-9]{1,2}$`)
	reYear   = regexp.MustCompile(`^20[0-9][0-9]$`)
	reTicket = regexp.MustCompile(`^[0-9]{3,6}$`)
)

// IsAutoName reports whether a session name is empty or one Claude Code made up (repo plus two hex digits).
func IsAutoName(n string) bool { return n == "" || reAuto.MatchString(n) }

func isSpace(r rune) bool { return render.IsJSSpace(r) }

// splitWords is split(/<class>+/) in JavaScript: empty strings stay where a separator run starts or ends the text.
func splitWords(s string, sep func(rune) bool) []string {
	var out []string
	start, inSep := 0, false
	for i, r := range s {
		switch {
		case sep(r) && !inSep:
			out = append(out, s[start:i])
			inSep = true
		case !sep(r) && inSep:
			start, inSep = i, false
		}
	}
	if inSep {
		return append(out, "")
	}
	return append(out, s[start:])
}

// matchCase gives a short form the capital of the word it replaces.
func matchCase(w, r string) string {
	c, _ := utf8.DecodeRuneInString(w)
	if c == unicode.ToUpper(c) && r != "" {
		return strings.ToUpper(r[:1]) + r[1:]
	}
	return r
}

// Words is words() in label.mjs: the words of a title or name with links, domains, tags and the repo's own words
// left out, Jira keys kept whole and long words shortened.
func Words(text, repo string) []string {
	repoWords := map[string]bool{}
	for _, w := range splitWords(Lower(repo), func(r rune) bool { return r == '-' || r == '_' || r == '.' || isSpace(r) }) {
		if w != "" {
			repoWords[w] = true
		}
	}
	s := reURL.ReplaceAllString(text, " ")
	s = reDomain.ReplaceAllString(s, "${1}")
	s = reTag.ReplaceAllString(s, " ")
	s = rePunct.ReplaceAllString(s, " ")
	s = reJira.ReplaceAllString(s, "${1}\u2011${2}")
	s = strings.ReplaceAll(s, "-", " ")
	var out []string
	for _, w := range splitWords(s, isSpace) {
		if r, ok := SHORT[Lower(w)]; ok {
			w = matchCase(w, r)
		}
		lw := Lower(w)
		if w == "" || STOP[lw] || repoWords[lw] || reSmall.MatchString(w) {
			continue
		}
		out = append(out, w)
	}
	return out
}

// hintWords are the words of a hint with years dropped and bare ticket numbers shown as #1234.
func hintWords(hint, repo string) []string {
	var out []string
	for _, w := range Words(hint, repo) {
		if reYear.MatchString(w) {
			continue
		}
		if reTicket.MatchString(w) {
			w = "#" + w
		}
		out = append(out, w)
	}
	return out
}

// Item is one session to label. Hint is a distinguishing token from the session's own work (investigation folder,
// Jira key, PR number); ShortID is used when nothing else tells two labels apart.
type Item struct {
	Name    string `json:"name"`
	Title   string `json:"title"`
	Repo    string `json:"repo"`
	Hint    string `json:"hint"`
	ShortID string `json:"shortId"`
}

// Label is a packed label. Source is "name", "title" or "fallback"; it is empty for a label Distinct packed again
// (label.mjs leaves it out there too).
type Label struct {
	Lines  []string `json:"lines"`
	Size   float64  `json:"size"`
	Used   int      `json:"used"`
	Of     int      `json:"of"`
	Source string   `json:"source,omitempty"`
}

var labelSizes = []float64{31, 28, 25}

func pack(ws []string) (Label, bool) {
	lines, size, used, ok := render.Pack(ws, labelSizes, 700, 118)
	if !ok {
		return Label{}, false
	}
	return Label{Lines: lines, Size: size, Used: used, Of: len(ws)}, true
}

// dedupe keeps the first of words that are equal ignoring case.
func dedupe(ws []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, w := range ws {
		if lw := Lower(w); !seen[lw] {
			seen[lw] = true
			out = append(out, w)
		}
	}
	return out
}

// Of is label() in label.mjs: the label of one session.
func Of(it Item) Label {
	custom := !IsAutoName(it.Name)
	src := it.Name
	if !custom && it.Title != "" {
		src = it.Title
	}
	ws := Words(src, it.Repo)
	var content []string
	for _, w := range ws {
		if !GENERIC[Lower(w)] {
			content = append(content, w)
		}
	}
	if len(content) > 0 {
		ws = content
	}
	// One content word says too little (a tool's name can cover many sessions): add the hint first.
	if it.Hint != "" && len(ws) < 2 {
		h := hintWords(it.Hint, it.Repo)
		if len(h) > 2 {
			h = h[:2]
		}
		ws = append(append([]string(nil), ws...), h...)
	}
	ws = dedupe(ws)
	// A word too long for one line at 25 px is skipped rather than cut.
	var fits []string
	for _, w := range ws {
		if render.Advance(w, 25, 700) <= 118 {
			fits = append(fits, w)
		}
	}
	if len(fits) == 0 {
		fits = ws
	}
	if p, ok := pack(fits); ok {
		p.Source = "title"
		if custom {
			p.Source = "name"
		}
		return p
	}
	fb := it.Name
	if fb == "" {
		fb = it.Title
	}
	if fb == "" {
		fb = "?"
	}
	return Label{Lines: []string{slice16(fb, 9)}, Size: 25, Source: "fallback"}
}

// slice16 is String.slice(0, n): the first n UTF-16 code units. A character cut in half becomes U+FFFD, which is
// what the lone surrogate JavaScript keeps turns into once it passes through JSON.
func slice16(s string, n int) string {
	var b strings.Builder
	units := 0
	for _, r := range s {
		u := 1
		if r >= 0x10000 {
			u = 2
		}
		if units+u > n {
			if units < n {
				b.WriteRune(utf8.RuneError)
			}
			break
		}
		b.WriteRune(r)
		units += u
	}
	return b.String()
}

// Labeled is one item of Distinct: its label and all its words.
type Labeled struct {
	Item
	L   Label    `json:"l"`
	All []string `json:"all"`
}

func key(l Label) string { return Lower(strings.Join(l.Lines, " ")) }

func firstWord(l Label) string { return strings.SplitN(strings.Join(l.Lines, " "), " ", 2)[0] }

// collide groups the items whose labels match, in the order the groups first appear.
func collide(out []Labeled) [][]int {
	idx := map[string]int{}
	var groups [][]int
	for i := range out {
		k := key(out[i].L)
		g, ok := idx[k]
		if !ok {
			g = len(groups)
			idx[k] = g
			groups = append(groups, nil)
		}
		groups[g] = append(groups[g], i)
	}
	var many [][]int
	for _, g := range groups {
		if len(g) > 1 {
			many = append(many, g)
		}
	}
	return many
}

// Distinct is distinct() in label.mjs. Where labels match, each keeps its first word and adds the words only it has.
// Labels still equal after that take their hint, then their short id.
func Distinct(items []Item) []Labeled {
	out := make([]Labeled, len(items))
	for i, it := range items {
		src := it.Name
		if IsAutoName(it.Name) && it.Title != "" {
			src = it.Title
		}
		out[i] = Labeled{Item: it, L: Of(it), All: Words(src, it.Repo)}
	}
	for _, g := range collide(out) {
		var common map[string]bool
		for _, i := range g {
			s := map[string]bool{}
			for _, w := range out[i].All {
				s[Lower(w)] = true
			}
			if common == nil {
				common = s
				continue
			}
			for w := range common {
				if !s[w] {
					delete(common, w)
				}
			}
		}
		for _, i := range g {
			first := firstWord(out[i].L)
			var own []string
			for _, w := range out[i].All {
				if lw := Lower(w); !common[lw] && !GENERIC[lw] {
					own = append(own, w)
				}
			}
			if len(own) > 0 {
				if p, ok := pack(append([]string{first}, own...)); ok {
					out[i].L = p
				}
			}
		}
	}
	for _, g := range collide(out) {
		for _, i := range g {
			first := firstWord(out[i].L)
			var extra []string
			switch {
			case out[i].Hint != "":
				extra = hintWords(out[i].Hint, out[i].Repo)
			case out[i].ShortID != "":
				extra = []string{out[i].ShortID}
			}
			if len(extra) > 0 {
				if p, ok := pack(dedupe(append([]string{first}, extra...))); ok {
					out[i].L = p
				}
			}
		}
	}
	return out
}

// Lower is String.prototype.toLowerCase.
func Lower(s string) string {
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return strings.ToLower(s)
	}
	rs := []rune(s)
	var b strings.Builder
	for i, r := range rs {
		switch r {
		case 0x130: // capital I with dot above: "i" and a combining dot
			b.WriteString("i\u0307")
		case 0x3a3: // capital sigma: final form at the end of a word
			if finalSigma(rs, i) {
				b.WriteRune(0x3c2)
			} else {
				b.WriteRune(0x3c3)
			}
		default:
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

// finalSigma is the Final_Sigma condition: a cased letter before (skipping case-ignorable characters) and none after.
func finalSigma(rs []rune, i int) bool {
	before := false
	for j := i - 1; j >= 0; j-- {
		if caseIgnorable(rs[j]) {
			continue
		}
		before = cased(rs[j])
		break
	}
	if !before {
		return false
	}
	for j := i + 1; j < len(rs); j++ {
		if caseIgnorable(rs[j]) {
			continue
		}
		return !cased(rs[j])
	}
	return true
}

func cased(r rune) bool {
	return unicode.IsUpper(r) || unicode.IsLower(r) || unicode.IsTitle(r) ||
		unicode.Is(unicode.Other_Lowercase, r) || unicode.Is(unicode.Other_Uppercase, r)
}

func caseIgnorable(r rune) bool {
	switch r {
	case '\'', '.', ':', 0xb7, 0x387, 0x55f, 0x5f4, 0x2018, 0x2019, 0x2024, 0x2027, 0xfe13, 0xfe52, 0xfe55, 0xff07, 0xff0e, 0xff1a:
		return true
	}
	return unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf, unicode.Lm, unicode.Sk)
}
