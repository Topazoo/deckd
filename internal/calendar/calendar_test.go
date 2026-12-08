package calendar

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestWatcher(t *testing.T) {
	now := day(2026, 12, 8, 9, 50)
	ics := feed(
		vevent("UID:1", "DTSTART;TZID=America/Los_Angeles:20261208T100000", "DURATION:PT30M", "SUMMARY:Standup", "LOCATION:https://meet.google.com/abc-defg-hij"),
		vevent("UID:2", "DTSTART;TZID=America/Los_Angeles:20261208T110000", "DURATION:PT30M", "SUMMARY:Declined",
			"ATTENDEE;PARTSTAT=DECLINED:mailto:me@example.com"),
		vevent("UID:3", "DTSTART;VALUE=DATE:20261208", "SUMMARY:Holiday"),
		vevent("UID:4", "DTSTART;TZID=America/Los_Angeles:20261210T100000", "DURATION:PT30M", "SUMMARY:Thursday"),
	)
	var src Source = func(ctx context.Context) ([]byte, error) { return ics, nil }
	w := New(func(ctx context.Context) ([]byte, error) { return src(ctx) }, "me@example.com", nil)
	w.now = func() time.Time { return now }
	w.Check(context.Background())
	st := w.State()
	if !st.Enabled || st.Err != "" || len(st.Events) != 1 || st.Events[0].Title != "Standup" {
		t.Fatalf("the next day's timed meetings you did not decline: %+v", st)
	}
	src = func(ctx context.Context) ([]byte, error) { return nil, errors.New("exit 6") }
	w.Check(context.Background())
	if st := w.State(); st.Err != "CAN'T READ CALENDAR" || len(st.Events) != 1 {
		t.Fatalf("a failed read keeps the meetings and says so: %+v", st)
	}
	src = func(ctx context.Context) ([]byte, error) { return nil, ErrNoFeed }
	w.Check(context.Background())
	if st := w.State(); st.Enabled || len(st.Events) != 0 {
		t.Fatalf("no feed: off: %+v", st)
	}
	src = func(ctx context.Context) ([]byte, error) { return []byte("<html>"), nil }
	w.Check(context.Background())
	if st := w.State(); st.Err != "NOT A CALENDAR" {
		t.Fatalf("a page that is not a feed: %+v", st)
	}
}
