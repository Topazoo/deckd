package layout

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/topazoo/deckd/internal/engine/gates"
	"github.com/topazoo/deckd/internal/engine/github"
	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/render"
)

// runStale is how old the deck's read of a run may be before a hold no longer approves it from the key: the hold
// reads the run again before it approves, but a key drawn from an old read may show an approval that is gone.
const runStale = 3 * time.Minute

// approveKeys are the keys of a run a chat linked to that waits for your approval (note 96): one per environment
// GitHub says you may approve, usually one. A tap opens the run on GitHub, to see what it would deploy; a hold
// approves it (approveHold). None for a run that waits on nobody, or on someone else.
func approveKeys(in Input, c command, name string) []Key {
	r := c.g.Run
	if c.g.Gate.Kind != gates.Deploy || r == nil {
		return nil
	}
	var out []Key
	for _, w := range r.Approvable() {
		out = append(out, approveKey(in, c, *r, w, name))
	}
	return out
}

func approveKey(in Input, c command, r github.WorkflowRun, w github.Waiting, name string) Key {
	k := Key{
		Face: face.Key{Kind: face.Tile, Icon: "shield-check", Name: approveName(r, w), State: "TAP: SEE THE RUN", Lane: face.Decide,
			Mark: face.MarkOut},
		Tap:   &Action{Kind: "url", URL: firstNonEmpty(r.URL, c.g.Gate.Cmd), Label: "open run " + r.Key},
		Ident: "approve:" + r.Key + ":" + strconv.FormatInt(w.EnvID, 10) + ":" + r.HeadSha,
	}
	var chat string
	k.Hold, k.HoldMs, k.Face.HoldWord, k.NoHold, chat = approveHold(in, c, r, w, name)
	if chat != "" {
		k.Ident += ":chat:" + chat
	}
	return k
}

// approveName names an approval by its repo and environment, as short as it must be to fit:
// APPROVE WIDGETS PRODUCTION, else APPROVE PRODUCTION.
func approveName(r github.WorkflowRun, w github.Waiting) string {
	env := strings.ToUpper(strings.TrimSpace(w.Env))
	repo := strings.ToUpper(ShortRepo(r.Repo))
	for _, n := range []string{"APPROVE " + repo + " " + env, "APPROVE " + env, "APPROVE " + repo} {
		if n = strings.Join(strings.Fields(n), " "); n != "APPROVE" && render.TileNameFits(n) {
			return n
		}
	}
	return "APPROVE A DEPLOY"
}

// approveHold is the hold of an approval key, with "deploy" in the settings' gates. It goes into the chat that linked
// the run when running in chats is on and the chat can take keys now, so the chat sees it done (note 88); a busy chat
// makes the key wait (CHAT IS BUSY), as a merge does; a chat the deck cannot type into (no tab, an older Claude Code)
// has the deck approve it itself. The handler reads the run again before either (gates.CheckedDeploy). chat is the
// chat it goes into, "" for the deck's own. With "deploy" off there is no hold: a long press opens the run, as a tap
// does.
func approveHold(in Input, c command, r github.WorkflowRun, w github.Waiting, name string) (hold *Action, ms int, word string, no *Refusal, chat string) {
	if !in.Cfg.GateOn(gates.Deploy) {
		return nil, 0, "", nil, ""
	}
	if age := in.Now.Sub(r.ReadAt); age > runStale {
		return nil, 0, "", &Refusal{Word: "CAN'T APPROVE", Why: fmt.Sprintf("GITHUB %dM OLD", int(age.Minutes()))}, ""
	}
	g := c.g.Gate
	g.EnvID, g.Env, g.MatchHead = w.EnvID, w.Env, r.HeadSha
	hold = &Action{Kind: "approveRun", Gate: &g, Label: "approve " + w.Env + " for run " + r.Key}
	if c.s.ID == "" || !in.Cfg.GateOn("run") {
		return hold, int(GateHold.Milliseconds()), "APPROVE", nil, ""
	}
	switch why := RunRefusal(c.s, ShellLine(append([]string{"gh"}, gates.ApproveArgs(g)...))); why {
	case "":
		hold.Session, hold.Tty, hold.Text = c.s.ID, c.s.Tty, c.g.Gate.Cmd
		hold.Label = "approve " + w.Env + " for run " + r.Key + " in " + name
		return hold, int(GateHold.Milliseconds()), "APPROVE", nil, c.s.ID
	case "CHAT IS BUSY":
		return nil, 0, "", &Refusal{Word: "CAN'T APPROVE", Why: why}, ""
	}
	return hold, int(GateHold.Milliseconds()), "APPROVE", nil, ""
}

// approvalOf is the one approval a chat waits on, when its only open offer is a run that waits for you on one
// environment: what its key's hold does (note 81).
func approvalOf(in Input, s live.SessionSnap, name string) (Key, bool) {
	cs := openOffers(s)
	if len(cs) != 1 || cs[0].Gate.Kind != gates.Deploy {
		return Key{}, false
	}
	ks := approveKeys(in, command{s, cs[0]}, name)
	if len(ks) != 1 {
		return Key{}, false
	}
	return ks[0], true
}
