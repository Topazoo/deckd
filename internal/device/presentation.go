package device

import (
	"github.com/topazoo/deckd/internal/layout"
	"time"
)

// Give a meeting its controls before any rendering or delayed action. The
// trigger is a property of the exact page, never its spelling or its content.
func (r *Runtime) yieldToCall(now time.Time) bool {
	r.homeEasel = ""
	if !layout.Policy(r.view.Name).YieldToCall {
		return false
	}
	clear(r.press[:])
	clear(r.taps)
	clear(r.says)
	r.stack = []layout.View{{Name: "home", Entered: now}}
	target := "call"
	if r.cfg.Cfg != nil && r.cfg.Cfg.Console {
		target = "consolemeeting"
	}
	r.view = layout.View{Name: target, Entered: now}
	// Target changes retain the short tap guard, without a timeout's long
	// Home guard that would eat the first deliberate mute press.
	r.timedHome = time.Time{}
	r.popAt = time.Time{}
	return true
}
