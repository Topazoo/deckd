package apps

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/config"
)

const (
	diaScript    = `application "Dia"`
	chromeScript = `application "Google Chrome"`
)

func twoBrowsers(f *fake, front *atomic.Value) *Poller {
	cfg := &config.Config{Browser: "Dia", Browsers: []string{"Dia", "Chrome"}, Tools: config.KnownTools}
	p := New(cfg, f.run, func() string { s, _ := front.Load().(string); return s }, nil)
	p.now = func() time.Time { return t0 }
	return p
}

// Each browser the settings list is read, and each tab names its browser. Dia's tabs come first, as the settings list
// it first. The tab you are looking at is in the browser in front; when you go to the other one, the first keeps
// when you were last on it. Tab ids are each browser's own: Dia's tab "1" is not Chrome's.
func TestEachBrowserIsReadAndItsTabsNameIt(t *testing.T) {
	f := &fake{rules: []rule{
		{match: diaScript, out: tabs(
			tabRec("w1", "d1", "true", "false", "https://github.com/acme/widgets/pull/10", "Widgets #10"),
			tabRec("w1", "1", "false", "false", "https://docs.example.com/q4", "Q4 roadmap"))},
		{match: chromeScript, out: tabs(
			tabRec("7", "1", "true", "false", "https://meet.google.com/abc-defg-hij", "Meet"),
			tabRec("7", "2", "false", "false", "https://mail.example.com/", "Inbox"))},
	}}
	var front atomic.Value
	front.Store("Google Chrome")
	p := twoBrowsers(f, &front)
	for _, r := range p.reads() {
		if r.kindOf() == "browser" {
			r.run(context.Background(), t0)
		}
	}
	d := p.State().Browser
	if len(d.Browsers) != 2 || d.Browsers[0].App != "Dia" || d.Browsers[1].App != "Google Chrome" || !d.Running() {
		t.Fatalf("reads: %+v", d.Browsers)
	}
	var refs []string
	for _, tab := range d.Tabs {
		refs = append(refs, tab.Ref())
	}
	if want := []string{"Dia/w1/d1", "Dia/w1/1", "Google Chrome/7/1", "Google Chrome/7/2"}; !slices.Equal(refs, want) {
		t.Fatalf("tabs %v, want %v", refs, want)
	}
	if d.Tabs[0].Front || !d.Tabs[2].Front || !d.Tabs[2].Seen.Equal(t0) || !d.Tabs[1].Seen.IsZero() {
		t.Fatalf("Chrome in front: %+v", d.Tabs)
	}
	front.Store("Dia")
	later := t0.Add(time.Minute)
	p.readTabs(context.Background(), "Dia", true, later)
	p.readTabs(context.Background(), "Google Chrome", false, later)
	d = p.State().Browser
	if !d.Tabs[0].Front || !d.Tabs[0].Seen.Equal(later) || d.Tabs[2].Front || !d.Tabs[2].Seen.Equal(t0) || !d.Tabs[1].Seen.IsZero() {
		t.Fatalf("Dia in front: %+v", d.Tabs)
	}
}

// A browser macOS has not let the deck read yet says so, and the other's tabs stay.
func TestARefusedBrowserLeavesTheOthersTabs(t *testing.T) {
	f := &fake{rules: []rule{
		{match: diaScript, out: tabs(tabRec("w1", "d1", "true", "false", "https://a.example/", "A"))},
		{match: chromeScript, out: "execution error: Not authorized to send Apple events to Google Chrome. (-1743)", err: errors.New("exit status 1")},
	}}
	var front atomic.Value
	p := twoBrowsers(f, &front)
	p.readTabs(context.Background(), "Dia", false, t0)
	if _, refused := p.readTabs(context.Background(), "Google Chrome", false, t0); !refused {
		t.Fatal("Chrome's refusal was not seen")
	}
	d := p.State().Browser
	if got := d.Refused(); !slices.Equal(got, []string{"Google Chrome"}) || !d.Running() || len(d.Tabs) != 1 || d.Tabs[0].App != "Dia" {
		t.Fatalf("refused %v running %v tabs %+v", got, d.Running(), d.Tabs)
	}
}

