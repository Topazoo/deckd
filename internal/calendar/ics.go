// Package calendar reads a calendar's meetings from its iCalendar feed (Google Calendar's "secret address in iCal
// format", or any https feed), for the deck's meeting keys: the next meetings today, and a JOIN key just before one
// starts.
//
// The feed's address works like a password: anyone holding it reads the calendar. It lives in the macOS Keychain, is
// handed to curl on its standard input (never on a command line, which other processes can read), and is never
// written to the settings, the log or the receipts.
//
// Repeating meetings follow the feed's RRULE. The rules read are FREQ DAILY, WEEKLY, MONTHLY and YEARLY with
// INTERVAL, COUNT, UNTIL, BYDAY, BYMONTHDAY, BYMONTH and WKST, plus EXDATE and moved or cancelled single meetings
// (RECURRENCE-ID). A rule with any other part shows only its first meeting, and Read counts it in Skipped.
package calendar

import (
	"errors"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Event is one meeting (one occurrence of a repeating one).
type Event struct {
	UID      string    `json:"uid"`
	Title    string    `json:"title"`
	Start    time.Time `json:"start"`
	End      time.Time `json:"end"`
	AllDay   bool      `json:"allDay"`
	Link     string    `json:"link,omitempty"` // a Meet, Zoom or Teams link, if it has one
	Declined bool      `json:"declined"`       // you said no
}

// Feed is what Read found.
type Feed struct {
	Events  []Event // in the window, by start
	Total   int     // events in the feed
	Repeat  int     // of those, repeating
	Skipped int     // repeating with a rule this package does not read: only their first meeting shows
}

// maxSteps caps a repeating meeting's expansion, so a feed cannot make Read loop for long.
const maxSteps = 20000

type prop struct {
	name   string
	params map[string]string
	value  string
}

type raw struct {
	uid, title, location, desc, url, conf string
	start, end                            time.Time
	allDay, hasEnd                        bool
	dur                                   time.Duration
	hasDur                                bool
	rrule                                 string
	exdates                               []time.Time
	recur                                 time.Time
	hasRecur                              bool
	cancelled, declined                   bool
}

// Read parses an iCalendar feed and returns the meetings that overlap [from, to). me is your email address, to leave
// out meetings you declined; empty keeps them all.
func Read(ics []byte, from, to time.Time, me string) (Feed, error) {
	lines := unfold(string(ics))
	if len(lines) == 0 || !strings.EqualFold(strings.TrimSpace(lines[0]), "BEGIN:VCALENDAR") {
		return Feed{}, errors.New("not an iCalendar feed")
	}
	var events []*raw
	var cur *raw
	depth := 0 // inside a VEVENT: nested components (VALARM) are skipped
	for _, l := range lines {
		p, ok := parseLine(l)
		if !ok {
			continue
		}
		switch {
		case p.name == "BEGIN" && strings.EqualFold(p.value, "VEVENT") && cur == nil:
			cur, depth = &raw{}, 0
			continue
		case p.name == "BEGIN" && cur != nil:
			depth++
			continue
		case p.name == "END" && cur != nil && depth > 0:
			depth--
			continue
		case p.name == "END" && strings.EqualFold(p.value, "VEVENT") && cur != nil:
			if !cur.start.IsZero() {
				events = append(events, cur)
			}
			cur = nil
			continue
		}
		if cur == nil || depth > 0 {
			continue
		}
		cur.add(p, me)
	}
	f := Feed{}
	overrides := map[string]*raw{}
	for _, e := range events {
		if e.hasRecur {
			overrides[e.uid+"|"+e.recur.UTC().Format(time.RFC3339)] = e
		}
	}
	used := map[*raw]bool{}
	for _, e := range events {
		if e.hasRecur {
			continue
		}
		f.Total++
		if e.cancelled {
			continue
		}
		length := e.length()
		emit := func(at time.Time) {
			if o, ok := overrides[e.uid+"|"+at.UTC().Format(time.RFC3339)]; ok {
				used[o] = true
				if !o.cancelled {
					f.add(o, o.start, o.length(), from, to)
				}
				return
			}
			f.add(e, at, length, from, to)
		}
		if e.rrule == "" {
			emit(e.start)
			continue
		}
		f.Repeat++
		r, ok := parseRule(e.rrule, e.start)
		if !ok {
			f.Skipped++
			emit(e.start)
			continue
		}
		ex := map[int64]bool{}
		for _, x := range e.exdates {
			ex[x.Unix()] = true
		}
		r.each(e.start, from, to, func(at time.Time) {
			if !ex[at.Unix()] {
				emit(at)
			}
		})
	}
	for _, o := range overrides { // a moved meeting whose rule this package could not place
		if !used[o] && !o.cancelled {
			f.add(o, o.start, o.length(), from, to)
		}
	}
	sort.SliceStable(f.Events, func(i, j int) bool { return f.Events[i].Start.Before(f.Events[j].Start) })
	return f, nil
}

func (f *Feed) add(e *raw, at time.Time, length time.Duration, from, to time.Time) {
	end := at.Add(length)
	if !end.After(from) || !at.Before(to) {
		return
	}
	f.Events = append(f.Events, Event{UID: e.uid, Title: e.title, Start: at, End: end, AllDay: e.allDay, Link: e.link(), Declined: e.declined})
}

func (e *raw) length() time.Duration {
	switch {
	case e.hasEnd && e.end.After(e.start):
		return e.end.Sub(e.start)
	case e.hasDur && e.dur > 0:
		return e.dur
	case e.allDay:
		return 24 * time.Hour
	}
	return 0
}

func (e *raw) add(p prop, me string) {
	switch p.name {
	case "UID":
		e.uid = p.value
	case "SUMMARY":
		e.title = text(p.value)
	case "LOCATION":
		e.location = text(p.value)
	case "DESCRIPTION":
		e.desc = text(p.value)
	case "URL":
		e.url = p.value
	case "X-GOOGLE-CONFERENCE":
		e.conf = p.value
	case "DTSTART":
		if t, allDay, ok := when(p); ok {
			e.start, e.allDay = t, allDay
		}
	case "DTEND":
		if t, _, ok := when(p); ok {
			e.end, e.hasEnd = t, true
		}
	case "DURATION":
		if d, ok := duration(p.value); ok {
			e.dur, e.hasDur = d, true
		}
	case "RRULE":
		e.rrule = p.value
	case "EXDATE":
		for _, v := range strings.Split(p.value, ",") {
			if t, _, ok := when(prop{name: p.name, params: p.params, value: v}); ok {
				e.exdates = append(e.exdates, t)
			}
		}
	case "RECURRENCE-ID":
		if t, _, ok := when(p); ok {
			e.recur, e.hasRecur = t, true
		}
	case "STATUS":
		e.cancelled = strings.EqualFold(p.value, "CANCELLED")
	case "ATTENDEE":
		addr := strings.TrimPrefix(strings.TrimPrefix(p.value, "mailto:"), "MAILTO:")
		if me != "" && strings.EqualFold(addr, me) && strings.EqualFold(p.params["PARTSTAT"], "DECLINED") {
			e.declined = true
		}
	}
}

var links = []*regexp.Regexp{
	regexp.MustCompile(`https://meet\.google\.com/[a-z]{3}-[a-z]{4}-[a-z]{3}`),
	regexp.MustCompile(`https://(?:[\w-]+\.)?zoom\.us/(?:j|my|s|w)/[\w?=&.%-]+`),
	regexp.MustCompile(`https://teams\.microsoft\.com/l/meetup-join/[\w%.~:@!$&'()*+,;=/?#-]+`),
	regexp.MustCompile(`https://teams\.live\.com/meet/[\w?=&.%-]+`),
}

// link is the meeting's video link: Google's conference field first, then the location, the URL and the description.
func (e *raw) link() string {
	for _, s := range []string{e.conf, e.location, e.url, e.desc} {
		for _, rx := range links {
			if m := rx.FindString(s); m != "" && len(m) <= 2000 {
				return strings.TrimRight(m, ".,);'")
			}
		}
	}
	return ""
}

// unfold joins continued lines (a line that starts with a space or tab continues the one before).
func unfold(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if (strings.HasPrefix(l, " ") || strings.HasPrefix(l, "\t")) && len(out) > 0 {
			out[len(out)-1] += l[1:]
			continue
		}
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}

// parseLine reads NAME;PARAM=VALUE;PARAM="VALUE":VALUE.
func parseLine(l string) (prop, bool) {
	p := prop{params: map[string]string{}}
	i := strings.IndexAny(l, ";:")
	if i <= 0 {
		return p, false
	}
	p.name = strings.ToUpper(l[:i])
	rest := l[i:]
	for strings.HasPrefix(rest, ";") {
		rest = rest[1:]
		eq := strings.IndexByte(rest, '=')
		if eq <= 0 {
			return p, false
		}
		key := strings.ToUpper(rest[:eq])
		rest = rest[eq+1:]
		var val string
		if strings.HasPrefix(rest, `"`) {
			end := strings.IndexByte(rest[1:], '"')
			if end < 0 {
				return p, false
			}
			val, rest = rest[1:1+end], rest[2+end:]
		} else {
			end := strings.IndexAny(rest, ";:")
			if end < 0 {
				return p, false
			}
			val, rest = rest[:end], rest[end:]
		}
		p.params[key] = val
	}
	if !strings.HasPrefix(rest, ":") {
		return p, false
	}
	p.value = rest[1:]
	return p, true
}

// text undoes iCalendar's escapes.
func text(s string) string {
	r := strings.NewReplacer(`\n`, "\n", `\N`, "\n", `\,`, ",", `\;`, ";", `\\`, `\`)
	return r.Replace(s)
}

// windowsZones names the zones Outlook writes instead of IANA names, for the common ones.
var windowsZones = map[string]string{
	"Pacific Standard Time": "America/Los_Angeles", "Mountain Standard Time": "America/Denver",
	"Central Standard Time": "America/Chicago", "Eastern Standard Time": "America/New_York",
	"GMT Standard Time": "Europe/London", "W. Europe Standard Time": "Europe/Berlin",
	"Romance Standard Time": "Europe/Paris", "UTC": "UTC", "Coordinated Universal Time": "UTC",
	"India Standard Time": "Asia/Kolkata", "AUS Eastern Standard Time": "Australia/Sydney",
}

// zone is the TZID's location; an unknown or missing one is the Mac's own zone (a "floating" time).
func zone(tzid string) *time.Location {
	if tzid == "" {
		return time.Local
	}
	if l, err := time.LoadLocation(tzid); err == nil {
		return l
	}
	if n, ok := windowsZones[tzid]; ok {
		if l, err := time.LoadLocation(n); err == nil {
			return l
		}
	}
	return time.Local
}

// when reads a DATE or DATE-TIME value: UTC with Z, else in the TZID's zone.
func when(p prop) (time.Time, bool, bool) {
	v := strings.TrimSpace(p.value)
	if strings.EqualFold(p.params["VALUE"], "DATE") || len(v) == 8 {
		t, err := time.ParseInLocation("20060102", v, time.Local)
		return t, true, err == nil
	}
	if strings.HasSuffix(v, "Z") {
		t, err := time.Parse("20060102T150405Z", v)
		return t, false, err == nil
	}
	t, err := time.ParseInLocation("20060102T150405", v, zone(p.params["TZID"]))
	return t, false, err == nil
}

var durRx = regexp.MustCompile(`^([+-])?P(?:(\d+)W)?(?:(\d+)D)?(?:T(?:(\d+)H)?(?:(\d+)M)?(?:(\d+)S)?)?$`)

// duration reads an iCalendar duration such as PT30M, PT1H30M or P1D.
func duration(s string) (time.Duration, bool) {
	m := durRx.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil || m[0] == "P" || m[0] == "PT" {
		return 0, false
	}
	n := func(i int) time.Duration {
		v, _ := strconv.Atoi(m[i])
		return time.Duration(v)
	}
	d := n(2)*7*24*time.Hour + n(3)*24*time.Hour + n(4)*time.Hour + n(5)*time.Minute + n(6)*time.Second
	if m[1] == "-" {
		d = -d
	}
	return d, true
}
