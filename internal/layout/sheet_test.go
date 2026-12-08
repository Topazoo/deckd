package layout

import (
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/engine/gates"
	"github.com/topazoo/deckd/internal/engine/github"
	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/engine/model"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/preview"
)

var sheetDir = flag.String("sheet", "", "write every page, drawn from a fixture of a busy afternoon, to this folder (one PNG per page)")

// afternoon is a busy Tuesday afternoon: chats waiting in different ways, PRs in every state, a plan, commands, an
// expired AWS sign-in, Claude use near the five-hour limit.
func afternoon(now time.Time) live.Snapshot {
	at := func(d time.Duration) time.Time { return now.Add(-d) }
	mk := func(id, name, lane, state string, ago time.Duration) live.SessionSnap {
		return live.SessionSnap{ID: id, Name: name, NameSource: "user", Lane: lane, State: state, Tty: "ttys0" + id[1:],
			Repo: "repos", Cwd: "/Users/someone/repos", Since: at(ago), Origin: "person"}
	}
	p := func(key, title string, mut func(*github.PR)) github.PR {
		x := pr(key)
		x.Title, x.ReadAt, x.PushedAt = title, now, now
		if mut != nil {
			mut(&x)
		}
		x.Ready = gates.Ready(&x)
		return x
	}
	spec := p("ledgerly/api-docs#640", "docs(api): explain the card enrollment error states", nil)
	bank := p("ledgerly/bank-sync#563", "fix(bank-sync): retry the bank feed when it is rate limited", func(x *github.PR) {
		x.Checks, x.Failing, x.PushedAt = "fail", []string{"integration"}, at(3*time.Hour)
	})
	smores := p("ledgerly/demo-app#52", "feat: demo flow for invoice upload", func(x *github.PR) { x.PushedAt = at(time.Hour) })
	sdk := p("ledgerly/card-enrollment-sdk#212", "feat(sdk): v2 visual customization", func(x *github.PR) { x.MergeState = "BEHIND" })
	dw := p("ledgerly/warehouse#219", "chore: nightly card table refresh", func(x *github.PR) { x.Review, x.MergeState = "REVIEW_REQUIRED", "BLOCKED" })
	infra := p("ledgerly/platform#512", "feat(iam): read-only role for the prod platform", func(x *github.PR) {
		x.Atlantis = &github.Atlantis{Projects: []github.AtlantisProject{{Dir: "prod-platform", Plan: "1 to add, 0 to change, 0 to destroy", Changes: true}},
			PlanURL: x.URL + "#issuecomment-1"}
	})
	team := p("ledgerly/bank-sync#77", "feat(banking): invoice export", func(x *github.PR) { x.Author = "teammate" })

	c1 := mk("c01", "receipt upload", "decide", "ANSWER?", 6*time.Minute)
	c1.Links = []live.LinkSnap{{URL: "https://claude.ai/artifact/0b8e5d9e", Kind: "artifact", At: at(50 * time.Minute), Title: "Consent record plan"}}
	c2 := withGate(mk("c02", "docs refresh", "decide", "MERGE", 14*time.Minute), "gh pr merge 640 --repo ledgerly/api-docs --squash", &spec)
	c2.Links = []live.LinkSnap{{URL: "https://sites.example.com/docs/platform/walkthroughs/client-v2-flows.html", Kind: "site", At: at(30 * time.Minute), Title: "SDK v2 flows"}}
	c3 := withGate(mk("c03", "invoice parser", "decide", "APPROVE", 62*time.Minute), "gh pr review 77 --repo ledgerly/bank-sync --approve", &team)
	c3.PRs = append(c3.PRs, bank.Key)
	c4 := withGate(mk("c04", "client v2 build", "decide", "RUN", 2*time.Hour), "gh workflow run publish-sandbox.yml --repo ledgerly/card-enrollment-sdk -f ref=main", nil)
	c4.PRs = append(c4.PRs, sdk.Key)
	c5 := mk("c05", "bank linking audit", "work", "STEP 3/7", 9*time.Minute)
	c5.PRs = []string{dw.Key}
	c5.Links = []live.LinkSnap{{URL: "https://claude.ai/artifact/5c1d2e3f", Kind: "artifact", At: at(2 * time.Hour), Title: "Bank linking audit findings"}}
	c6 := mk("c06", "sandbox self serve", "quiet", "UPDATED", 25*time.Minute)
	c6.Origin = "notify"
	c7 := withGate(mk("c07", "platform prod role", "decide", "APPLY", 40*time.Minute), "gh pr comment 512 --repo ledgerly/platform --body 'atlantis apply -p prod-platform'", &infra)
	c8 := mk("c08", "smores demo", "work", "WORKING", 2*time.Minute)
	c8.PRs = []string{smores.Key}
	c9 := mk("c09", "review bot loop", "quiet", "UPDATED", 4*time.Minute)
	c9.Origin = "scheduled"
	c10 := mk("c10", "weekly digest", "quiet", "QUIET", 26*time.Hour)

	five := 82
	s := live.Snapshot{At: now, Sources: map[string]live.SourceSnap{}, PRs: map[string]github.PR{}, SSO: at(20 * time.Minute),
		Sessions: []live.SessionSnap{c1, c2, c3, c4, c5, c6, c7, c8, c9, c10},
		Usage:    &live.Usage{Pct: 47, ResetsAt: time.Date(2026, 12, 14, 9, 0, 0, 0, time.Local), Five: &five, FiveResetsAt: time.Date(now.Year(), now.Month(), now.Day(), 18, 0, 0, 0, time.Local)}}
	for _, k := range []string{"sessions", "transcripts", "procs", "focus", "agents", "github", "sso", "usage"} {
		s.Sources[k] = live.SourceSnap{At: now, OK: true}
	}
	for _, x := range []github.PR{spec, bank, smores, sdk, dw, infra, team} {
		s.PRs[x.Key] = x
	}
	for i, c := range []struct {
		title string
		ago   time.Duration
	}{{"support ticket 4471", 40 * time.Minute}, {"client v2 copy review", 3 * time.Hour}, {"q4 onsite inventory", 20 * time.Hour},
		{"ledger export spike", 2 * 24 * time.Hour}, {"atlas migration check", 3 * 24 * time.Hour}, {"webhook retry design", 6 * 24 * time.Hour}} {
		s.Closed = append(s.Closed, live.ClosedSnap{ID: "0b8e5d9e-0000-4000-8000-00000000000" + string(rune('1'+i)), Title: c.title, Cwd: "/Users/someone/repos", At: at(c.ago)})
	}
	return s
}

