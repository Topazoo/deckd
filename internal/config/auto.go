package config

import (
	"fmt"
	"regexp"
	"strings"
)

// AutoApprove approves one colleague's pull requests on your behalf while it is on: only those a review bot
// approved since their last commit. It is off until you turn it on with a hold on the deck, and turns itself off
// after Hours. An empty Author means there is no such key.
type AutoApprove struct {
	// Name is the words on the key, such as "CHRIS".
	Name string `json:"name"`
	// Author is their GitHub login: only pull requests they opened are approved.
	Author string `json:"author"`
	// Owners are the organisations whose repositories count.
	Owners []string `json:"owners"`
	// Bot is the login that posts the review bot's verdict comments, and Marker the text its verdict line starts
	// with, such as "my-review-bot review". The words after Marker on that line say the verdict: "approve",
	// "request changes" or "comment". Only a verdict comment from Bot counts.
	Bot    string `json:"bot"`
	Marker string `json:"marker"`
	// Hours is how long one hold keeps it on, 1 to 12. Default: 5.
	Hours int `json:"hours,omitempty"`
}

// githubLogin is a GitHub user or organisation name.
var email = regexp.MustCompile(`^[^@\s]{1,64}@[A-Za-z0-9.-]{1,253}\.[A-Za-z]{2,}$`)

var githubLogin = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$`)

// fillAuto checks autoApprove; anything wrong turns it off and says why.
func (c *Config) fillAuto() {
	a := &c.AutoApprove
	if a.Author == "" {
		return
	}
	bad := func(why string) {
		c.problems = append(c.problems, "autoApprove: "+why+"; auto-approve is off")
		*a = AutoApprove{}
	}
	switch {
	case !githubLogin.MatchString(a.Author):
		bad(fmt.Sprintf("author %q is not a GitHub login", a.Author))
		return
	case !githubLogin.MatchString(a.Bot):
		bad(fmt.Sprintf("bot %q is not a GitHub login", a.Bot))
		return
	case len(a.Owners) == 0 || len(a.Owners) > 10:
		bad("owners must name 1 to 10 organisations")
		return
	case strings.TrimSpace(a.Marker) == "" || len(a.Marker) > 80 || strings.ContainsAny(a.Marker, "\r\n"):
		bad("marker must be one line of at most 80 characters")
		return
	}
	for _, o := range a.Owners {
		if !githubLogin.MatchString(o) {
			bad(fmt.Sprintf("owner %q is not a GitHub organisation", o))
			return
		}
	}
	a.Name = strings.ToUpper(strings.TrimSpace(a.Name))
	if a.Name == "" || len([]rune(a.Name)) > 12 {
		a.Name = strings.ToUpper(a.Author)
		if len([]rune(a.Name)) > 12 {
			a.Name = "THEIR PRS"
		}
	}
	if a.Hours < 1 || a.Hours > 12 {
		a.Hours = 5
	}
}
