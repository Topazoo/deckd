package model

import (
	"net/url"
	"regexp"
	"strings"
)

// linkRx finds each https link in a reply, up to the first character no run's address holds (a query, a fragment,
// a bracket, markdown's asterisks). It names no host: runOffer reads each link with net/url, which decides whether it
// is a GitHub Actions run, so a host the pattern half matched can never pass.
var linkRx = regexp.MustCompile(`https://[\w.-]+(?:/[\w.-]+)*`)

// maxRunLinks is how many runs one reply can offer. A reply that asks you to approve a deployment names one run (note
// 96: "Approve it here: <link>"), at its end, like the commands it leaves; a CI report can name many more, and each
// offered run is read from GitHub until it completes. The last ones are kept.
const maxRunLinks = 3

// RunLinksIn finds the GitHub Actions runs a reply links to, with or without a job or an attempt after the run
// (.../actions/runs/123/job/456), each once, as offers of kind "deployment": whether one waits for your approval is
// GitHub's to say (the deck reads the run), not the reply's words. Cmd is the run's own address.
func RunLinksIn(text string) []Offer {
	var out []Offer
	seen := map[string]bool{}
	for _, m := range linkRx.FindAllString(text, -1) {
		o, ok := runOffer(urlTail.ReplaceAllString(m, ""))
		if !ok || seen[o.Cmd] {
			continue
		}
		seen[o.Cmd] = true
		out = append(out, o)
	}
	if len(out) > maxRunLinks {
		out = out[len(out)-maxRunLinks:]
	}
	return out
}

// runOffer reads one link: https://github.com/OWNER/REPO/actions/runs/ID, then optionally job/N or attempts/N.
func runOffer(link string) (Offer, bool) {
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "https" || u.Host != "github.com" || u.User != nil {
		return Offer{}, false
	}
	p := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(p) < 5 || p[2] != "actions" || p[3] != "runs" || !digits(p[4]) || !nameRx.MatchString(p[0]) || !nameRx.MatchString(p[1]) {
		return Offer{}, false
	}
	switch rest := p[5:]; {
	case len(rest) == 0:
	case len(rest) == 2 && (rest[0] == "job" || rest[0] == "attempts") && digits(rest[1]):
	default:
		return Offer{}, false
	}
	repo := p[0] + "/" + p[1]
	return Offer{Kind: "deployment", Verb: "APPROVE", Repo: repo, Ref: p[4], Cmd: "https://github.com/" + repo + "/actions/runs/" + p[4]}, true
}

var nameRx = regexp.MustCompile(`^[\w.-]+$`)

// digits says whether s is a number of at most 18 digits, which an int64 always holds.
func digits(s string) bool {
	if s == "" || len(s) > 18 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// offersIn is everything a finished reply leaves you: its "! " commands, then the runs it links to.
func offersIn(text string) []Offer {
	return append(OffersIn(text), RunLinksIn(text)...)
}
