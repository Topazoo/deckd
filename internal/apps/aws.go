package apps

import (
	"context"
	"os"
	"strings"
	"sync"
	"time"
)

// Role is one AWS role you sign in to: a profile in ~/.aws/config on the deck's SSO session. OK says the role
// answered (sts get-caller-identity) at the last check; Err says why not: NO ACCESS (the role is not yours right now,
// such as prod access that has to be requested), SIGNED OUT, or CAN'T CHECK.
type Role struct {
	Profile string    `json:"profile"`
	OK      bool      `json:"ok"`
	Err     string    `json:"err,omitempty"`
	At      time.Time `json:"at"`
}

// AWS is the roles at their last checks, in the order the settings give.
type AWS struct {
	Roles []Role    `json:"roles"`
	At    time.Time `json:"at"`
}

// awsRoles is how many roles are checked: the ones a page shows.
const awsRoles = 12

func (p *Poller) readAWS(ctx context.Context, now time.Time) bool {
	profiles := p.awsRoles()
	cli := p.awsCLI()
	if len(profiles) == 0 || cli == "" {
		return false
	}
	if len(profiles) > awsRoles {
		profiles = profiles[:awsRoles]
	}
	roles := make([]Role, len(profiles))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 3) // a few at a time: each is a separate AWS CLI start
	for i, prof := range profiles {
		wg.Add(1)
		go func(i int, prof string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			c, cancel := context.WithTimeout(ctx, 25*time.Second)
			defer cancel()
			out, err := p.run(c, cli, "sts", "get-caller-identity", "--profile", prof, "--output", "text", "--query", "Account")
			r := Role{Profile: prof, At: now, OK: err == nil}
			if err != nil {
				r.Err = roleRefusal(string(out))
			}
			roles[i] = r
		}(i, prof)
	}
	wg.Wait()
	if ctx.Err() != nil {
		return false // cut off by shutdown (or by deckd frame's wait): the unfinished roles say nothing about AWS
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	changed := len(roles) != len(p.st.AWS.Roles)
	for i := range roles {
		if !changed && (roles[i].OK != p.st.AWS.Roles[i].OK || roles[i].Err != p.st.AWS.Roles[i].Err || roles[i].Profile != p.st.AWS.Roles[i].Profile) {
			changed = true
		}
	}
	p.st.AWS = AWS{Roles: roles, At: now}
	return changed
}

// awsNext is how long until the roles are read again: awsEvery, but after a read that some role could not answer
// (CAN'T CHECK: often no network yet just after the Mac wakes, when the deck reads the roles again) 1, 2, 4 and 8
// minutes, then awsEvery. One read before the Wi-Fi came back used to show CAN'T CHECK for 10 minutes.
func (p *Poller) awsNext() time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	unanswered := false
	for _, r := range p.st.AWS.Roles {
		unanswered = unanswered || r.Err == "CAN'T CHECK"
	}
	if !unanswered {
		p.awsMisses = 0
		return awsEvery
	}
	next := refusedEvery << p.awsMisses
	if next >= awsEvery {
		return awsEvery
	}
	p.awsMisses++
	return next
}

// roleRefusal reads the AWS CLI's error. The CLI's words, not its exit code, tell a role that is not yours from a
// sign-in that ran out.
func roleRefusal(out string) string {
	l := strings.ToLower(out)
	switch {
	case strings.Contains(l, "forbiddenexception") || strings.Contains(l, "no access") || strings.Contains(l, "unauthorizedexception"):
		return "NO ACCESS"
	case strings.Contains(l, "token has expired") || strings.Contains(l, "sso session") || strings.Contains(l, "error loading sso token") || strings.Contains(l, "token for") && strings.Contains(l, "does not exist"):
		return "SIGNED OUT"
	}
	return "CAN'T CHECK"
}

func awsCLI() string {
	for _, p := range []string{"/opt/homebrew/bin/aws", "/usr/local/bin/aws"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}
