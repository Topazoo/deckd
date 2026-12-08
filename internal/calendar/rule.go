package calendar

import (
	"sort"
	"strconv"
	"strings"
	"time"
)

// rule is a repeating meeting's RRULE, for the parts Read follows.
type rule struct {
	freq       string // DAILY, WEEKLY, MONTHLY or YEARLY
	interval   int
	count      int       // 0: no count
	until      time.Time // zero: none; inclusive
	byDay      []byDay
	byMonthDay []int
	byMonth    []int
	wkst       time.Weekday
}

// byDay is MO, or 2TU (the second Tuesday), or -1FR (the last Friday); n 0 means every such day.
type byDay struct {
	n   int
	day time.Weekday
}

var weekdays = map[string]time.Weekday{"SU": time.Sunday, "MO": time.Monday, "TU": time.Tuesday, "WE": time.Wednesday,
	"TH": time.Thursday, "FR": time.Friday, "SA": time.Saturday}

// parseRule reads an RRULE; ok is false for any part it does not follow, so the caller shows only the first meeting.
func parseRule(s string, start time.Time) (rule, bool) {
	r := rule{interval: 1, wkst: time.Monday}
	for _, part := range strings.Split(strings.TrimSpace(s), ";") {
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			return r, false
		}
		switch strings.ToUpper(k) {
		case "FREQ":
			r.freq = strings.ToUpper(v)
			switch r.freq {
			case "DAILY", "WEEKLY", "MONTHLY", "YEARLY":
			default:
				return r, false
			}
		case "INTERVAL":
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 1000 {
				return r, false
			}
			r.interval = n
		case "COUNT":
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 {
				return r, false
			}
			r.count = n
		case "UNTIL":
			t, ok := until(v, start.Location())
			if !ok {
				return r, false
			}
			r.until = t
		case "BYDAY":
			for _, d := range strings.Split(v, ",") {
				d = strings.ToUpper(strings.TrimSpace(d))
				if len(d) < 2 {
					return r, false
				}
				wd, ok := weekdays[d[len(d)-2:]]
				if !ok {
					return r, false
				}
				n := 0
				if num := d[:len(d)-2]; num != "" {
					var err error
					if n, err = strconv.Atoi(num); err != nil || n == 0 || n < -5 || n > 5 {
						return r, false
					}
				}
				r.byDay = append(r.byDay, byDay{n: n, day: wd})
			}
		case "BYMONTHDAY":
			for _, d := range strings.Split(v, ",") {
				n, err := strconv.Atoi(strings.TrimSpace(d))
				if err != nil || n == 0 || n < -31 || n > 31 {
					return r, false
				}
				r.byMonthDay = append(r.byMonthDay, n)
			}
		case "BYMONTH":
			for _, d := range strings.Split(v, ",") {
				n, err := strconv.Atoi(strings.TrimSpace(d))
				if err != nil || n < 1 || n > 12 {
					return r, false
				}
				r.byMonth = append(r.byMonth, n)
			}
		case "WKST":
			wd, ok := weekdays[strings.ToUpper(v)]
			if !ok {
				return r, false
			}
			r.wkst = wd
		default: // BYSETPOS, BYWEEKNO, BYYEARDAY, BYHOUR and the rest
			return r, false
		}
	}
	if r.freq == "" {
		return r, false
	}
	if r.freq == "DAILY" || r.freq == "WEEKLY" {
		for _, d := range r.byDay {
			if d.n != 0 { // "the second Tuesday" means nothing in a day or a week
				return r, false
			}
		}
	}
	if r.freq == "WEEKLY" && len(r.byMonthDay) > 0 {
		return r, false
	}
	return r, true
}

// until reads UNTIL: a UTC time, or a date (the whole day counts), or a local time in the meeting's zone.
func until(v string, loc *time.Location) (time.Time, bool) {
	switch {
	case len(v) == 8:
		t, err := time.ParseInLocation("20060102", v, loc)
		return t.Add(24*time.Hour - time.Second), err == nil
	case strings.HasSuffix(v, "Z"):
		t, err := time.Parse("20060102T150405Z", v)
		return t, err == nil
	}
	t, err := time.ParseInLocation("20060102T150405", v, loc)
	return t, err == nil
}

