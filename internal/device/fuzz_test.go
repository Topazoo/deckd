package device

import (
	"testing"
)

// The Stream Deck app's messages reach Handle as they come. No event, context or position may panic the runtime.
func FuzzHandle(f *testing.F) {
	for _, e := range []string{"willAppear", "willDisappear", "keyDown", "keyUp", "systemDidWakeUp", "deviceDidConnect", "", "bogus"} {
		f.Add(e, "ctx3", 2, 1, true)
	}
	f.Add("willAppear", "", -1, 99, true)
	f.Add("keyDown", "never-seen", 0, 0, false)
	f.Fuzz(func(t *testing.T, event, context string, col, row int, coords bool) {
		g := newRig(t)
		ev := Event{Event: event, Context: context}
		if coords {
			ev.Payload.Coordinates = &struct {
				Column int `json:"column"`
				Row    int `json:"row"`
			}{col, row}
		}
		g.r.Handle(ev)
		g.r.Frame()
		g.r.Handle(Event{Event: "keyUp", Context: context})
		g.r.Frame()
	})
}
