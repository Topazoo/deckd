package actions

import (
	"github.com/topazoo/deckd/internal/layout"
	"testing"
)

func TestConsoleShareUsesProviderIndependentPrompt(t *testing.T) {
	z := &zoomMenu{items: []string{"Mute Audio", "Start Share"}}
	e, ctx := inZoom(t, z, "off")
	e.Cfg.Console = true
	a := layout.Action{Kind: "call", Text: "share", Want: "on"}
	if got := e.Perform(ctx, a, false); got.OK || z.last() != "" {
		t.Fatal("unbound action ran", got)
	}
	a.ID = e.Apps.State().Call.ID()
	if got := e.Perform(ctx, a, false); !got.OK || got.Word != "CHECK PICKER" || z.last() != "Start Share" {
		t.Fatal(got)
	}
}
