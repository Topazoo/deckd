// Package ask reads what a session needs from you, as a verb and a short object, from Claude Code's recap
// ("Next: ...") or the turn's last text. Ported from the deck's engine/ask.mjs (2026-12-07); its rules came from the author's
// recaps (824 away_summary records, 2026-10-20 to 12-07) and covered 385 of 736 (52.3%).
package ask

import (
	"regexp"
	"strings"
)

// Result is one ask. Obj is "" when the rule names no object.
type Result struct {
	Verb string `json:"verb"`
	Obj  string `json:"obj"`
}

type rule struct {
	verb string
	obj  func(t, num string) string
	rx   *regexp.Regexp
}

func fixed(s string) func(string, string) string { return func(string, string) string { return s } }

func numOr(def string) func(string, string) string {
	return func(_, num string) string {
		if num != "" {
			return num
		}
		return def
	}
}

var (
	claudeRx  = regexp.MustCompile(`(?i)claude|/login`)
	pageRx    = regexp.MustCompile(`(?i)artifact|page|site|doc`)
	releaseRx = regexp.MustCompile(`(?i)release`)
	claudeW   = regexp.MustCompile(`(?i)claude`)
)

var rules = []rule{
	{"APPROVE", fixed("signing"), regexp.MustCompile(`(?i)1password|signing prompt|unsigned|approve the .{0,30}sign|sign(ing)? (approval|request)|commit signing`)},
	{"UNLOCK", fixed("1Password"), regexp.MustCompile(`(?i)unlock (1password|the vault|op)|1password (is )?locked|vault (is )?locked`)},
	{"SIGN IN", func(t, _ string) string {
		if claudeRx.MatchString(t) {
			return "Claude"
		}
		return "AWS"
	}, regexp.MustCompile(`(?i)aws sso login|sso (session|token|login)|sign (back )?in|log (back )?in|/login|login (has )?expired|credentials (have )?expired|restore (aws )?access|\bsign\b[^.]{0,40}\binto\b|re-?authenticate|/mcp\b`)},
	{"MERGE", func(_, num string) string { return num }, regexp.MustCompile(`(?i)\bmerg(?:e|ed|ing)\b[^.#]{0,60}#(\d{1,5})|#(\d{1,5})[^.]{0,40}\bmerg(?:e|ed|ing)\b`)},
	{"APPLY", numOr("plan"), regexp.MustCompile(`(?i)atlantis apply|\bapply\b[^.#]{0,40}#(\d{1,5})|\bapplies\b[^.#]{0,40}#(\d{1,5})|\b(run|post)\b[^.]{0,40}\bapply\b|\bapply comments?\b|\byou apply\b`)},
	{"REQUEST", fixed("access"), regexp.MustCompile(`(?i)request (prod |production )?(write |read )?access|access request|ask for (prod )?access`)},
	{"RELEASE", numOr("release"), regexp.MustCompile(`(?i)\b(cut|approve|run|dispatch)\b[^.]{0,30}\brelease\b[^.#]{0,20}#?(\d{1,5})?|\brelease (workflow|job|approval)\b`)},
	{"PUBLISH", func(t, _ string) string {
		if releaseRx.MatchString(t) {
			return "release"
		}
		return "approval"
	}, regexp.MustCompile(`(?i)\bpublish(ing)? (approval|workflow|job)|approve (the )?publish|\bpublish\b[^.]{0,30}\brelease\b`)},
	{"DEPLOY", fixed("approval"), regexp.MustCompile(`(?i)approve (the )?(prod |production )?deploy|deploy approval|\bdeploy\b[^.]{0,20}\bgate\b`)},
	{"REVIEW", numOr("PR"), regexp.MustCompile(`(?i)\b(review|approve)\b[^.#]{0,40}(?:PR|pull request|#)\s*#?(\d{1,5})`)},
	{"DECIDE", fixed(""), regexp.MustCompile(`(?i)\b(decide|decision|choose|pick (one|between)|which (one|option|way)|whether to|your call|sign[- ]off|go[- ]ahead|ok to|your ok|you ok|give me the go|your go|say whether|tell me whether|reply (a|b) )\b`)},
	{"READ", func(t, _ string) string {
		if pageRx.MatchString(t) {
			return "page"
		}
		return "draft"
	}, regexp.MustCompile(`(?i)\b(read|look (over|at)|check|review)\b[^.]{0,40}\b(page|artifact|draft|doc|write-?up|link|site)\b`)},
	{"SEND", fixed("message"), regexp.MustCompile(`(?i)\b(send|post)\b[^.]{0,30}\b(reply|message|draft|slack|email)\b|\bslack drafts?\b`)},
	{"RESTART", func(t, _ string) string {
		if claudeW.MatchString(t) {
			return "Claude"
		}
		return "app"
	}, regexp.MustCompile(`(?i)^(please )?restart\b|\brestart claude\b`)},
	{"MINT", fixed("token"), regexp.MustCompile(`(?i)\bmint\b[^.]{0,30}\btoken\b`)},
	{"WAKE", fixed("PC"), regexp.MustCompile(`(?i)bring the pc back|turn (on|back on) the pc|wake the pc`)},
	{"CONFIRM", fixed("check"), regexp.MustCompile(`(?i)^(please )?(confirm|verify|check)\b`)},
	{"RE-REVIEW", fixed("bot"), regexp.MustCompile(`(?i)ask (the )?review bot|re-?review`)},
}

