package bridge

import (
	"errors"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
)

func TestMultipleJoinedConnectionsAndWorkerSignals(t *testing.T) {
	b := New(nil, nil)
	now := t0
	b.now = func() time.Time { return now }
	a, z := &conn{send: make(chan []byte, 3)}, &conn{send: make(chan []byte, 3)}
	b.conns[a], b.conns[z] = true, true
	const state = `{"type":"state","app":"teams","url":"https://teams.microsoft.com/v2/","joined":true,"session":"1","mic":"off","leave":true}`
	b.receive(a, []byte(state))
	old, ok := b.Call()
	if !ok || old.Target == "" {
		t.Fatal("no target")
	}
	now = now.Add(time.Second)
	b.receive(z, []byte(state))
	for _, msg := range []string{state, `{"type":"state","ambiguous":true,"url":""}`} {
		b.receive(a, []byte(msg))
		if c, ok := b.Call(); !ok || !c.Multiple() || c.App != "" {
			t.Fatal(c)
		}
		if err := b.PressFor(old, apps.Mic); !errors.Is(err, apps.ErrMultipleCalls) {
			t.Fatal(err)
		}
		if err := b.Press(apps.Leave); !errors.Is(err, apps.ErrMultipleCalls) {
			t.Fatal(err)
		}
	}
	b.drop(a)
	if err := b.PressFor(old, apps.Mic); err == nil {
		t.Fatal("another browser inherited a press on the same URL")
	}
	cur, _ := b.Call()
	b.receive(z, []byte(`{"type":"state","app":"teams","url":"https://teams.microsoft.com/v2/","joined":true,"session":"2","mic":"off","leave":true}`))
	if err := b.PressFor(cur, apps.Leave); err == nil {
		t.Fatal("a new tab session inherited Leave")
	}
	if len(a.send) != 0 || len(z.send) != 0 {
		t.Fatal("queued a stale press")
	}
	now = now.Add(time.Minute)
	if _, ok := b.Call(); ok {
		t.Fatal("stale report survived")
	}
}

func TestLegacyBrowserReportsPresenceWithoutControl(t *testing.T) {
	b := New(nil, nil)
	b.now = func() time.Time { return t0 }
	a := &conn{send: make(chan []byte, 20)}
	b.conns[a] = true
	for _, tc := range []struct{ data, reason string }{
		{`{"type":"state","app":"meet","url":"https://meet.google.com/abc-defg-hij","joined":true,"mic":"on","cam":"off","hand":"down","leave":true}`, apps.ReloadExtension},
		{`{"type":"state","protocol":5,"session":"1","app":"meet","url":"https://meet.google.com/abc-defg-hij","joined":true,"mic":"on","cam":"off","hand":"down","leave":true,"reloadTab":true}`, apps.ReloadTab},
	} {
		b.receive(a, []byte(tc.data))
		c, ok := b.Call()
		if !ok || c.Err != tc.reason || !c.Joined || c.Mic != "" || c.Hand != "" || c.Share != "" || c.Cam != "" || c.Focus || c.Leave || c.URL != "" {
			t.Fatalf("unsafe legacy call %+v", c)
		}
		for _, ctl := range []apps.Control{apps.Mic, apps.Cam, apps.Hand, apps.Share, apps.Leave, apps.Focus} {
			if err := b.PressFor(c, ctl); err == nil || err.Error() != tc.reason {
				t.Fatalf("guarded %q: %v", ctl, err)
			}
			if err := b.Press(ctl); err == nil || err.Error() != tc.reason {
				t.Fatalf("direct %q: %v", ctl, err)
			}
		}
	}
	if len(a.send) != 0 {
		t.Fatal("enqueued legacy controls")
	}
	b.receive(a, []byte(`{"type":"state","url":""}`))
	if b.ReloadNeeded() != apps.ReloadExtension {
		t.Fatal("missed old idle worker")
	}
	b.receive(a, []byte(`{"type":"state","protocol":5,"url":""}`))
	if b.ReloadNeeded() != "" {
		t.Fatal("new worker still marked old")
	}
	b.receive(a, []byte(`{"type":"state","protocol":5,"session":"2","app":"meet","url":"https://meet.google.com/abc-defg-hij","joined":true,"mic":"on","leave":true}`))
	c, _ := b.Call()
	if c.NeedsReload() || c.Mic != "on" || b.PressFor(c, apps.Mic) != nil || len(a.send) != 1 {
		t.Fatalf("current controls didn't resume: %+v", c)
	}
}
