package apps

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// Zoom's Meeting menu says whether the screen is shared: "Stop Share" while it is, "Start Share" (or "Share Screen")
// while it is not, and with neither the deck cannot tell (""). A press clicks the item Zoom showed, by its whole name.
func TestZoomSharingReadFromItsMenu(t *testing.T) {
	for _, c := range []struct {
		items []string
		want  string
	}{
		{[]string{"Mute Audio", "Start Share"}, "off"},
		{[]string{"Mute Audio", "Share Screen..."}, "off"},
		{[]string{"Mute Audio", "Stop Share", "Pause Share"}, "on"},
		{[]string{"Stop Share", "Start Share"}, "on"},
		{[]string{"Start Share", "Stop Share"}, "on"},
		{[]string{"Mute Audio", "Start Video"}, ""},
		{[]string{"Share Screen…"}, "off"},
	} {
		f := &fake{rules: []rule{{match: "pgrep", out: "4242\n"}, {match: "System Events", out: strings.Join(c.items, unitSep)}}}
		p := newPoller(f, "")
		p.readCall(context.Background(), t0)
		if got := p.State().Call.Share; got != c.want {
			t.Errorf("%q: share %q, want %q", c.items, got, c.want)
		}
	}
	for _, c := range []struct {
		items []string
		click string
	}{
		{[]string{"Mute Audio", "Start Share"}, "Start Share"},
		{[]string{"Share Screen..."}, "Share Screen..."},
		{[]string{"Share Screen…"}, "Share Screen…"},
		{[]string{"Stop Share", "Pause Share"}, "Stop Share"},
	} {
		f := &fake{rules: []rule{{match: "pgrep", out: "4242\n"}, {match: "System Events", out: strings.Join(c.items, unitSep)}}}
		p := newPoller(f, "")
		p.readCall(context.Background(), t0)
		if err := p.Press(context.Background(), Share); err != nil {
			t.Fatal(err)
		}
		if last := f.ran[len(f.ran)-1]; !strings.Contains(last, `click menu item "`+c.click+`" of menu 1 of menu bar item "Meeting"`) {
			t.Errorf("%q: pressed with %q", c.items, last)
		}
	}
	f := &fake{rules: []rule{{match: "pgrep", out: "4242\n"}, {match: "System Events", out: "Mute Audio" + unitSep + "Start Video"}}}
	p := newPoller(f, "")
	p.readCall(context.Background(), t0)
	if err := p.Press(context.Background(), Share); err == nil || err.Error() != "NOT THERE" {
		t.Fatalf("a menu without sharing: %v", err)
	}
}

// The deck's log keeps Zoom's Meeting menu names, which the keys click and Zoom renames between versions: once when
// the call starts and again when sharing starts or stops, not on every read.
func TestZoomsMenuGoesToTheLog(t *testing.T) {
	f := &fake{rules: []rule{{match: "pgrep", out: "4242\n"}, {match: "System Events", out: "Mute Audio" + unitSep + "Start Share"}}}
	p := newPoller(f, "")
	var logged []string
	p.SetLog(func(format string, args ...any) { logged = append(logged, fmt.Sprintf(format, args...)) })
	p.readCall(context.Background(), t0)
	if len(logged) != 1 || logged[0] != "zoom: Meeting menu: Mute Audio, Start Share" {
		t.Fatalf("at the call's start: %q", logged)
	}
	p.readCall(context.Background(), t0.Add(time.Second))
	if len(logged) != 1 {
		t.Fatalf("the same menu again: %q", logged)
	}
	f.mu.Lock()
	f.rules[1].out = "Mute Audio" + unitSep + "Stop Share"
	f.mu.Unlock()
	if changed, _ := p.readCall(context.Background(), t0.Add(2*time.Second)); !changed {
		t.Fatal("sharing started, and the keys were not told")
	}
	if len(logged) != 2 || logged[1] != "zoom: Meeting menu: Mute Audio, Stop Share" {
		t.Fatalf("sharing started: %q", logged)
	}
	f.mu.Lock()
	f.rules[1].out = "Unmute Audio" + unitSep + "Stop Share"
	f.mu.Unlock()
	p.readCall(context.Background(), t0.Add(3*time.Second))
	if len(logged) != 2 {
		t.Fatalf("only the mic changed: %q", logged)
	}
}
