package calendar

import (
	"strings"
	"testing"
	"time"
)

var la, _ = time.LoadLocation("America/Los_Angeles")

func feed(events ...string) []byte {
	return []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//test//EN\r\n" + strings.Join(events, "") + "END:VCALENDAR\r\n")
}

func vevent(lines ...string) string {
	return "BEGIN:VEVENT\r\n" + strings.Join(lines, "\r\n") + "\r\nEND:VEVENT\r\n"
}

func starts(f Feed) []string {
	var out []string
	for _, e := range f.Events {
		out = append(out, e.Start.In(la).Format("Mon Jan 2 15:04"))
	}
	return out
}

func read(t *testing.T, ics []byte, from, to time.Time, me string) Feed {
	t.Helper()
	f, err := Read(ics, from, to, me)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func day(y int, m time.Month, d, h, min int) time.Time { return time.Date(y, m, d, h, min, 0, 0, la) }

func TestOneMeetingWithItsZoneAndLink(t *testing.T) {
	ics := feed(vevent("UID:a1", "DTSTART;TZID=America/Los_Angeles:20261208T100000", "DTEND;TZID=America/Los_Angeles:20261208T103000",
		"SUMMARY:Standup\\, core team", "X-GOOGLE-CONFERENCE:https://meet.google.com/abc-defg-hij",
		"DESCRIPTION:Join with Google Meet: https://meet.google.com/abc-defg-hij\\nOr dial", " in by phone",
		"BEGIN:VALARM", "ACTION:DISPLAY", "DESCRIPTION:Reminder https://zoom.us/j/999", "END:VALARM"))
	f := read(t, ics, day(2026, 12, 8, 0, 0), day(2026, 12, 9, 0, 0), "")
	if len(f.Events) != 1 {
		t.Fatalf("events %+v", f.Events)
	}
	e := f.Events[0]
	if !e.Start.Equal(day(2026, 12, 8, 10, 0)) || e.End.Sub(e.Start) != 30*time.Minute || e.Title != "Standup, core team" ||
		e.Link != "https://meet.google.com/abc-defg-hij" || e.AllDay {
		t.Fatalf("event %+v", e)
	}
}

func TestWeeklyWithAnExceptionAndAMovedAndACancelledMeeting(t *testing.T) {
	ics := feed(
		vevent("UID:w1", "DTSTART;TZID=America/Los_Angeles:20261102T093000", "DURATION:PT15M", "SUMMARY:Sync",
			"RRULE:FREQ=WEEKLY;BYDAY=MO,WE,FR", "EXDATE;TZID=America/Los_Angeles:20261209T093000"),
		vevent("UID:w1", "RECURRENCE-ID;TZID=America/Los_Angeles:20261211T093000", "DTSTART;TZID=America/Los_Angeles:20261211T140000",
			"DTEND;TZID=America/Los_Angeles:20261211T141500", "SUMMARY:Sync (moved)"),
		vevent("UID:w1", "RECURRENCE-ID;TZID=America/Los_Angeles:20261207T093000", "DTSTART;TZID=America/Los_Angeles:20261207T093000",
			"STATUS:CANCELLED", "SUMMARY:Sync"),
	)
	f := read(t, ics, day(2026, 12, 7, 0, 0), day(2026, 12, 14, 0, 0), "")
	if got := strings.Join(starts(f), ", "); got != "Fri Dec 11 14:00" {
		t.Fatalf("Monday cancelled, Wednesday excepted, Friday moved: %s", got)
	}
	if f.Events[0].Title != "Sync (moved)" || f.Repeat != 1 || f.Total != 1 || f.Skipped != 0 {
		t.Fatalf("%+v", f)
	}
}

func TestEveryOtherWeekFromTheWeekStart(t *testing.T) {
	// Started Sunday Nov 29 2026 with weeks starting on Sunday: Tuesdays and Thursdays of every other week.
	ics := feed(vevent("UID:b1", "DTSTART;TZID=America/Los_Angeles:20261201T110000", "DTEND;TZID=America/Los_Angeles:20261201T113000",
		"RRULE:FREQ=WEEKLY;INTERVAL=2;BYDAY=TU,TH;WKST=SU"))
	f := read(t, ics, day(2026, 12, 1, 0, 0), day(2026, 12, 31, 0, 0), "")
	if got := strings.Join(starts(f), ", "); got != "Tue Dec 1 11:00, Thu Dec 3 11:00, Tue Dec 15 11:00, Thu Dec 17 11:00, Tue Dec 29 11:00" {
		t.Fatalf("every other week: %s", got)
	}
}

func TestDailyCountMonthlyAndUntil(t *testing.T) {
	ics := feed(
		vevent("UID:d1", "DTSTART;TZID=America/Los_Angeles:20261207T080000", "DURATION:PT10M", "RRULE:FREQ=DAILY;COUNT=3"),
		vevent("UID:m1", "DTSTART;TZID=America/Los_Angeles:20261208T150000", "DURATION:PT1H", "RRULE:FREQ=MONTHLY;BYDAY=2TU"),
		vevent("UID:m2", "DTSTART;TZID=America/Los_Angeles:20261031T160000", "DURATION:PT1H", "RRULE:FREQ=MONTHLY;BYMONTHDAY=-1"),
		vevent("UID:u1", "DTSTART;TZID=America/Los_Angeles:20261207T120000", "DURATION:PT1H", "RRULE:FREQ=DAILY;UNTIL=20261208"),
	)
	f := read(t, ics, day(2026, 12, 7, 0, 0), day(2027, 2, 1, 0, 0), "")
	want := "Mon Dec 7 08:00, Mon Dec 7 12:00, Tue Dec 8 08:00, Tue Dec 8 12:00, Tue Dec 8 15:00, Wed Dec 9 08:00, Thu Dec 31 16:00, Tue Jan 12 15:00, Sun Jan 31 16:00"
	if got := strings.Join(starts(f), ", "); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

// A 10:00 meeting stays at 10:00 when daylight saving ends (Nov 1 2026 in Los Angeles).
func TestDaylightSaving(t *testing.T) {
	ics := feed(vevent("UID:s1", "DTSTART;TZID=America/Los_Angeles:20261026T100000", "DURATION:PT30M", "RRULE:FREQ=WEEKLY"))
	f := read(t, ics, day(2026, 10, 25, 0, 0), day(2026, 11, 8, 0, 0), "")
	if got := strings.Join(starts(f), ", "); got != "Mon Oct 26 10:00, Mon Nov 2 10:00" {
		t.Fatalf("across the change: %s", got)
	}
	if d := f.Events[1].Start.Sub(f.Events[0].Start); d != 7*24*time.Hour+time.Hour {
		t.Fatalf("a week plus the hour gained: %v", d)
	}
}

func TestDeclinedAllDayLinksAndRulesNotRead(t *testing.T) {
	ics := feed(
		vevent("UID:x1", "DTSTART:20261208T180000Z", "DTEND:20261208T183000Z", "SUMMARY:Vendor call",
			`ATTENDEE;CN="Sam Doe";PARTSTAT=DECLINED:mailto:Sam@Example.com`, "LOCATION:https://acme.zoom.us/j/123456789?pwd=abc."),
		vevent("UID:x2", "DTSTART;VALUE=DATE:20261208", "DTEND;VALUE=DATE:20261209", "SUMMARY:Out of office"),
		vevent("UID:x3", "DTSTART;TZID=Pacific Standard Time:20261208T130000", "DURATION:PT1H", "SUMMARY:Review",
			"DESCRIPTION:Join: https://teams.microsoft.com/l/meetup-join/19%3ameeting_abc%40thread.v2/0?context=%7b%22Tid%22%7d more"),
		vevent("UID:x4", "DTSTART;TZID=America/Los_Angeles:20261201T090000", "DURATION:PT1H", "SUMMARY:Planning",
			"RRULE:FREQ=MONTHLY;BYDAY=MO,TU,WE,TH,FR;BYSETPOS=-1"),
	)
	f := read(t, ics, day(2026, 12, 8, 0, 0), day(2026, 12, 9, 0, 0), "sam@example.com")
	byTitle := map[string]Event{}
	for _, e := range f.Events {
		byTitle[e.Title] = e
	}
	if v := byTitle["Vendor call"]; !v.Declined || v.Link != "https://acme.zoom.us/j/123456789?pwd=abc" {
		t.Errorf("declined, with its Zoom link: %+v", v)
	}
	if o := byTitle["Out of office"]; !o.AllDay || o.End.Sub(o.Start) != 24*time.Hour {
		t.Errorf("all day: %+v", o)
	}
	if r := byTitle["Review"]; !r.Start.Equal(day(2026, 12, 8, 13, 0)) || !strings.HasPrefix(r.Link, "https://teams.microsoft.com/l/meetup-join/19%3ameeting_abc") {
		t.Errorf("an Outlook zone name and a Teams link: %+v", r)
	}
	if _, ok := byTitle["Planning"]; ok || f.Skipped != 1 || f.Repeat != 1 {
		t.Errorf("a rule it does not read shows only its first meeting (Dec 1): %+v", f)
	}
}

// A daily meeting set up years ago still shows today, without walking every day since.
func TestAnOldDailyMeeting(t *testing.T) {
	ics := feed(vevent("UID:o1", "DTSTART;TZID=America/Los_Angeles:19990104T091500", "DURATION:PT15M", "RRULE:FREQ=DAILY;BYDAY=MO,TU,WE,TH,FR"))
	f := read(t, ics, day(2026, 12, 8, 0, 0), day(2026, 12, 9, 0, 0), "")
	if got := strings.Join(starts(f), ", "); got != "Tue Dec 8 09:15" {
		t.Fatalf("today: %s", got)
	}
}

func TestNotAFeed(t *testing.T) {
	if _, err := Read([]byte("<html>sign in</html>"), time.Now(), time.Now().Add(time.Hour), ""); err == nil {
		t.Fatal("a sign-in page read as a calendar")
	}
}

// A weekly meeting the organiser set in New York's zone shows at its Los Angeles time, the way Google's feed writes
// it (the Meet link in X-GOOGLE-CONFERENCE and again in the description, with a phone link after it).
func TestAMeetingSetInAnotherZone(t *testing.T) {
	ics := feed(vevent("UID:ny1", "DTSTART;TZID=America/New_York:20261013T140000", "DTEND;TZID=America/New_York:20261013T143000",
		"RRULE:FREQ=WEEKLY;BYDAY=TU", "SUMMARY:Bank data", "X-GOOGLE-CONFERENCE:https://meet.google.com/abc-defg-hij",
		`DESCRIPTION:Join with Google Meet: https://meet.google.com/abc-defg-hij\n\nJoin by phone\n(US) +1 555-0100 PIN: 1234\n\nMore phone numbers: https://tel.meet/abc-defg-hij?pin=1234`))
	f := read(t, ics, day(2026, 12, 8, 0, 0), day(2026, 12, 9, 0, 0), "")
	if got := strings.Join(starts(f), ", "); got != "Tue Dec 8 11:00" {
		t.Fatalf("2 PM in New York is 11 AM here: %s", got)
	}
	if e := f.Events[0]; e.Link != "https://meet.google.com/abc-defg-hij" || e.End.Sub(e.Start) != 30*time.Minute {
		t.Fatalf("%+v", e)
	}
}
