package layout

import (
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/auto"
	"github.com/topazoo/deckd/internal/face"
)

// Auto-approve: a MORE key when the settings name a colleague; its page shows the switch (a hold) and their pull
// requests with what it makes of each, the ones it would approve first, before it is ever turned on.
func TestAutoApprovePage(t *testing.T) {
	x := inp(t, snapOf(), NewMemory())
	x.View = View{Name: "more"}
	for _, k := range Layout(x) {
		if k.Ident == "more:auto" {
			t.Fatal("an auto-approve key with no colleague in the settings")
		}
	}
	x.Auto = auto.State{Enabled: true, Name: "SAM", Hours: 5, At: x.Now, PRs: []auto.PR{
		{Key: "acme/service-api#7", Repo: "acme/service-api", Number: 7, URL: "https://github.com/acme/service-api/pull/7", Status: auto.Approve},
		{Key: "acme/web#9", Repo: "acme/web", Number: 9, URL: "https://github.com/acme/web/pull/9", Status: auto.Comment},
		{Key: "acme/web#3", Repo: "acme/web", Number: 3, Status: auto.Approved},
		{Key: "acme/web#4", Repo: "acme/web", Number: 4, Status: auto.Mine},
	}, Search: "is:pr is:open author:sam-dev org:acme"}
	var more Key
	for _, k := range Layout(x) {
		if k.Ident == "more:auto" {
			more = k
		}
	}
	if more.Face.Name != "AUTO-APPROVE SAM" || more.Face.State != "OFF" || more.Tap == nil || more.Tap.View != "autoapprove" {
		t.Fatalf("the MORE key: %+v %+v", more.Face, more.Tap)
	}
	x.View = View{Name: "autoapprove"}
	k := Layout(x)
	if k[1].Face.Name != "AUTO-APPROVE SAM" || k[1].Face.State != "OFF" {
		t.Fatalf("title: %+v", k[1].Face)
	}
	if sw := k[2]; sw.Hold == nil || sw.Hold.Kind != "autoApprove" || sw.HoldMs != int(DoHold.Milliseconds()) || sw.Face.State != "HOLD 1 SECOND" || sw.Tap.Kind != "say" {
		t.Fatalf("the switch turns on with a hold and says so on a tap: %+v %+v %+v", sw.Face, sw.Hold, sw.Tap)
	}
	if p := k[3]; p.Face.State != "WOULD APPROVE" || p.Tap == nil || p.Tap.Kind != "url" || p.Tap.URL != "https://github.com/acme/service-api/pull/7" {
		t.Fatalf("a PR it would approve: %+v %+v", p.Face, p.Tap)
	}
	if p := k[4]; p.Face.State != "BOT: COMMENT" {
		t.Fatalf("a PR the bot commented on: %+v", p.Face)
	}
	if d := k[5]; d.Face.Name != "2 ALREADY APPROVED" || d.Tap == nil || d.Tap.URL != "https://github.com/pulls?q=is%3Apr+is%3Aopen+author%3Asam-dev+org%3Aacme" {
		t.Fatalf("approved ones fold into one key that opens them all: %+v %+v", d.Face, d.Tap)
	}

	// On: the page says till when and how many; the switch turns it off; home's MORE key says it is on.
	x.Auto.On, x.Auto.Until = true, x.Now.Add(5*time.Hour)
	x.Auto.Approved = []auto.Approval{{PR: "acme/api#1", SHA: "a", At: x.Now}}
	k = Layout(x)
	if k[1].Face.State != "ON TILL "+clock(x.Auto.Until)+", 1 DONE" || k[2].Hold.Kind != "autoApproveStop" || k[3].Face.State != "APPROVING" {
		t.Fatalf("on: %+v / %+v / %+v", k[1].Face, k[2].Hold, k[3].Face)
	}
	x.View = View{}
	for _, k := range Layout(x) {
		if k.Ident == "more" && (k.Face.State != "APPROVING SAM" || k.Face.StateLane != face.Work) {
			t.Fatalf("home's MORE key while approving: %+v", k.Face)
		}
	}
}

// A place the home grid leaves out is on MORE, so a grid can never put a page out of reach.
func TestMoreHasWhatHomeLeavesOut(t *testing.T) {
	x := inp(t, snapOf(), NewMemory())
	x.View = View{Name: "more"}
	found := map[string]bool{}
	for _, k := range Layout(x) {
		found[k.Ident] = true
	}
	if !found["artifacts"] || found["docs"] {
		t.Fatalf("the default home has no artifacts key, so MORE has one; docs is on home: %v", found)
	}
}
