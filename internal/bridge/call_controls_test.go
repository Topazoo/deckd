package bridge

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
)

func TestPairedCallSnapshotAndPressAgree(t *testing.T) {
	b := New([]string{ExtensionID}, nil)
	b.now = func() time.Time { return t0 }
	cn := &conn{send: make(chan []byte, 4)}
	b.conns[cn] = true
	const url = "https://meet.google.com/abc-defg-hij"
	send := func(u, share string, joined bool) {
		data, err := json.Marshal(report{Type: "state", Session: "1", App: "meet", URL: u, Joined: joined, Share: share, Focus: true, Mic: "off", Leave: joined})
		if err != nil {
			t.Fatal(err)
		}
		b.receive(cn, data)
	}
	send(url, "off", true)
	send(url, "maybe", true)
	send(url, "on", false)
	c, ok := b.Call()
	if !ok || c.Share != "off" || !c.Focus || !c.Joined {
		t.Fatalf("got %+v", c)
	}
	for _, ctl := range []apps.Control{apps.Share, apps.Focus} {
		if err := b.PressFor(c, ctl); err != nil {
			t.Fatal(err)
		}
		var m map[string]string
		if err := json.Unmarshal(<-cn.send, &m); err != nil || m["control"] != string(ctl) || m["url"] != url || m["from"] != c.StateOf(ctl) {
			t.Fatalf("unexpected %s request: %v, %v", ctl, m, err)
		}
	}
	send(url, "on", true)
	if err := b.PressFor(c, apps.Share); err == nil {
		t.Fatal("stale start could stop an existing share")
	}
	send("https://meet.google.com/xyz-defg-hij", "off", true)
	for _, ctl := range []apps.Control{apps.Mic, apps.Leave, apps.Focus, apps.Share} {
		if err := b.PressFor(c, ctl); err == nil {
			t.Fatalf("sent %s to a different call", ctl)
		}
	}
	send(url, "", true)
	if err := b.Press(apps.Share); err == nil {
		t.Fatal("sent a share press with no share state")
	}
	send(url, "", false)
	if err := b.Press(apps.Mic); err == nil || len(cn.send) != 0 {
		t.Fatal("sent a call press into a lobby")
	}
}
