package config

import (
	"strings"
	"testing"
)

func TestAutoApproveSettings(t *testing.T) {
	ok := AutoApprove{Name: "sam", Author: "sam-dev", Owners: []string{"acme"}, Bot: "sam-dev", Marker: "acme-bot review"}
	c := Config{AutoApprove: ok}
	c.fillAuto()
	if a := c.AutoApprove; a.Author != "sam-dev" || a.Name != "SAM" || a.Hours != 5 || len(c.problems) != 0 {
		t.Fatalf("a good setting: %+v %v", a, c.problems)
	}
	for name, bad := range map[string]func(*AutoApprove){
		"author":     func(a *AutoApprove) { a.Author = "sam dev; rm" },
		"bot":        func(a *AutoApprove) { a.Bot = "" },
		"owners":     func(a *AutoApprove) { a.Owners = nil },
		"owner":      func(a *AutoApprove) { a.Owners = []string{"acme", "a/b"} },
		"marker":     func(a *AutoApprove) { a.Marker = "two\nlines" },
		"no marker":  func(a *AutoApprove) { a.Marker = " " },
		"long owner": func(a *AutoApprove) { a.Owners = []string{strings.Repeat("a", 50)} },
	} {
		a := ok
		bad(&a)
		c := Config{AutoApprove: a}
		c.fillAuto()
		if c.AutoApprove.Author != "" || len(c.problems) != 1 || !strings.Contains(c.problems[0], "auto-approve is off") {
			t.Errorf("%s: %+v %v", name, c.AutoApprove, c.problems)
		}
	}
	c = Config{AutoApprove: AutoApprove{Author: "a-very-long-login-name", Owners: []string{"acme"}, Bot: "b", Marker: "m", Hours: 40}}
	c.fillAuto()
	if a := c.AutoApprove; a.Name != "THEIR PRS" || a.Hours != 5 {
		t.Fatalf("defaults: %+v", a)
	}
}

func TestCalendarEmail(t *testing.T) {
	c := Config{CalendarEmail: "sam@example.com"}
	c.fill()
	if c.CalendarEmail != "sam@example.com" || len(c.problems) != 0 {
		t.Fatalf("a good address: %q %v", c.CalendarEmail, c.problems)
	}
	c = Config{CalendarEmail: "sam at example"}
	c.fill()
	if c.CalendarEmail != "" || len(c.problems) != 1 || !strings.Contains(c.problems[0], "calendarEmail") {
		t.Fatalf("a bad address is dropped and said: %q %v", c.CalendarEmail, c.problems)
	}
}
