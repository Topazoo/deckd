package actions

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/layout"
)

// zoomMenu stands in for Zoom's Meeting menu, as System Events reads it: clicking Stop Share stops sharing at once;
// clicking Start Share only opens Zoom's picker, so the menu stays as it was until something is picked.
type zoomMenu struct {
	mu      sync.Mutex
	items   []string
	clicked []string
}

func (z *zoomMenu) run(ctx context.Context, name string, args ...string) ([]byte, error) {
	z.mu.Lock()
	defer z.mu.Unlock()
	joined := strings.Join(args, " ")
	switch {
	case strings.HasSuffix(name, "pgrep"):
		return []byte("4242\n"), nil
	case strings.Contains(joined, "click menu item"):
		item := joined[strings.Index(joined, `click menu item "`)+len(`click menu item "`):]
		item = item[:strings.Index(item, `"`)]
		z.clicked = append(z.clicked, item)
		if item == "Stop Share" {
			z.items = []string{"Mute Audio", "Start Share"}
		}
		return nil, nil
	}
	return []byte(strings.Join(z.items, "\x1f")), nil
}

func (z *zoomMenu) last() string {
	z.mu.Lock()
	defer z.mu.Unlock()
	if len(z.clicked) == 0 {
		return ""
	}
	return z.clicked[len(z.clicked)-1]
}

// inZoom is a deck in a Zoom call whose Meeting menu is z.
func inZoom(t *testing.T, z *zoomMenu, share string) (*Env, context.Context) {
	t.Helper()
	env, _ := testEnv(t)
	desk := apps.New(env.Cfg, apps.Runner(z.run), nil, nil).Only("call")
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go desk.Run(ctx)
	for deadline := time.Now().Add(3 * time.Second); desk.State().Call.Share != share; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("setup: sharing read as %q, want %q", desk.State().Call.Share, share)
		}
	}
	env.Apps = desk
	return env, ctx
}

// SHARE SCREEN clicks Zoom's Start Share, which opens Zoom's picker of what to show: the press says PICK IN ZOOM at
// once rather than waiting for a share that starts only when he picks. Stopping waits for Zoom to stop, like mute.
func TestSharingTheScreenInZoom(t *testing.T) {
	z := &zoomMenu{items: []string{"Mute Audio", "Start Share"}}
	env, ctx := inZoom(t, z, "off")
	start := time.Now()
	out := env.Perform(ctx, layout.Action{Kind: "call", Text: "share", Want: "on"}, false)
	if !out.OK || out.Word != "PICK IN ZOOM" || z.last() != "Start Share" {
		t.Fatalf("starting: %+v, clicked %q", out, z.last())
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("starting waited %v for a share only the picker starts", d)
	}

	z = &zoomMenu{items: []string{"Mute Audio", "Stop Share"}}
	env, ctx = inZoom(t, z, "on")
	out = env.Perform(ctx, layout.Action{Kind: "call", Text: "share", Want: "off"}, false)
	if !out.OK || out.Word != "DONE" || z.last() != "Stop Share" || env.Apps.State().Call.Share != "off" {
		t.Fatalf("stopping: %+v, clicked %q, sharing %q", out, z.last(), env.Apps.State().Call.Share)
	}
	if out := env.Perform(ctx, layout.Action{Kind: "call", Text: "share", Want: "off"}, false); out.Word != "ALREADY" || len(z.clicked) != 1 {
		t.Fatalf("a second stop: %+v after %d clicks", out, len(z.clicked))
	}
}

// Meet's page shares nothing the deck reads, so a share press there presses nothing (the key brings Meet forward).
func TestSharingInMeetPressesNothing(t *testing.T) {
	page := &meetPage{c: meetCall("on", "on", "down")}
	env, ctx := inMeet(t, page)
	if out := env.Perform(ctx, layout.Action{Kind: "call", Text: "share", Want: "on"}, false); out.OK || out.Word != "CAN'T TELL" || page.presses() != 0 {
		t.Fatalf("%+v after %d presses", out, page.presses())
	}
	if out := env.Perform(ctx, layout.Action{Kind: "call", Text: "volume", Want: "on"}, false); out.OK || out.Word != "NO CONTROL" || page.presses() != 0 {
		t.Fatalf("a control the deck does not know: %+v after %d presses", out, page.presses())
	}
}
