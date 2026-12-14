package apps

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestBrowserGuardBeforeSelectingAndReadbackAfterward(t *testing.T) {
	const wanted = "https://example.test/Guide?section=a%26b#Case-Sensitive"
	for _, name := range []string{"Dia", "Google Chrome", "Safari", "Microsoft Edge", "Brave Browser", "Vivaldi", "Chromium"} {
		b := browsers[name]
		guard := strings.Index(b.Focus, `return "changed"`)
		selectText := "set active tab index"
		switch name {
		case "Dia":
			selectText = "activate"
		case "Safari":
			selectText = "set current tab"
		}
		change := strings.Index(b.Focus, selectText)
		selected := strings.Index(b.Focus, `return "selected"`)
		back := strings.Index(b.Focus, "URL of observedTab")
		if !b.GuardURL || guard < 0 || change < guard || back <= change || selected <= back || strings.Count(b.Focus, "considering case") < 2 || !strings.Contains(b.Focus, "id of observedWindow") {
			t.Fatal(name, "missing guard or readback")
		}
		run := func(_ context.Context, exe string, args ...string) ([]byte, error) {
			if exe != osascript || len(args) != 5 || args[1] != b.Focus || args[2] != "11" || args[3] != "2" || args[4] != wanted || strings.Contains(args[1], wanted) {
				t.Fatal(name, "URL or IDs escaped their argument slots")
			}
			return []byte("changed"), nil
		}
		if err := FocusTabURL(context.Background(), run, name, "11", "2", wanted); !errors.Is(err, ErrTabChanged) {
			t.Fatal(name, err)
		}
	}
}

func TestBrowserTabReusePreservesFullDestination(t *testing.T) {
	const u = "https://example.test/repo/pull/7"
	d := Tabs{Tabs: []Tab{{ID: "wrong", URL: u + "#old", Window1: true}, {ID: "exact", URL: u + "?a=%23#Comment%2F2"}}}
	for want, ok := range map[string]bool{
		u + "?a=%23#Comment%2F2":                              true,
		"https://EXAMPLE.test/repo/pull/7/?a=%23#Comment%2F2": true,
		u + "?a=%23#Comment/2":                                false,
		u + "?a=%23#comment%2F2":                              false,
		u + "?a=%23":                                          false,
		u + "#Comment%2F2":                                    false,
		u + "#new":                                            false,
		u:                                                     false,
		"http://example.test/repo/pull/7?a=%23#Comment%2F2":       false,
		"https://user@example.test/repo/pull/7?a=%23#Comment%2F2": false,
	} {
		if got, found := TabFor(d, want); found != ok || found && got.ID != "exact" {
			t.Fatalf("request %q got %+v", want, got)
		}
	}
	if samePage(u) == samePage(u+"?") || samePage(u) == samePage(u+"#") {
		t.Fatal("lost an empty query or fragment")
	}
}

func TestSafariCannotFocusAReusedSlotWithoutAnAddress(t *testing.T) {
	run := func(context.Context, string, ...string) ([]byte, error) {
		t.Error("ran an unguarded focus")
		return nil, nil
	}
	for _, r := range []struct{ id, url string }{{"1", ""}, {"-1", "https://example.test/"}, {"0", "https://example.test/"}, {"2", "https://example.test/\n"}} {
		if _, err := SelectTab(context.Background(), run, "Safari", "11", r.id, r.url); err == nil {
			t.Error(r)
		}
	}
	p := newPoller(&fake{}, "Safari")
	rows := []Tab{{Window: "11", ID: "1", URL: "https://one.test", Active: true}, {Window: "12", ID: "1", URL: "https://two.test", Active: true}}
	p.markTabs("Safari", rows, true, t0)
	if rows[0].Seen != t0 || !rows[1].Seen.IsZero() {
		t.Fatal("Safari windows shared a slot")
	}
	rows[0].URL = "https://replacement.test"
	p.markTabs("Safari", rows, false, t0.Add(time.Minute))
	if !rows[0].Seen.IsZero() {
		t.Fatal("replacement inherited the previous page's visit")
	}
}

// Compiles only, never activates an app. Opt in on a Mac with scripting
// dictionaries installed. A headless test host may lack Launch Services.
func TestBrowserFocusScriptsCompile(t *testing.T) {
	if runtime.GOOS != "darwin" || os.Getenv("DECKD_COMPILE_BROWSERS") != "1" {
		t.Skip("opt-in AppleScript compilation")
	}
	for _, app := range []string{"Dia", "Google Chrome", "Safari"} {
		t.Run(app, func(t *testing.T) {
			if _, err := os.Stat("/Applications/" + app + ".app"); err != nil {
				t.Skip("not installed")
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "/usr/bin/osacompile", "-o", filepath.Join(t.TempDir(), "focus.scpt"), "-e", browsers[app].Focus)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v, %s", err, out)
			}
		})
	}
}
