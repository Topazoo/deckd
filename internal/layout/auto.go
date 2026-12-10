package layout

import (
	"net/url"

	"github.com/topazoo/deckd/internal/auto"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/render"
)

// Auto-approve on the deck: a key on the MORE page and its own page. The page lists their open pull requests and
// what auto-approve makes of each, whether it is on or off, so you can see what it would approve before turning it
// on. Turning it on or off is a hold on the page's first key.

func init() {
	RegisterPage("autoapprove", autoPage)
}

// autoKey is the MORE page's auto-approve key; ok is false when the settings name no colleague.
func autoKey(in Input) (Key, bool) {
	a := in.Auto
	if !a.Enabled {
		return Key{}, false
	}
	k := Key{Face: face.Key{Kind: face.Tile, Icon: "shield-check", Name: "AUTO-APPROVE " + a.Name, State: "OFF", Lane: face.Quiet, Mark: face.MarkPage},
		Tap: &Action{Kind: "view", View: "autoapprove", Label: "auto-approve"}, Ident: "more:auto"}
	if a.On {
		k.Face.State, k.Face.Lane = "ON TILL "+clock(a.Until), face.Work
	}
	return k, true
}

// autoPage: the switch, then their pull requests, the ones it would approve first.
func autoPage(in Input) (title, state string, keys []Key) {
	a := in.Auto
	if !a.Enabled {
		return "AUTO-APPROVE", "NOT SET UP", []Key{flatKey("gear", "NOT SET UP", "SETTINGS: AUTOAPPROVE", face.Quiet, "auto:unset")}
	}
	title, state = "AUTO-APPROVE "+a.Name, "OFF"
	h := itoa(a.Hours)
	sw := Key{Face: face.Key{Kind: face.Tile, Icon: "shield-check", Name: "TURN ON FOR " + h + " HOURS", State: "HOLD 1 SECOND", Lane: face.Quiet},
		Tap:    &Action{Kind: "say", Lines: []string{"HOLD TO APPROVE", a.Name + "'S PRS", "REVIEW BOT", "APPROVED"}},
		Hold:   &Action{Kind: "autoApprove", Label: "turn on auto-approve " + a.Name},
		HoldMs: int(DoHold.Milliseconds()), Ident: "auto:on"}
	if a.On {
		state = "ON TILL " + clock(a.Until)
		sw = Key{Face: face.Key{Kind: face.Tile, Icon: "shield-check", Name: "TURN OFF", State: "HOLD 1 SECOND", Lane: face.Work},
			Tap:    &Action{Kind: "say", Lines: []string{"HOLD TO STOP", "APPROVING", a.Name + "'S PRS"}},
			Hold:   &Action{Kind: "autoApproveStop", Label: "turn off auto-approve " + a.Name},
			HoldMs: int(DoHold.Milliseconds()), Ident: "auto:off"}
		if n := len(a.Approved); n > 0 {
			state += ", " + itoa(n) + " DONE"
		}
	} else if a.Stopped != "" {
		state = a.Stopped
	}
	keys = append(keys, sw)
	if a.Err != "" {
		keys = append(keys, flatKey("warning", a.Err, "TRIES AGAIN SOON", face.Stall, "auto:err"))
	}
	if a.At.IsZero() && a.Err == "" {
		keys = append(keys, flatKey("hourglass-medium", "READING GITHUB", "", face.Quiet, "auto:reading"))
	}
	done := 0
	for _, p := range a.PRs {
		if p.Status == auto.Mine || p.Status == auto.Approved {
			done++ // approved already: one key for all of them, so the ones that need something come first
			continue
		}
		word, lane := autoWord(p.Status, a.On)
		keys = append(keys, Key{Face: face.Key{Kind: face.Tile, Icon: "git-pull-request", Name: repoNumber(ShortRepo(p.Repo), itoa(p.Number), render.TileNameFits), State: word, Lane: lane, Mark: face.MarkOut},
			Tap: &Action{Kind: "url", URL: p.URL, Label: "open " + p.Key}, Ident: "auto:pr:" + p.Key})
	}
	if done > 0 {
		k := flatKey("check-circle", itoa(done)+" ALREADY APPROVED", "OPEN ON GITHUB", face.Quiet, "auto:done")
		k.Face.Kind, k.Face.Mark = face.Tile, face.MarkOut
		k.Tap = &Action{Kind: "url", URL: "https://github.com/pulls?q=" + url.QueryEscape(a.Search), Label: "open " + a.Name + "'s pull requests"}
		keys = append(keys, k)
	}
	if len(a.PRs) == 0 && !a.At.IsZero() && a.Err == "" {
		keys = append(keys, flatKey("check-circle", "NO OPEN PRS", "FROM "+a.Name, face.Quiet, "auto:none"))
	}
	return title, state, keys
}

// autoWord says what auto-approve makes of a pull request, in a few words.
func autoWord(s auto.Status, on bool) (string, face.Lane) {
	switch s {
	case auto.Approve:
		if on {
			return "APPROVING", face.Work
		}
		return "WOULD APPROVE", face.Turn
	case auto.Mine:
		return "YOU APPROVED", face.Quiet
	case auto.Approved:
		return "APPROVED", face.Quiet
	case auto.Waiting:
		return "BOT NOT YET", face.Quiet
	case auto.Comment:
		return "BOT: COMMENT", face.Quiet
	case auto.Changes:
		return "BOT: CHANGES", face.Quiet
	}
	return "CAN'T TELL", face.Quiet
}
