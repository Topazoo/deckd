package actions

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/layout"
)

// meetPage stands in for the browser extension on a Meet page: a press clicks the page's button, and the page reports
// its new state a moment later (the extension answers about 300 ms after its click). A page that ignores the press
// never reports a change.
type meetPage struct {
	mu      sync.Mutex
	c       apps.Call
	pressed int
	ignore  bool
	report  func()
}

func (m *meetPage) Call() (apps.Call, bool) { m.mu.Lock(); defer m.mu.Unlock(); return m.c, true }

func (m *meetPage) Connected() bool { return true }

func (m *meetPage) Press(ctl apps.Control) error {
	m.mu.Lock()
	m.pressed++
	ignore := m.ignore
	m.mu.Unlock()
	if ignore {
		return nil
	}
	go func() {
		time.Sleep(300 * time.Millisecond)
		m.mu.Lock()
		switch ctl {
		case apps.Mic:
			m.c.Mic = other(m.c.Mic, "on", "off")
		case apps.Cam:
			m.c.Cam = other(m.c.Cam, "on", "off")
		case apps.Hand:
			m.c.Hand = other(m.c.Hand, "up", "down")
		}
		m.mu.Unlock()
		m.report()
	}()
	return nil
}

func other(s, a, b string) string {
	if s == a {
		return b
	}
	return a
}

func (m *meetPage) presses() int { m.mu.Lock(); defer m.mu.Unlock(); return m.pressed }

// inMeet is a deck in a Meet call on page.
func inMeet(t *testing.T, page *meetPage) (*Env, context.Context) {
	t.Helper()
	env, _ := testEnv(t)
	env.Run.Output = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return nil, errors.New("exit status 1") // no Zoom meeting
	}
	desk := apps.New(env.Cfg, apps.Runner(env.Run.Output), nil, nil).Only("call")
	page.report = func() { desk.Refresh("call") }
	desk.SetCalls(page)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go desk.Run(ctx)
	for deadline := time.Now().Add(3 * time.Second); desk.State().Call.App != "meet"; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("setup: the call was never read")
		}
	}
	env.Apps = desk
	return env, ctx
}

func meetCall(mic, cam, hand string) apps.Call {
	return apps.Call{App: "meet", URL: "https://meet.google.com/abc-defg-hij", Joined: true, Mic: mic, Cam: cam, Hand: hand, Leave: true}
}

// A call key's press says DONE once the call reports the state it was for, and only then (a mute that showed
// nothing read as one that had not worked). The key has turned over by then, so it reads DONE over MUTED.
func TestACallPressSaysWhatItDid(t *testing.T) {
	for _, c := range []struct{ ctl, want string }{
		{"mic", "off"},
		{"mic", "on"},
		{"cam", "off"},
		{"hand", "up"},
	} {
		page := &meetPage{c: meetCall(other(c.want, "on", "off"), other(c.want, "on", "off"), "down")}
		env, ctx := inMeet(t, page)
		out := env.Perform(ctx, layout.Action{Kind: "call", Text: c.ctl, Want: c.want}, false)
		got := callState(env.Apps.State().Call, apps.Control(c.ctl))
		if !out.OK || out.Word != "DONE" || page.presses() != 1 || got != c.want {
			t.Errorf("%s to %s: %+v after %d presses, the call reads %q; want DONE after 1", c.ctl, c.want, out, page.presses(), got)
		}
	}
}

// A press the call ignores (Meet's page lacks the button, Zoom ignores the click) says NO CHANGE as a failure, within
// a few seconds, instead of leaving MIC ON with no sign.
func TestACallPressThatChangesNothingSaysSo(t *testing.T) {
	page := &meetPage{ignore: true, c: meetCall("on", "on", "down")}
	env, ctx := inMeet(t, page)
	start := time.Now()
	out := env.Perform(ctx, layout.Action{Kind: "call", Text: "mic", Want: "off"}, false)
	if out.OK || out.Word != "NO CHANGE" {
		t.Fatalf("%+v, want NO CHANGE", out)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("it took %v to say so", d)
	}
}

// A press whose state is already there presses nothing: a mute tap that lands just after the host muted him must not
// unmute him, and neither must a second tap that lands after the first one worked.
func TestACallPressAlreadyDonePressesNothing(t *testing.T) {
	page := &meetPage{c: meetCall("off", "on", "down")}
	env, ctx := inMeet(t, page)
	out := env.Perform(ctx, layout.Action{Kind: "call", Text: "mic", Want: "off"}, false)
	if !out.OK || out.Word != "ALREADY" || page.presses() != 0 {
		t.Fatalf("%+v after %d presses, want ALREADY after none", out, page.presses())
	}
}

// A press with no way named flips a state it can read, and presses nothing over one it cannot.
func TestACallPressWithNoWayNamed(t *testing.T) {
	page := &meetPage{c: meetCall("on", "", "down")}
	env, ctx := inMeet(t, page)
	if out := env.Perform(ctx, layout.Action{Kind: "call", Text: "mic"}, false); !out.OK || out.Word != "DONE" || env.Apps.State().Call.Mic != "off" {
		t.Fatalf("mic: %+v, mic %q, want DONE and off", out, env.Apps.State().Call.Mic)
	}
	if out := env.Perform(ctx, layout.Action{Kind: "call", Text: "cam"}, false); out.OK || out.Word != "CAN'T TELL" || page.presses() != 1 {
		t.Fatalf("an unread camera: %+v after %d presses, want CAN'T TELL and no press", out, page.presses())
	}
}
