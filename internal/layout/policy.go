package layout

import "sync"

// PagePolicy is registration metadata, available before the first page
// callback or wire reply. Privacy, presentation and content are independent.
type PagePolicy struct {
	YieldToCall bool
	Private     bool
	Easel       bool
	// Notify may only enqueue an event. No I/O or user code on the device loop.
	Notify func(PageEvent)
}

type PageEvent struct {
	Kind   string
	Page   string
	ID     string
	Reason string
}

var policies sync.Map

func SetPagePolicy(name string, policy PagePolicy) {
	if policy.Notify == nil && !policy.YieldToCall && !policy.Private && !policy.Easel {
		policies.Delete(name)
		return
	}
	policies.Store(name, policy)
}

func Policy(name string) PagePolicy {
	switch name {
	case "consoleeasel", "consoleeaseldetail", "consoleeaselinfo", "consoleeasels", "consoleexamples":
		return PagePolicy{YieldToCall: true, Private: true, Easel: true}
	}
	v, _ := policies.Load(name)
	p, _ := v.(PagePolicy)
	return p
}

// PageTracker observes the rendered path, not every transient change to the
// navigation stack. Only an intentional return can resume a suspended page.
type PageTracker struct {
	last      View
	suspended map[string]string
}

func (t *PageTracker) Observe(next View, interrupted bool) {
	old := t.last
	if next.Name == old.Name && next.ID == old.ID {
		return
	}
	t.last = next
	if p := Policy(old.Name); p.Notify != nil {
		event := PageEvent{Kind: "hide", Page: old.Name, ID: old.ID}
		if interrupted && p.YieldToCall {
			event.Kind, event.Reason = "suspend", "call"
			if t.suspended == nil {
				t.suspended = map[string]string{}
			}
			t.suspended[old.Name] = old.ID
		}
		p.Notify(event)
	}
	if p := Policy(next.Name); p.Notify != nil {
		event := PageEvent{Kind: "show", Page: next.Name, ID: next.ID}
		if id, ok := t.suspended[next.Name]; ok {
			delete(t.suspended, next.Name)
			if id == next.ID {
				event.Kind, event.Reason = "resume", "call"
			} else {
				p.Notify(PageEvent{Kind: "hide", Page: next.Name, ID: id})
			}
		}
		p.Notify(event)
	}
}
