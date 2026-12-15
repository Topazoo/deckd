package actions

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/layout"
)

func TestConsoleFocusChecksAddressAndForegroundBeforeClaimingSuccess(t *testing.T) {
	const page = "https://example.org/Guide?token=fixture-only#Specific"
	for _, tc := range []struct {
		answer, front, word string
		ok                  bool
	}{
		{"changed", "", "TAB CHANGED", false},
		{"missing", "", "NO TAB", false},
		{"sent", "", "REQUEST SENT", true},
		{"ok", "", "REQUEST SENT", true},
		{"selected", "Dia", "REQUEST SENT", true},
		{"selected", "Safari", "FOCUSED", true},
	} {
		e, _ := testEnv(t)
		e.Cfg.Console = true
		launchReads := 0
		e.Run.Output = func(ctx context.Context, name string, args ...string) ([]byte, error) {
			switch name {
			case osascript:
				if len(args) != 5 || args[2] != "11" || args[3] != "2" || args[4] != page || !strings.Contains(args[1], `tell application "Safari"`) {
					t.Fatal("lost exact Safari window, slot or address")
				}
				return []byte(tc.answer), nil
			case "/usr/bin/lsappinfo":
				launchReads++
				return []byte(`"` + tc.front + `"`), nil
			}
			t.Fatalf("unexpected command %s", name)
			return nil, nil
		}
		out := e.Perform(context.Background(), layout.Action{Kind: "tab", ID: "Safari/11/2", TabURL: page, Label: "browser tab"}, false)
		if out.OK != tc.ok || out.Word != tc.word || (launchReads == 1) != (tc.answer == "selected") {
			t.Fatalf("%+v got %+v, front reads %d", tc, out, launchReads)
		}
		b, err := os.ReadFile(e.Receipts.Path())
		if err != nil || strings.Contains(string(b), "fixture-only") || strings.Contains(string(b), "example.org") {
			t.Fatalf("private address in receipt: %s %v", b, err)
		}
	}
}

func TestConsoleFocusRejectsUnboundAndDryRunSwitchesNothing(t *testing.T) {
	e, calls := testEnv(t)
	e.Cfg.Console = true
	for _, id := range []string{"Safari/11/2", "Dia/w1/x", "Google Chrome/7/4"} {
		a := layout.Action{Kind: "tab", ID: id}
		if out := e.Perform(context.Background(), a, false); out.OK || out.Word != "NO TAB" {
			t.Fatalf("bare %s: %+v", id, out)
		}
		a.TabURL = "https://example.test/#x"
		e.DryRun = true
		if out := e.Perform(context.Background(), a, false); !out.OK || out.Word != "DRY RUN" {
			t.Fatalf("dry run: %+v", out)
		}
		e.DryRun = false
	}
	if len(*calls) > 0 {
		t.Fatalf("switched a tab: %v", *calls)
	}
}

func TestConsoleLinksReuseExactURLAcrossBrowsersAndSkipStaleRows(t *testing.T) {
	e, calls := testEnv(t)
	e.Cfg.Console = true
	e.Cfg.Browsers = []string{"Dia", "Chrome"}
	const page = "https://example.test/doc?section=4#Title"
	e.Apps = apps.New(e.Cfg, func(_ context.Context, _ string, args ...string) ([]byte, error) {
		u := page
		if strings.Contains(args[1], `application "Dia"`) {
			u += "2"
		}
		return []byte("11\x1f2\x1ftrue\x1ffalse\x1f" + u + "\x1ftitle\x1e"), nil
	}, nil, nil).Only("browser")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	e.Apps.Poll(ctx)
	for len(e.Apps.State().Browser.Browsers) != 2 {
		if ctx.Err() != nil {
			t.Fatal("browser fixture timed out")
		}
		time.Sleep(time.Millisecond)
	}
	a := layout.Action{Kind: "url", URL: page}
	r := openURL(ctx, e, a)
	if !r.OK || r.Word != "REQUEST SENT" || len(*calls) != 1 {
		t.Fatalf("expected one reused tab: %+v %+v", r, *calls)
	}
	c := (*calls)[0]
	if c.name != osascript || len(c.args) != 5 || c.args[4] != page || !strings.Contains(c.args[1], `application "Google Chrome"`) {
		t.Fatalf("wrong browser or destination: %+v", c)
	}
	e.Now = func() time.Time { return time.Now().Add(time.Minute) }
	r = openURL(ctx, e, a)
	if !r.OK || r.Word != "REQUEST SENT" || len(*calls) != 2 || (*calls)[1].name != open || strings.Join((*calls)[1].args, " ") != "-a Dia "+page {
		t.Fatalf("stale tab or changed link: %+v %+v", r, *calls)
	}
}
