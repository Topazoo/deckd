package layout

import (
	"fmt"
	"strings"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/face"
)

func init() { RegisterPage("consoleaws", consoleAWSPage) }

const roleFreshness = 12 * time.Minute // role polls run every ten minutes

type awsOverview struct {
	session, status, detail string
	lane                    face.Lane
	profiles                []string
	groups                  map[string][]string
	reason                  map[string]string
}

// Join by configured profile, never by array position. An old success, a
// missing check or an offline CLI is not a current permission decision.
func awsAccess(in Input) awsOverview {
	v := awsOverview{session: in.Cfg.SSO(), groups: map[string][]string{}, reason: map[string]string{}, lane: face.Quiet}
	if v.session == "" {
		v.status, v.detail = "No SSO", "Not set up"
		return v
	}
	switch {
	case !nowKnown(in, "sso") || in.Snap.SSOUnsure:
		v.status = "SSO unknown"
	case in.Snap.SSO.IsZero():
		v.status = "Signed out"
	case !in.Snap.SSO.After(in.Now):
		v.status = "Expired"
	default:
		v.status = "Signed in"
	}
	checked := map[string]apps.Role{}
	for _, r := range in.Apps.AWS.Roles {
		checked[r.Profile] = r
	}
	fresh := func(at time.Time) bool { return !at.IsZero() && !at.After(in.Now) && in.Now.Sub(at) < roleFreshness }
	for _, name := range in.Cfg.AWSRoleProfiles() {
		if _, seen := v.reason[name]; seen {
			continue
		}
		v.profiles = append(v.profiles, name)
		r, ok := checked[name]
		group, reason := "unknown", "Unchecked"
		switch {
		case v.status == "Signed out" || v.status == "Expired":
			reason = v.status
		case !in.Cfg.ToolOn("aws"):
			reason = "Checks off"
		case !ok:
		case !fresh(in.Apps.AWS.At) || !r.At.IsZero() && !fresh(r.At):
			reason = "Stale check"
		case r.OK && r.Err == "":
			group, reason = "active", "Active"
		case r.Err == "NO ACCESS":
			group, reason = "denied", "Denied"
		case r.Err == "SIGNED OUT":
			reason = "Signed out"
		default:
			reason = "Check failed"
		}
		v.groups[group] = append(v.groups[group], name)
		v.reason[name] = reason
	}
	n := len(v.profiles)
	switch {
	case v.status == "Expired" || v.status == "Signed out":
		v.detail, v.lane = v.status, face.Stall
	case n == 0:
		v.detail = "No roles"
	case !in.Cfg.ToolOn("aws"):
		v.detail = "Checks off"
	case len(v.groups["unknown"]) == n:
		v.detail = "Unverified"
		if !in.Apps.AWS.At.IsZero() && !fresh(in.Apps.AWS.At) {
			v.detail = "Stale checks"
		}
	default:
		v.detail = fmt.Sprintf("%d/%d active", len(v.groups["active"]), n)
		if len(v.groups["active"]) > 0 {
			v.lane = face.Work
		}
	}
	return v
}

func consoleAWS(in Input) Key {
	v := awsAccess(in)
	return hubKey("consoleaws", "cloud", "AWS", v.detail, v.lane)
}

func awsConsoleRole(in Input, v awsOverview, profile string) Key {
	account, role := in.Cfg.AWSProfile(profile)
	link := in.Cfg.AWSConsoleURL(account, role)
	label := firstNonEmpty(in.Cfg.AWS.Accounts[account], profile)
	words := roleWords(role, in.Cfg.AWS.RoleDrop)
	if label != profile && words != "" {
		label += " " + words
	}
	label = strings.NewReplacer("-", " ", "_", " ").Replace(label)
	state := v.reason[profile]
	k := flatKey("", label, state, face.Quiet, "consoleaws:role:"+profile)
	switch state {
	case "Active":
		k.Face.Lane = face.OK
	case "Denied":
		k.Face.Lane = face.Warn
	}
	if link == "" {
		k.Face.State = "No role link"
		return k
	}
	k.Face.Kind, k.Face.Mark = face.Tile, face.MarkOut
	k.Tap = &Action{Kind: "url", URL: link, Label: "AWS console " + profile}
	return k
}

func consoleAWSPage(in Input) (string, string, []Key) {
	v := awsAccess(in)
	var items []Key
	groups := []struct {
		id, name, icon string
		lane           face.Lane
	}{
		{"active", "Active", "check-circle", face.OK},
		{"denied", "Denied", "lock-key", face.Warn},
		{"unknown", "Unverified", "question", face.Quiet},
	}
	for _, g := range groups {
		if in.View.ID == g.id {
			var roles []Key
			for _, p := range v.groups[g.id] {
				roles = append(roles, awsConsoleRole(in, v, p))
			}
			if len(roles) == 0 {
				roles = append(roles, flatKey(g.icon, "No roles", g.name, face.Quiet, "consoleaws:none"))
			}
			return "AWS", g.name, roles
		}
		k := hubKey("consoleaws", g.icon, g.name, "", g.lane)
		k.Ident = "consoleaws:" + g.id
		k.Tap.ID = g.id
		k.Face.Kind, k.Face.Lines, k.Face.Name, k.Face.State = face.Count, []string{g.name}, itoa(len(v.groups[g.id])), ""
		items = append(items, k)
	}
	refresh := flatKey("circle-notch", "Recheck", "No roles", face.Quiet, "consoleaws:refresh")
	switch {
	case !in.Cfg.ToolOn("aws"):
		refresh.Face.State = "Checks off"
	case len(v.profiles) > 0:
		refresh.Face.Kind = face.Tile
		refresh.Face.State = "Not checked"
		if !in.Apps.AWS.At.IsZero() && !in.Apps.AWS.At.After(in.Now) {
			refresh.Face.State = "Just now"
			if age := in.Now.Sub(in.Apps.AWS.At); age >= time.Minute {
				refresh.Face.State = Age(age) + " ago"
			}
		}
		refresh.Tap = &Action{Kind: "refresh", Text: "aws", Label: "recheck AWS roles"}
	}
	portal := flatKey("key", "Access", "No portal", face.Quiet, "consoleaws:portal")
	if config.WebURL(in.Cfg.AWSPortal) {
		portal = urlKey("key", "Access", "AWS portal", in.Cfg.AWSPortal, "consoleaws:portal")
	}
	sign := flatKey("fingerprint", "Sign in", v.status, face.Quiet, "consoleaws:signin")
	if v.session != "" {
		sign.Face.Kind, sign.Face.Mark = face.Tile, face.MarkOut
		sign.Tap = &Action{Kind: "sso", Label: "AWS SSO sign in"}
		if v.status == "Signed in" {
			sign.Face.Name = "Renew SSO"
		}
		if v.lane == face.Stall {
			sign.Face.Lane = face.Stall
		}
	}
	items = append(items, refresh, portal, sign)
	for _, l := range in.Cfg.AWS.Links {
		items = append(items, linkKey(l, "consoleaws:link:"))
	}
	if len(v.profiles) == 0 {
		items = append(items, flatKey("gear", "Profiles", "None found", face.Warn, "consoleaws:missing"))
	}
	// Keep active role destinations one tap away. The three group pages
	// retain every role even if links and controls fill this overview.
	for _, p := range v.groups["active"] {
		items = append(items, awsConsoleRole(in, v, p))
	}
	return "AWS", v.detail, items
}