// quiet is the same afternoon with nothing waiting: two chats working, AWS signed in, no PRs ready.
func quiet(now time.Time) live.Snapshot {
	s := afternoon(now)
	var keep []live.SessionSnap
	for _, c := range s.Sessions {
		switch c.ID {
		case "c05", "c08":
			keep = append(keep, c)
		case "c10":
			keep = append(keep, c)
		}
	}
	s.Sessions, s.SSO = keep, now.Add(6*time.Hour)
	for k, p := range s.PRs {
		p.Ready, p.Checks = false, "pending"
		s.PRs[k] = p
	}
	pct := 31
	s.Usage = &live.Usage{Pct: pct, ResetsAt: time.Date(2026, 12, 14, 9, 0, 0, 0, time.Local)}
	return s
}

func TestSheet(t *testing.T) {
	if *sheetDir == "" {
		t.Skip("set -sheet <folder> to write the pictures")
	}
	now := time.Date(2026, 12, 8, 16, 20, 0, 0, time.Local)
	cfg, err := config.Load(config.Path()) // the person's own docs, sites and folders
	if err != nil {
		t.Fatal(err)
	}
	ReceiptsPath = "/Users/someone/.deckd/receipts.jsonl"
	SetRepoWords(cfg.RepoDrop, cfg.RepoShort) // as main does at start
	defer SetRepoWords(nil, nil)
	busy := afternoon(now)
	write := func(name string, keys [N]Key) {
		faces := make([]face.Key, N)
		for i, k := range keys {
			faces[i] = k.Face
		}
		img, over := preview.Grid(faces, Cols)
		if len(over) > 0 {
			t.Errorf("%s: text that does not fit: %+v", name, over)
		}
		if err := os.WriteFile(filepath.Join(*sheetDir, name+".png"), preview.PNG(img), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	page := func(s live.Snapshot, v View) [N]Key {
		m := NewMemory()
		x := Input{Snap: s, Now: now, View: View{Name: "home"}, Mem: m, Cfg: cfg}
		Layout(x) // the home row is assigned first, as on the deck
		x.View = v
		return Layout(x)
	}
	if err := os.MkdirAll(*sheetDir, 0o700); err != nil {
		t.Fatal(err)
	}
	write("01-home-busy", page(busy, View{Name: "home"}))
	write("02-home-quiet", page(quiet(now), View{Name: "home"}))
	write("03-all-chats", page(busy, View{Name: "chats"}))
	write("04-closed-chats", page(busy, View{Name: "closed"}))
	write("05-my-prs", page(busy, View{Name: "prs"}))
	write("06-pr-ready", page(busy, View{Name: "pr", ID: "ledgerly/api-docs#640"}))
	write("07-pr-failing", page(busy, View{Name: "pr", ID: "ledgerly/bank-sync#563"}))
	write("07b-pr-apply-first", page(busy, View{Name: "pr", ID: "ledgerly/platform#512"}))
	write("08-commands", page(busy, View{Name: "commands"}))
	write("09-plans", page(busy, View{Name: "plans"}))
	write("10-plan", page(busy, View{Name: "plan", ID: "gh pr comment 512 --repo ledgerly/platform --body 'atlantis apply -p prod-platform'"}))
	write("11-new-chat", page(busy, View{Name: "newchat"}))
	write("12-docs", page(busy, View{Name: "docs"}))
	write("13-sites", page(busy, View{Name: "sites"}))
	write("14-artifacts", page(busy, View{Name: "artifacts"}))
	write("15-more", page(busy, View{Name: "more"}))
	awakeUntil := now.Add(8 * time.Hour)
	awakePage := func(v View) [N]Key {
		m := NewMemory()
		x := Input{Snap: quiet(now), Now: now, View: v, Mem: m, Cfg: cfg, AwakeUntil: awakeUntil}
		return Layout(x)
	}
	write("15b-more-awake", awakePage(View{Name: "more"}))
	write("02b-home-quiet-awake", awakePage(View{Name: "home"}))
	// The merge key across a hold, as the runtime draws it: before, held, running, merged, refused.
	mk := page(busy, View{Name: "pr", ID: "ledgerly/api-docs#640"})[12].Face
	held, running, merged, refused := mk, mk, mk, mk
	held.HoldFill = 0.45
	running.Flash, running.FlashBusy = "MERGING", true
	merged.Flash, merged.FlashOK = "MERGED", true
	g := mergeGate(Input{Snap: busy}, busy.PRs["ledgerly/api-docs#640"])
	refused.Flash, refused.Subject, _ = NotDone(&g, Plain("BEHIND")) // as the runtime words a refusal
	var hold [N]Key
	for i := range hold {
		hold[i] = blank()
	}
	for i, f := range []face.Key{mk, held, running, merged, refused} {
		hold[5+i] = Key{Face: f}
	}
	write("16-hold", hold)
	_ = model.LaneDecide
}