// each calls fn with every meeting start from start up to (not including) to, in order, at the first meeting's clock
// time in its zone (so a 10:00 meeting stays at 10:00 across a daylight saving change).
func (r rule) each(start, from, to time.Time, fn func(time.Time)) {
	loc := start.Location()
	h, m, s := start.Clock()
	n, steps := 0, 0
	emit := func(t time.Time) bool { // false: no more meetings
		if t.Before(start) {
			return true
		}
		if (!r.until.IsZero() && t.After(r.until)) || !t.Before(to) {
			return false
		}
		n++
		fn(t)
		return r.count == 0 || n < r.count
	}
	// Without a COUNT, the periods long before the window can be skipped (a daily meeting from years ago).
	skip := func(period time.Duration) int {
		if r.count > 0 || !from.After(start) {
			return 0
		}
		k := int(from.Sub(start)/period) - 2*r.interval
		if k < 0 {
			return 0
		}
		return k - k%r.interval
	}
	switch r.freq {
	case "DAILY":
		for i := skip(24 * time.Hour); steps < maxSteps; i += r.interval {
			steps++
			t := time.Date(start.Year(), start.Month(), start.Day()+i, h, m, s, 0, loc)
			if !r.monthOK(t) || !r.weekdayOK(t) || !r.monthDayOK(t) {
				if !t.Before(to) {
					return
				}
				continue
			}
			if !emit(t) {
				return
			}
		}
	case "WEEKLY":
		days := []time.Weekday{start.Weekday()}
		if len(r.byDay) > 0 {
			days = days[:0]
			for _, d := range r.byDay {
				days = append(days, d.day)
			}
		}
		pos := func(d time.Weekday) int { return (int(d) - int(r.wkst) + 7) % 7 }
		sort.Slice(days, func(i, j int) bool { return pos(days[i]) < pos(days[j]) })
		weekStart := time.Date(start.Year(), start.Month(), start.Day()-pos(start.Weekday()), h, m, s, 0, loc)
		for w := skip(7 * 24 * time.Hour); steps < maxSteps; w += r.interval {
			for _, d := range days {
				steps++
				t := time.Date(weekStart.Year(), weekStart.Month(), weekStart.Day()+7*w+pos(d), h, m, s, 0, loc)
				if !r.monthOK(t) {
					if !t.Before(to) {
						return
					}
					continue
				}
				if !emit(t) {
					return
				}
			}
		}
	case "MONTHLY":
		for i := 0; steps < maxSteps; i += r.interval {
			steps++
			first := time.Date(start.Year(), start.Month()+time.Month(i), 1, h, m, s, 0, loc)
			if !first.Before(to) {
				return
			}
			if !r.monthOK(first) {
				continue
			}
			for _, t := range r.inMonth(first, start) {
				if !emit(t) {
					return
				}
			}
		}
	case "YEARLY":
		months := r.byMonth
		if len(months) == 0 {
			months = []int{int(start.Month())}
		}
		sort.Ints(months)
		for i := 0; steps < maxSteps; i += r.interval {
			for _, mo := range months {
				steps++
				first := time.Date(start.Year()+i, time.Month(mo), 1, h, m, s, 0, loc)
				if !first.Before(to) {
					return
				}
				for _, t := range r.inMonth(first, start) {
					if !emit(t) {
						return
					}
				}
			}
		}
	}
}

func (r rule) monthOK(t time.Time) bool {
	if len(r.byMonth) == 0 {
		return true
	}
	for _, m := range r.byMonth {
		if int(t.Month()) == m {
			return true
		}
	}
	return false
}

func (r rule) weekdayOK(t time.Time) bool {
	if len(r.byDay) == 0 {
		return true
	}
	for _, d := range r.byDay {
		if t.Weekday() == d.day {
			return true
		}
	}
	return false
}

func (r rule) monthDayOK(t time.Time) bool {
	if len(r.byMonthDay) == 0 {
		return true
	}
	last := daysIn(t)
	for _, d := range r.byMonthDay {
		if d == t.Day() || (d < 0 && last+d+1 == t.Day()) {
			return true
		}
	}
	return false
}

func daysIn(t time.Time) int {
	return time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// inMonth is the month's meeting days, in order: BYMONTHDAY (filtered by BYDAY when both are given), else BYDAY,
// else the first meeting's day of the month (a month without that day has none).
func (r rule) inMonth(first, start time.Time) []time.Time {
	h, m, s := first.Clock()
	last := daysIn(first)
	day := func(d int) time.Time { return time.Date(first.Year(), first.Month(), d, h, m, s, 0, first.Location()) }
	var out []time.Time
	switch {
	case len(r.byMonthDay) > 0:
		for _, d := range r.byMonthDay {
			if d < 0 {
				d = last + d + 1
			}
			if d >= 1 && d <= last && r.weekdayOK(day(d)) {
				out = append(out, day(d))
			}
		}
	case len(r.byDay) > 0:
		for _, b := range r.byDay {
			var matches []int
			for d := 1; d <= last; d++ {
				if day(d).Weekday() == b.day {
					matches = append(matches, d)
				}
			}
			switch {
			case b.n == 0:
				for _, d := range matches {
					out = append(out, day(d))
				}
			case b.n > 0 && b.n <= len(matches):
				out = append(out, day(matches[b.n-1]))
			case b.n < 0 && -b.n <= len(matches):
				out = append(out, day(matches[len(matches)+b.n]))
			}
		}
	default:
		if d := start.Day(); d <= last {
			out = append(out, day(d))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Before(out[j]) })
	dedup := out[:0]
	for i, t := range out {
		if i == 0 || !t.Equal(out[i-1]) {
			dedup = append(dedup, t)
		}
	}
	return dedup
}
