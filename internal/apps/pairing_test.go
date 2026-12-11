package apps

import (
	"context"
	"errors"
	"testing"
)

// pairingCalls is a call source with a browser waiting to pair.
type pairingCalls struct {
	fakeCalls
	code     string
	accepted []string
}

func (p *pairingCalls) Waiting() (string, string, bool) { return p.code, "Dia", p.code != "" }
func (p *pairingCalls) Accept(code string) error {
	if code != p.code {
		return ErrOtherCode
	}
	p.accepted = append(p.accepted, code)
	p.code = ""
	return nil
}

// The call read carries a browser waiting to pair into the state, for the deck's key, and drops it once it is gone; a
// hold passes its code to the source, which pairs only the browser that still shows it. A source that does not pair
// says there is no pairing.
func TestABrowserWaitingToPair(t *testing.T) {
	src := &pairingCalls{code: "123 456"}
	p := newPoller(&fake{}, "")
	p.SetCalls(src)
	ctx := context.Background()
	if changed, _ := p.readCall(ctx, t0); !changed || p.State().Pairing != (Pairing{Code: "123 456", Browser: "Dia"}) {
		t.Fatalf("waiting: %+v", p.State().Pairing)
	}
	if err := p.AcceptPairing("000 000"); !errors.Is(err, ErrOtherCode) {
		t.Fatalf("another code: %v", err)
	}
	if err := p.AcceptPairing("123 456"); err != nil || len(src.accepted) != 1 {
		t.Fatalf("the code: %v %v", err, src.accepted)
	}
	if changed, _ := p.readCall(ctx, t0); !changed || p.State().Pairing != (Pairing{}) {
		t.Fatalf("paired: %+v", p.State().Pairing)
	}
	p2 := newPoller(&fake{}, "")
	p2.SetCalls(&fakeCalls{})
	if err := p2.AcceptPairing("123 456"); !errors.Is(err, ErrNoPairing) {
		t.Fatalf("a source that does not pair: %v", err)
	}
}
