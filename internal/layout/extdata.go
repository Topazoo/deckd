package layout

import (
	"github.com/topazoo/deckd/internal/engine/gates"
	"github.com/topazoo/deckd/internal/engine/live"
)

// What an extension reads of the deck. Package wire builds the state it sends from these, so what an extension reads
// says what the deck's own keys say.

// InCall reports whether the deck shows a call's keys now: a Zoom call, a Meet or Teams call past its waiting room, or
// one the deck cannot read.
func InCall(in Input) bool { return callOn(in) }

// CommandInfo is one command a chat offered, as the COMMANDS page lists it.
type CommandInfo struct {
	Chat  string // the chat's id
	Kind  string // what the chat offered (commandKind): merge, apply, approve, deploy, release, sso, script, command, deployment or batch
	Verb  string // what its key says it does: MERGE, APPLY, RUN...
	Text  string // the command, without "! "
	Ready bool   // a hold on its key would run it now
	Why   string // when not ready, what its key says stops it (NEEDS A REVIEW); "" when its kind of hold is off
}

// Commands is every command the chats offered, newest chat first, each with whether a hold on its COMMANDS key would
// run it now: the same rules that key follows (commandKeyHold, and approveKeys for a run waiting for approval).
func Commands(in Input) []CommandInfo {
	cs := commandsOf(in)
	names := map[string]string{}
	var ss []live.SessionSnap
	for _, c := range cs {
		if _, ok := names[c.s.ID]; !ok {
			names[c.s.ID] = ""
			ss = append(ss, c.s)
		}
	}
	for id, n := range distinctNames(ss) {
		names[id] = n
	}
	out := make([]CommandInfo, 0, len(cs))
	for _, c := range cs {
		var hold *Action
		var no *Refusal
		if c.g.Gate.Kind == gates.Deploy {
			for _, k := range approveKeys(in, c, names[c.s.ID]) {
				if k.Hold != nil {
					hold, no = k.Hold, nil
					break
				}
				if no == nil {
					no = k.NoHold
				}
			}
		} else {
			hold, _, _, no = commandKeyHold(in, c, names[c.s.ID])
		}
		info := CommandInfo{Chat: c.s.ID, Kind: commandKind(c.g), Verb: firstNonEmpty(c.g.Offer.Verb, "RUN"), Text: c.g.Gate.Cmd,
			Ready: hold != nil}
		if !info.Ready && no != nil {
			info.Why = firstNonEmpty(no.Why, no.Word)
		}
		out = append(out, info)
	}
	return out
}

// commandKind is a command's kind as an extension reads it: what the chat offered, as the engine names it (merge;
// apply, an Atlantis apply; approve, gh pr review --approve; deploy, gh workflow run; release; sso, aws sso login;
// script; command, anything else; deployment, a GitHub run waiting for your approval), or batch for several merges or
// applies in one line. Extensions read it in place of the engine's gate kinds, which name most of these raw.
func commandKind(g live.GateSnap) string {
	switch {
	case g.Gate.Kind == gates.Batch:
		return "batch"
	case g.Offer.Kind != "":
		return g.Offer.Kind
	}
	return "command"
}