var (
	recapTail = regexp.MustCompile(`\s*\((turn off|disable) recaps in /config\)\s*$`)
	nextRx    = regexp.MustCompile(`(?i)\bNext(?: step)?[:,]?\s+([\s\S]+)$`)
	nearRx    = regexp.MustCompile(`^[^.]{0,60}?#(\d{1,5})`)
	digits    = regexp.MustCompile(`^\d+$`)
	trailQ    = regexp.MustCompile(`\?\s*$`)
	paraRx    = regexp.MustCompile(`\n\s*\n`)
)

// NextPart is the part of a recap that says what is next for you, else the whole text.
func NextPart(text string) string {
	t := recapTail.ReplaceAllString(text, "")
	if m := nextRx.FindStringSubmatch(t); m != nil {
		return m[1]
	}
	return t
}

// norm keeps dots inside numbers (versions, dates) from ending a sentence for the rules: "2026.10.28" -> "2026·10·28".
func norm(t string) string {
	if !strings.Contains(t, ".") {
		return t
	}
	var b strings.Builder
	b.Grow(len(t) + 8)
	for i := 0; i < len(t); i++ {
		if t[i] == '.' && i > 0 && isDigit(t[i-1]) && i+1 < len(t) && isDigit(t[i+1]) {
			b.WriteString("·")
			continue
		}
		b.WriteByte(t[i])
	}
	return b.String()
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// Ask returns what the text asks of you, or nil when no rule fits.
func Ask(text string) *Result {
	part := norm(NextPart(text))
	for _, where := range []string{part, norm(text)} {
		for _, r := range rules {
			loc := r.rx.FindStringSubmatchIndex(where)
			if loc == nil {
				continue
			}
			// The PR number: from the rule's own capture, else the first #N shortly after the match in the same
			// sentence.
			num := ""
			for g := 1; g*2+1 < len(loc); g++ {
				if loc[g*2] >= 0 {
					if c := where[loc[g*2]:loc[g*2+1]]; c != "" && digits.MatchString(c) {
						num = c
						break
					}
				}
			}
			if num == "" {
				if m := nearRx.FindStringSubmatch(where[loc[0]:]); m != nil {
					num = m[1]
				}
			}
			if num != "" {
				num = "#" + num
			}
			return &Result{Verb: r.verb, Obj: strings.TrimSpace(r.obj(where, num))}
		}
	}
	if trailQ.MatchString(strings.TrimSpace(part)) {
		return &Result{Verb: "ANSWER", Obj: "question"}
	}
	return nil
}

// AskAtEnd reads what a reply's end asks of you: its last paragraph by the rules (Ending), else a direct question, a
// paragraph that ends with a question mark, in one of the two paragraphs above it. A question often sits above a
// closing status or evidence line: 53 of 3,065 real reply endings of two or more paragraphs had one there and none in
// the last, and the 12 read were all asks of the author (2026-12-08). Ending stays the last paragraph alone, as the
// JavaScript extractor reads it (TestParityWithTheJavaScriptAsk).
func AskAtEnd(text string) *Result {
	if r := Ask(Ending(text)); r != nil {
		return r
	}
	var ps []string
	for _, b := range paraRx.Split(strings.TrimSpace(text), -1) {
		if b = strings.TrimSpace(b); b != "" {
			ps = append(ps, b)
		}
	}
	for i := len(ps) - 2; i >= 0 && i >= len(ps)-3; i-- {
		if !trailQ.MatchString(ps[i]) {
			continue
		}
		p := ps[i]
		if r := []rune(p); len(r) > 600 {
			p = string(r[len(r)-600:])
		}
		if r := Ask(p); r != nil {
			return r
		}
		return &Result{Verb: "ANSWER", Obj: "question"}
	}
	return nil
}

// Ending is the end of a long reply: its last paragraph, where Claude puts what it needs (at most 600 characters).
func Ending(text string) string {
	var last string
	for _, b := range paraRx.Split(strings.TrimSpace(text), -1) {
		if b = strings.TrimSpace(b); b != "" {
			last = b
		}
	}
	if r := []rune(last); len(r) > 600 {
		last = string(r[len(r)-600:])
	}
	return last
}