// A browser whose read hangs (macOS's "control it?" question waits for an answer) never holds up the other's tabs.
func TestASlowBrowserDoesNotHoldUpAnother(t *testing.T) {
	var diaReads atomic.Int32
	release := make(chan struct{})
	run := func(ctx context.Context, name string, args ...string) ([]byte, error) {
		cmd := name + " " + strings.Join(args, " ")
		switch {
		case strings.Contains(cmd, chromeScript):
			select {
			case <-release:
			case <-ctx.Done():
			}
			return []byte("NOTRUNNING"), nil
		case strings.Contains(cmd, diaScript):
			diaReads.Add(1)
			return []byte(tabs(tabRec("w1", "d1", "true", "false", "https://a.example/", "A"))), nil
		}
		return nil, errors.New("exit status 1")
	}
	cfg := &config.Config{Browser: "Dia", Browsers: []string{"Dia", "Google Chrome"}, Tools: config.KnownTools}
	p := New(cfg, run, nil, nil).Only("browser")
	var clock atomic.Int64
	clock.Store(t0.UnixNano())
	p.now = func() time.Time { return time.Unix(0, clock.Load()).UTC() }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for i := 0; i < 3; i++ {
		p.Poll(ctx)
		idle(t, p, "browser Dia")
		clock.Add(int64(tabsEvery))
	}
	if n := diaReads.Load(); n != 3 {
		t.Fatalf("Dia read %d times while Chrome's read hung, want 3", n)
	}
	if d := p.State().Browser; len(d.Tabs) != 1 || d.Tabs[0].App != "Dia" {
		t.Fatalf("Dia's tabs: %+v", d)
	}
	close(release)
	idle(t, p, "browser Google Chrome")
}

// Refresh("browser") asks every browser's read again, and Only("browser") keeps them all.
func TestRefreshAsksEveryBrowser(t *testing.T) {
	p := New(&config.Config{Browsers: []string{"Dia", "Google Chrome"}, Tools: config.KnownTools}, (&fake{}).run, nil, nil)
	later := t0.Add(time.Hour)
	p.next["browser Dia"], p.next["browser Google Chrome"], p.next["slack"] = later, later, later
	p.ask("browser")
	if !p.next["browser Dia"].IsZero() || !p.next["browser Google Chrome"].IsZero() || p.next["slack"].IsZero() {
		t.Fatalf("after asking for the browser: %v", p.next)
	}
}

// The settings may name a browser as its app does or in a word, in any case; one the deck cannot read is left out.
func TestBrowserNames(t *testing.T) {
	for name, want := range map[string]string{"Dia": "Dia", "dia": "Dia", "Chrome": "Google Chrome", "google chrome": "Google Chrome",
		"Edge": "Microsoft Edge", "brave": "Brave Browser", "Safari": "Safari", "Arc": "", "": ""} {
		if got := BrowserNamed(name); got != want {
			t.Errorf("BrowserNamed(%q) = %q, want %q", name, got, want)
		}
	}
	if got := TabBrowsers([]string{"Dia", "Chrome", "Google Chrome", "Arc"}); !slices.Equal(got, []string{"Dia", "Google Chrome"}) {
		t.Errorf("TabBrowsers: %v", got)
	}
	if ShortName("Google Chrome") != "CHROME" || ShortName("Microsoft Edge") != "EDGE" || ShortName("Brave Browser") != "BRAVE" || ShortName("Dia") != "DIA" {
		t.Error("short names")
	}
}

// A tab's press names its browser, window and tab; a browser the deck does not read, or an id it would not pass to a
// script, is refused.
func TestTabRefs(t *testing.T) {
	tab := Tab{App: "Google Chrome", Window: "7", ID: "1234"}
	app, w, id, ok := ParseRef(tab.Ref())
	if !ok || app != "Google Chrome" || w != "7" || id != "1234" {
		t.Fatalf("%q: %q %q %q %v", tab.Ref(), app, w, id, ok)
	}
	for _, bad := range []string{"Netscape/7/1", `Dia/w1/x" & quit`, "w1/t1", "Dia/w1", "/w1/t1", ""} {
		if _, _, _, ok := ParseRef(bad); ok {
			t.Errorf("took %q", bad)
		}
	}
}
