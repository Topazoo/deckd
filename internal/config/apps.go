package config

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// AWS is the AWS page: the roles it lists and names for their accounts.
type AWS struct {
	// Roles are profile names in ~/.aws/config, most used first: the AWS page lists them in this order (12 show).
	// Empty: every profile on the SSO session, in the file's order.
	Roles []string `json:"roles,omitempty"`
	// Accounts names account ids on the keys ("550000000000": "Dev CDE"). An account with no name shows its id.
	Accounts map[string]string `json:"accounts,omitempty"`
	// RoleDrop are words left out of role names on the keys, such as words that only repeat the account's name.
	RoleDrop []string `json:"roleDrop,omitempty"`
	// Links are pages the AWS page opens before the roles, such as a form that grants prod access.
	Links []Link `json:"links,omitempty"`
}

// Slack is the SLACK page: the workspace and the channels on it, most used first.
type Slack struct {
	Team     string         `json:"team"` // the workspace id (T...), from Slack's About this workspace
	Channels []SlackChannel `json:"channels,omitempty"`
}

// SlackChannel is a channel a key opens in the Slack app.
type SlackChannel struct {
	Name string `json:"name"` // the words on the key, such as "team-core"
	ID   string `json:"id"`   // the channel id (C...)
}

var (
	slackTeam    = regexp.MustCompile(`^T[A-Z0-9]{6,12}$`)
	slackChannel = regexp.MustCompile(`^[CDG][A-Z0-9]{6,12}$`)
	awsAccount   = regexp.MustCompile(`^\d{12}$`)
	awsRole      = regexp.MustCompile(`^[A-Za-z0-9+=,.@_-]{1,64}$`)
)

// SlackChannelURL is the link that opens a channel in the Slack app; "" when the ids are not well formed.
func SlackChannelURL(team, channel string) string {
	if !slackTeam.MatchString(team) || !slackChannel.MatchString(channel) {
		return ""
	}
	return "slack://channel?team=" + team + "&id=" + channel
}

// SlackOpenURL opens Slack on the workspace team, or Slack itself when team is not a workspace id.
func SlackOpenURL(team string) string {
	if !slackTeam.MatchString(team) {
		return "slack://open"
	}
	return "slack://open?team=" + team
}

func (c *Config) fillApps() {
	if c.Slack.Team != "" && !slackTeam.MatchString(c.Slack.Team) {
		c.problems = append(c.problems, fmt.Sprintf("slack.team %q is not a workspace id (T...); the Slack page is off", c.Slack.Team))
		c.Slack.Team = ""
	}
	chans := c.Slack.Channels[:0:0]
	for _, ch := range c.Slack.Channels {
		if !slackChannel.MatchString(ch.ID) || strings.TrimSpace(ch.Name) == "" || len([]rune(ch.Name)) > 40 {
			c.problems = append(c.problems, fmt.Sprintf("slack.channels: %q (%q) is not a channel id with a short name; left out", ch.Name, ch.ID))
			continue
		}
		chans = append(chans, ch)
	}
	c.Slack.Channels = chans
	for id, name := range c.AWS.Accounts {
		if !awsAccount.MatchString(id) || len([]rune(name)) > 24 {
			c.problems = append(c.problems, fmt.Sprintf("aws.accounts: %q is not a 12-digit account id with a short name; left out", id))
			delete(c.AWS.Accounts, id)
		}
	}
	roles := c.AWS.Roles[:0:0]
	for _, r := range c.AWS.Roles {
		if profileName.MatchString(r) {
			roles = append(roles, r)
		} else {
			c.problems = append(c.problems, fmt.Sprintf("aws.roles: %q is not a profile name; left out", r))
		}
	}
	c.AWS.Roles = roles
	c.AWS.Links = c.keepLinks("aws.links", c.AWS.Links)
	if c.CallRow < -1 || c.CallRow > 3 {
		c.problems = append(c.problems, fmt.Sprintf("callRow %d is not 1 to 3 (or -1 for never); the bottom row is used", c.CallRow))
		c.CallRow = 0
	}
}

// AWSRoleProfiles are the profiles the AWS page lists: the configured ones that are on the SSO session, in the
// configured order; when none are configured, every profile on the session.
func (c *Config) AWSRoleProfiles() []string {
	on := c.SSOProfiles()
	if len(c.AWS.Roles) == 0 {
		return on
	}
	ok := map[string]bool{}
	for _, p := range on {
		ok[p] = true
	}
	var out []string
	for _, r := range c.AWS.Roles {
		if ok[r] {
			out = append(out, r)
		}
	}
	return out
}

// AWSProfile reads a profile's account id and role name from ~/.aws/config.
func (c *Config) AWSProfile(name string) (account, role string) {
	f, err := os.Open(AWSConfigPath()) // #nosec G304 -- the person's own AWS config; only ids and role names are read
	if err != nil {
		return "", ""
	}
	defer f.Close()
	in := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "[") {
			in = line == "[profile "+name+"]" || (name == "default" && line == "[default]")
			continue
		}
		if !in {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch k, v = strings.TrimSpace(k), strings.TrimSpace(v); k {
		case "sso_account_id":
			if awsAccount.MatchString(v) {
				account = v
			}
		case "sso_role_name":
			if awsRole.MatchString(v) {
				role = v
			}
		}
	}
	return account, role
}

// AWSConsoleURL opens the AWS console in one role through the access portal; "" without a portal or a valid role.
func (c *Config) AWSConsoleURL(account, role string) string {
	if c.AWSPortal == "" || !awsAccount.MatchString(account) || !awsRole.MatchString(role) {
		return ""
	}
	u := strings.TrimSuffix(c.AWSPortal, "/") + "/#/console?account_id=" + account + "&role_name=" + role
	if !WebURL(u) {
		return ""
	}
	return u
}

// AWSConfigPath is the AWS CLI's config file: $AWS_CONFIG_FILE, else ~/.aws/config.
func AWSConfigPath() string {
	if p := os.Getenv("AWS_CONFIG_FILE"); filepath.IsAbs(p) {
		return p
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".aws", "config")
}
