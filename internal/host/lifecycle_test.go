package host

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/layout"
	"github.com/topazoo/deckd/internal/wire"
)

func TestPagePoliciesAreLocalAndCooperative(t *testing.T) {
	for _, bad := range []map[string]PagePolicy{
		{"other": {OnCall: "yield"}}, {"mine": {OnCall: "force"}}, {"mine": {}},
	} {
		if err := (Manifest{Protocol: Protocol, Pages: []string{"mine"}, PagePolicies: bad}).check(); err == nil {
			t.Fatal("accepted invalid policy", bad)
		}
	}
}

func TestExtensionSuspendsAndResumesWithoutStealingFocus(t *testing.T) {
	x := &ext{name: "test-policy", kick: func() {}, log: t.Logf}
	c := newConn()
	defer c.end()
	m := Manifest{Protocol: Protocol, Pages: []string{"graph", "detail"}, PageLifecycle: true, PagePolicies: map[string]PagePolicy{"graph": {OnCall: "yield"}}}
	if err := m.check(); err != nil {
		t.Fatal(err)
	}
	x.accept(c, m)
	graph := layout.View{Name: "test-policy:graph", ID: "cpu"}
	detail := layout.View{Name: "test-policy:detail"}
	defer layout.SetPagePolicy(graph.Name, layout.PagePolicy{})
	defer layout.SetPagePolicy(detail.Name, layout.PagePolicy{})
	if !layout.Policy(graph.Name).YieldToCall || layout.Policy(detail.Name).YieldToCall {
		t.Fatal("policy outside declared page")
	}
	var views layout.PageTracker
	expect := func(method, reason string) {
		t.Helper()
		select {
		case raw := <-c.out:
			var msg message
			var p pageTransition
			if json.Unmarshal(raw, &msg) != nil || json.Unmarshal(msg.Params, &p) != nil || msg.Method != method || p.Reason != reason || p.ID != graph.ID {
				t.Fatalf("got %s, wanted %s %s", raw, method, reason)
			}
		case <-time.After(time.Second):
			t.Fatal("missing " + method)
		}
	}
	show := func() {
		views.Observe(graph, false)
		x.pageKeys("graph", wire.State{ID: graph.ID})
		x.pageKeys("graph", wire.State{ID: graph.ID})
	}
	show()
	expect(mPageOpen, "")
	views.Observe(layout.View{Name: "consolemeeting"}, true)
	expect(mPageSuspend, "call")
	views.Observe(layout.View{Name: "home"}, false)
	if len(c.out) != 0 {
		t.Fatal("resumed on hangup without a press")
	}
	show()
	expect(mPageResume, "call")
	views.Observe(layout.View{Name: "home"}, false)
	expect(mPageClose, "")
	show()
	expect(mPageOpen, "")
	views.Observe(layout.View{Name: "consolemeeting"}, true)
	expect(mPageSuspend, "call")
	views.Observe(detail, false)
	x.pageKeys("detail", wire.State{})
	expect(mPageClose, "")
	<-c.out // opening the other page
	m.Pages = []string{"detail"}
	m.PagePolicies = nil
	x.accept(c, m)
	if layout.Policy(graph.Name).YieldToCall {
		t.Fatal("stale policy survived extension reload")
	}
}
