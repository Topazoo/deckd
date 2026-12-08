package actions

import (
	"context"
	"slices"
	"testing"

	"github.com/topazoo/deckd/internal/layout"
)

type askedHub struct{ names []string }

func (h *askedHub) Refresh(names ...string) { h.names = append(h.names, names...) }

// A refresh key reads the source it names, all the cheap ones when it names none, and says UNKNOWN for a name the deck
// does not have (it once answered READING and read nothing, whatever the key said).
func TestRefreshReadsWhatTheKeyNames(t *testing.T) {
	for _, c := range []struct {
		text, word string
		hub        []string
	}{
		{"github", "READING", []string{"github"}},
		{"", "READING", []string{"github", "agents", "focus"}},
		{"mic", "READING", nil}, // an apps read: not the hub's
		{"githb", "UNKNOWN", nil},
	} {
		env, _ := testEnv(t)
		hub := &askedHub{}
		env.Hub = hub
		out := env.Perform(context.Background(), layout.Action{Kind: "refresh", Text: c.text, Label: "refresh " + c.text}, false)
		if out.Word != c.word || out.OK != (c.word == "READING") || !slices.Equal(hub.names, c.hub) {
			t.Errorf("refresh %q: %+v, hub asked %q", c.text, out, hub.names)
		}
	}
}
