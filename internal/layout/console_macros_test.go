package layout

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/dockerview"
	"github.com/topazoo/deckd/internal/prinbox"
)

func TestMacroPagingAndPressIdentity(t *testing.T) {
	in := inboxInput(t, 106)
	in.View = View{Name: "consolemacros", ID: "focus"}
	seen := map[string]bool{}
	for page := 0; page < 14; page++ {
		in.View.Page = page
		k := Layout(in)
		if k[0].Tap == nil || k[0].Tap.Kind != "back" || k[2].Face.Dim || k[2].Face.Name != "1 Copy" || k[3].Face.Name != "2 Open" || k[4].Face.State != "Hold 1s" {
			t.Fatal("lost controls", page)
		}
		for i := 5; i < 13; i++ {
			a := k[i].Hold
			if a == nil || a.Kind != "macro" {
				continue
			}
			if k[i].Tap == nil || k[i].Tap.Kind != "say" || k[i].HoldMs != 1000 || seen[a.ID] {
				t.Fatal("unlabelled or duplicate target", i)
			}
			seen[a.ID] = true
			if _, ok := ResolveMacro(in, a.Want, a.ID); !ok {
				t.Fatal("not routable", i)
			}
		}
		if k[14].Tap == nil || k[14].Tap.Page != (page+1)%14 || k[13].Tap == nil || k[13].Tap.Page != (page+13)%14 {
			t.Fatal("wrong neighbors", page)
		}
	}
	if len(seen) != 106 {
		t.Fatalf("reachable: %d", len(seen))
	}
	in.View = View{Name: "consolemacros", ID: "ci"}
	target := Layout(in)[5]
	if target.Hold == nil {
		t.Fatal("missing failing PR")
	}
	g := in.Ext[prinbox.Key].(prinbox.Snapshot)
	g.Authored.Rows[0].Checks = "pass"
	if _, ok := ResolveMacro(in, "ci", target.Hold.ID); ok {
		t.Fatal("old failure still runnable")
	}
	if k := Layout(in)[5]; k.Ident == target.Ident {
		t.Fatal("replacement target inherited hold")
	}
}

func TestMacroPrivacyAndStaleness(t *testing.T) {
	in := inboxInput(t, 2)
	in.Cfg.Browsers = []string{"Dia"}
	in.Apps.Browser = apps.Tabs{Browsers: []apps.BrowserRead{{App: "Dia", Running: true, At: t0}}}
	for i, u := range []string{"https://github.com/org/api/pull/1/files?secret=yes#fragment", "https://github.com/org/api/pull/11", "https://github.com/org/api/pull/1#private", "https://github.com.attacker.test/org/api/pull/2"} {
		in.Apps.Browser.Tabs = append(in.Apps.Browser.Tabs, apps.Tab{App: "Dia", Window: "44", ID: fmt.Sprint(i + 1), URL: u, Title: "Private Tab"})
	}
	in.Ext[dockerview.Key] = dockerview.Snapshot{At: t0, Rows: []dockerview.Container{{ID: strings.Repeat("a", 64), Name: "pg", State: "running", Ports: []dockerview.Port{{Host: "5434", Target: "5432", Protocol: "tcp"}}}}}
	in.View = View{Name: "consolemacros"}
	page := Layout(in)
	for _, i := range []int{5, 7, 8, 9} {
		if a := page[i].Tap; a == nil || a.Kind != "copy" || strings.Contains(a.Text, "private") || strings.Contains(a.Text, "secret") || strings.Contains(a.Text, "Private Tab") {
			t.Fatal("bad digest", i, a)
		}
	}
	if page[7].Tap.Text != "https://github.com/org/api/pull/1" || !strings.Contains(page[9].Tap.Text, "5434") {
		t.Fatal("clipboard values")
	}
	in.View.ID = "resume"
	k := Layout(in)[5]
	if k.Hold == nil {
		t.Fatal("missing resume")
	}
	in.Apps.Browser.Tabs[0].URL = "https://github.com/org/api/pull/1/commits"
	if _, ok := ResolveMacro(in, "resume", k.Hold.ID); ok {
		t.Fatal("URL changed but hold survived")
	}
	in.Now = in.Now.Add(10 * time.Minute)
	in.View.ID = ""
	stale := Layout(in)
	for _, i := range []int{2, 3, 4, 5, 6, 7, 9, 10, 12} {
		if stale[i].Tap != nil || stale[i].Hold != nil {
			t.Fatalf("stale data at %d", i)
		}
	}
}
