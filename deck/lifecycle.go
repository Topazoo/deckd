package deck

import (
	"github.com/topazoo/deckd/internal/intake/safe"
	"github.com/topazoo/deckd/internal/wire"
)

// PageOptions are applied at registration, before even the first frame.
// OnCall may be "yield" or empty for ordinary navigation. Events observe
// transitions on a separate worker. No callback decides whether a call wins.
type PageOptions struct {
	OnCall                              string
	OnShow, OnHide, OnSuspend, OnResume func(PageEvent)
}

// PageEvent identifies the selected instance of a page.
type PageEvent struct {
	Page   string
	Args   Args
	Reason string
}

// NewPageWithOptions registers a page with call policy and optional observers.
func NewPageWithOptions(name string, opts PageOptions, draw func(Deck, Args) Page, rows ...Layout) Opening {
	if opts.OnCall != "" && opts.OnCall != "yield" {
		panic("deck: unknown onCall policy")
	}
	o := NewPage(name, draw, rows...)
	var notify func(wire.PageEvent)
	if opts.OnShow != nil || opts.OnHide != nil || opts.OnSuspend != nil || opts.OnResume != nil {
		queue := make(chan wire.PageEvent, 64)
		go func() {
			for e := range queue {
				fn := map[string]func(PageEvent){"show": opts.OnShow, "hide": opts.OnHide, "suspend": opts.OnSuspend, "resume": opts.OnResume}[e.Kind]
				if fn != nil {
					safe.Do("page event "+name, func() { fn(PageEvent{Page: name, Args: argsOf(e.ID), Reason: e.Reason}) })
				}
			}
		}()
		notify = func(e wire.PageEvent) {
			select {
			case queue <- e:
			default:
			}
		}
	}
	wire.SetPagePolicy(name, opts.OnCall == "yield", notify)
	return o
}
