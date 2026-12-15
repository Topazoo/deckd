package layout

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/logissues"
	"github.com/topazoo/deckd/internal/preview"
	"github.com/topazoo/deckd/internal/prinbox"
	"github.com/topazoo/deckd/internal/render"
	"github.com/topazoo/deckd/internal/spectrum"
)

var proofGrid = [][]string{
	{"consoleagents", "consoleclaude", "consolecodex", "consolemacros", "consoleusage"},
	{"consoleslack", "consolemeeting", "consolegithub", "consolebrowsers", "consoletools"},
	{"consoleaws", "consoledocker", "consolefun", "consolecamera", "consolemic"},
}

func TestConsoleNavigation(t *testing.T) {
	in := inboxInput(t, 17)
	in.Cfg.Grid = proofGrid
	in.Cfg.Browsers = []string{"Dia", "Google Chrome", "Safari"}
	for i, a := range in.Cfg.Browsers {
		in.Apps.Browser.Browsers = append(in.Apps.Browser.Browsers, apps.BrowserRead{App: a, Running: true, At: t0})
		in.Apps.Browser.Tabs = append(in.Apps.Browser.Tabs, apps.Tab{App: a, Window: "1", ID: itoa(i + 1), URL: "https://github.com/org/api/pull/1#details", Title: "API #1"})
	}
	in.Apps.MacMic = apps.MacMic{DeviceID: "local", Observed: t0, Known: true, MuteWritable: true, GainWritable: true, InputMute: "on"}
	in.View = View{Name: "home"}
	h := Layout(in)
	if h[14].Tap == nil || h[14].Tap.Kind != "macMic" || h[14].Tap.Text != "on" || h[14].Hold != nil || h[14].DoubleTap != nil {
		t.Errorf("input switch moved or has extra gestures")
	}
	if h[8].Face.Anim == "" || len(h[8].Face.Stack) != 3 {
		t.Fatal("missing browser stack")
	}
	if err := CheckGrid(in.Cfg.Grid); len(err) > 0 {
		t.Fatal(err)
	}
	for _, v := range []View{{Name: "home"}, {Name: "consoleagents"}, {Name: "consolemeeting"}, {Name: "consoleslack"}, {Name: prinbox.Key, ID: "inbox"}, {Name: "consolebrowsers"}, {Name: "consolebrowsers", ID: "Pull requests"}, {Name: "consolemacros"}, {Name: "consoleaws"}, {Name: "consoledocker"}, {Name: "consolefun"}, {Name: "consolegame"}, {Name: "consolecity"}, {Name: "consolespectrum"}, {Name: "consolesystem"}, {Name: "consoleaudio"}} {
		in.View = v
		ks := Layout(in)
		if v.Name != "home" && v.Name != "consolecity" && (ks[0].Tap == nil || ks[0].Tap.Kind != "back" || ks[0].Hold == nil || ks[0].Hold.Kind != "home") {
			t.Errorf("%s invalid back", v.Name)
		}
		for i, k := range ks {
			if k.Face.Kind == face.Blank || k.Face.Name == "NO TILE" {
				t.Errorf("%s empty key %d", v.Name, i+1)
			}
			if k.Tap != nil && k.Tap.Kind == "tab" && k.Tap.TabURL == "" {
				t.Error("focus omitted displayed URL")
			}
			if _, of := render.DrawAt(k.Face, render.DevicePixels); len(of) > 0 {
				t.Errorf("%s key %d %v", v.Name, i+1, of)
			}
		}
		if v.ID == "inbox" && (ks[5].Tap == nil || ks[5].Tap.Kind != "url" || ks[5].Face.Head == "") {
			t.Errorf("PR is not visible on first press")
		}
	}
	in.View = View{Name: "consolemacros"}
	if k := Layout(in)[7]; k.Tap == nil || strings.Count(k.Tap.Text, "/pull/") != 1 || strings.Contains(k.Tap.Text, "#details") {
		t.Error("PR tab digest must deduplicate and avoid copying browser fragments")
	}
}
func TestConsoleCircuitAndLandscape(t *testing.T) {
	for s := range 8 {
		b := startCircuit(s)
		if b == 0 {
			t.Fatal("empty stage")
		}
		won := false
		for mask := range 512 {
			v := b
			for j := range 9 {
				if mask&(1<<j) != 0 {
					v = flipCircuit(v, j)
				}
			}
			if v == 0 {
				won = true
				break
			}
		}
		if !won {
			t.Errorf("unsolvable %d", s)
		}
	}
	in := meetingsInput(t)
	in.Cfg.Gallery.Items = []config.GalleryItem{{Name: "Sunrise", Image: "one"}, {Name: "Moonrise", Image: "two"}}
	for _, page := range []int{0, 1, 2, 3} {
		in.View = View{Name: "landscape", Page: page}
		k := Layout(in)
		for i, seat := range k {
			if page%2 == 0 && i < 5 {
				continue
			}
			if seat.Face.Image != in.Cfg.Gallery.Items[page/2].Image || seat.Face.Wide != 5 || seat.Face.Tall != 2+page%2 || seat.Tap == nil || seat.Tap.Page != page^1 {
				t.Fatalf("page %d, key %d", page, i)
			}
		}
	}
}

// Export local review frames without any outside actions, microphone access
// or service calls. The city and call states use the same renderer as the deck.
func TestConsoleReviewFrames(t *testing.T) {
	dir := os.Getenv("DECKD_REVIEW_DIR")
	if dir == "" {
		t.Skip("optional design review export")
	}
	write := func(name string, im image.Image) {
		t.Helper()
		var buf bytes.Buffer
		if err := png.Encode(&buf, im); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name+".png"), buf.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	grid := func(name string, keys [N]Key) {
		var fs []face.Key
		for _, k := range keys {
			fs = append(fs, k.Face)
		}
		im, of := preview.Grid(fs, 5)
		if len(of) > 0 {
			t.Fatal(of)
		}
		write(name, im)
	}
	single := func(name string, k face.Key) {
		k.Console = true
		raw, of := render.Draw(k)
		if len(of) > 0 {
			t.Fatal(of)
		}
		if err := os.WriteFile(filepath.Join(dir, name+".png"), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	in := meetingsInput(t)
	in.Apps.MacMic.InputMute = "off"
	in.Apps.MacMic.OutputVolume = 63
	in.Apps.MacMic.OutputKnown = true
	single("macon", macControl(in).Face)
	in.Apps.MacMic.MuteWritable = true
	in.Apps.Granola = apps.Granola{Installed: true, Known: true, Observed: in.Now}
	in.Apps.MacMic.InputMute = "on"
	in.Apps.MacMic.Volume = 0
	grid("meeting", Layout(in))
	single("offlinehome", consoleMeetingKey(in).Face)
	single("offlinecamera", consoleCameraKey(in).Face)
	single("macoff", macControl(in).Face)
	single("audiosilenced", Layout(in)[3].Face)
	for n := 1; n <= 12; n++ {
		single(fmt.Sprintf("recap%d", n), face.Key{Kind: face.Tile, Icon: "copy", Name: "Copy recap", State: "Last · " + itoa(n) + plural(n, " mark", " marks"), Lane: face.OK})
	}
	in.Apps.Call = apps.MultipleCalls()
	grid("multiple", Layout(in))
	in.Apps.Call = apps.Call{}
	in.View.Name = "callsetup"
	grid("setup", Layout(in))
	in.View.Name = "consolemeeting"
	in.Apps.MacMic.InputMute = "off"
	in.Apps.MacMic.Volume = 72
	for _, app := range []string{"meet", "zoom", "teams"} {
		in.Mem = NewMemory()
		in.Apps.Call = apps.Call{App: app, Joined: true, Mic: "on", Cam: "off", Share: "off", Hand: "down", Leave: true, Since: t0.Add(-9*time.Minute - 24*time.Second)}
		c := in.Apps.Call
		in.Apps.Granola.Recording = false
		k := Layout(in)
		grid(app+"-start", k)
		single(app+"barehome", consoleMeetingKey(in).Face)
		single("audioopen", k[3].Face)
		if app == "meet" {
			single("transcribe", k[6].Face)
			single("handdown", k[11].Face)
			single("shareoff", k[12].Face)
			in.Apps.Call.Hand = "up"
			in.Apps.Call.Share = "on"
			p := Layout(in)
			single("handup", p[11].Face)
			single("shareon", p[12].Face)
			in.Apps.Call = c
			for n := 0; n <= 12; n++ {
				p = Layout(in)
				single(fmt.Sprintf("decision%d", n), p[7].Face)
				single(fmt.Sprintf("copy%d", n), p[9].Face)
				in.Mem.MarkMeeting(in.Apps, c.ID(), "Decision", t0.Add(-time.Minute), t0)
			}
			in.Mem = NewMemory()
			for n := 0; n <= 12; n++ {
				p = Layout(in)
				single(fmt.Sprintf("action%d", n), p[8].Face)
				in.Mem.MarkMeeting(in.Apps, c.ID(), "Action", t0.Add(-time.Minute), t0)
			}
			in.Mem = NewMemory()
		}
		in.Apps.Granola.Recording = true
		in.Apps.Granola.Since = t0.Add(-8*time.Minute - 12*time.Second)
		for i, v := range []string{"Decision", "Action", "Action"} {
			if !in.Mem.MarkMeeting(in.Apps, c.ID(), v, t0.Add(-time.Duration(3-i)*time.Minute), t0) {
				t.Fatal("mark refused")
			}
		}
		k = Layout(in)
		grid(app, k)
		single(app+"home", consoleMeetingKey(in).Face)
		if app == "meet" {
			for n := range 8 {
				f := k[6].Face
				f.Phase = float64(n) / 8
				single(fmt.Sprintf("audio%d", n), f)
			}
			in.Apps.MacMic.InputMute = "on"
			single("maskedon", consoleMicKey(in).Face)
			in.Apps.Call.Mic = "off"
			single("maskedoff", consoleMicKey(in).Face)
			grid("doublemute", Layout(in))
			in.Apps.Call = c
			in.Apps.MacMic.InputMute = "off"
		}
		for _, control := range []string{"on", "off"} {
			in.Apps.Call.Cam = control
			in.Apps.Call.Mic = control
			k := Layout(in)
			single(app+"mic"+control, k[14].Face)
			single(app+"cam"+control, k[13].Face)
		}
		if app == "meet" {
			post := in
			post.Apps.Call = apps.Call{}
			post.Apps.Granola = apps.Granola{Installed: true, Known: true, Observed: in.Now}
			post.Now = in.Now.Add(time.Second)
			idle := Layout(post)
			grid("marked-end", idle)
			if idle[1].Tap == nil || !strings.HasPrefix(idle[1].Tap.ID, "review:") {
				t.Fatal("review not offered")
			}
			post.View = View{Name: "consolemeeting", ID: idle[1].Tap.ID, Page: 1}
			grid("after-call", Layout(post))
		}
	}
	in.Apps.Call = apps.Call{}
	in.Apps.Granola = apps.Granola{}
	in.Mem = NewMemory()
	in.Apps.Slack = apps.Slack{Badge: "74", Running: true}
	in.Apps.Browser = apps.Tabs{Browsers: []apps.BrowserRead{{App: "Dia", At: t0, Running: true}}}
	in.Cfg.Browsers = []string{"Dia"}
	in.Apps.Browser.Tabs = make([]apps.Tab, 58)
	for i := range in.Apps.Browser.Tabs {
		in.Apps.Browser.Tabs[i].App = "Dia"
	}
	in.Cfg.Gallery.Items = make([]config.GalleryItem, 151)
	in.Ext = map[string]any{"actionIssues": logissues.Snapshot{}}
	in.View = View{Name: "consolefun"}
	city := Layout(in)
	for j := 5; j < 10; j++ {
		city[j].Face.Head = "waiting"
	}
	grid("city", city)
	in.View = View{Name: "consolecity"}
	for _, scene := range []string{"working", "waiting", "failed", "idle"} {
		k := Layout(in)
		for j := range k {
			k[j].Face.Head = scene
		}
		grid("city-"+scene, k)
	}
	in.View = View{Name: "consolegame"}
	grid("puzzle", Layout(in))
	for _, state := range []face.Lane{face.Quiet, face.OK, face.Work} {
		single("cell-"+string(state), face.Key{Kind: face.Tile, Icon: "circuit-cell", Lane: state})
	}
	in.View = View{Name: "consolespectrum"}
	for j := range 18 {
		v := make([]float64, 20)
		for i := range v {
			v[i] = .10 + .67*math.Pow(.5+.5*math.Sin(float64(i)*.63+float64(j)*math.Pi/9), 2) + .21*math.Pow(math.Cos(float64(i)*1.72-float64(j)*math.Pi/9), 2)
		}
		in.Ext["spectrum"] = spectrum.Snapshot{Active: true, Device: "Test input", Levels: v, DB: -21, Peak: -6, Status: "Live"}
		grid(fmt.Sprintf("meter-%02d", j), Layout(in))
	}
	for j := range 20 {
		single(fmt.Sprintf("gh-%02d", j), face.Key{Kind: face.Tile, Name: "GitHub", State: "30 failing CI", Badge: "113", Icon: "github-logo", Mark: face.MarkPage, Lane: face.Stall, Phase: float64(j) / 20, Anim: "orbit"})
	}
	// Storyboards illustrate target flows without providing executable actions.
	storyboard := func(name, title, sub string, rows [][3]string) {
		var k [N]Key
		k[0] = backKey()
		k[1] = titleKey(title, sub)
		for j, r := range rows {
			k[j+2] = hubKey("preview", r[0], r[1], r[2], face.Quiet)
			k[j+2].Ident = "proof:" + itoa(j)
			if strings.HasPrefix(r[2], "Copy") || strings.HasPrefix(r[2], "Hold") {
				k[j+2].Face.Mark = ""
			}
			if strings.HasPrefix(r[2], "Hold") {
				k[j+2].Hold = &Action{Kind: "say"}
			}
			if r[0] == "x-circle" {
				k[j+2].Face.Lane = face.Stall
			}
			if r[0] == "check-circle" {
				k[j+2].Face.Lane = face.OK
			}
		}
		in.View = View{Name: "proof"}
		consoleFinish(in, &k)
		grid(name, k)
	}
	storyboard("workflows", "Macros", "Pick a task", [][3]string{
		{"worktree", "Resume", "20 PRs in tabs"}, {"x-circle", "Fix CI", "30 failed"}, {"review-request", "Review", "0 direct"},
		{"agent-claude", "Claude", "2 working"}, {"agent-codex", "Codex", "6 recent"}, {"terminal", "Commands", "0 waiting"}, {"stack", "Plans", "0 pending"}, {"cloud", "AWS check", "5 of 11"},
		{"clock-counter-clockwise", "Focus", "25 min"}, {"video-camera", "Call prep", "Check AV"}, {"receipt", "Brief", "Copy links"}, {"gear", "Recipes", "Edit steps"}, {"list-checks", "Last run", "Show results"},
	})
	storyboard("resume", "Resume", "Sample match", [][3]string{
		{"git-pull-request", "PR #412", "API · 2 tabs"}, {"agent-claude", "Session", "1 match"}, {"shortcuts", "Restore", "Hold · 2 apps"},
		{"x-circle", "CI failure", "Unit tests"}, {"file-text", "Changes", "6 files"}, {"browsers", "Dia", "1 diff open"}, {"git-branch", "Branch", "Copy branch"}, {"worktree", "Worktree", "Open folder"},
		{"stack", "Local DB", "Port 5481"}, {"copy", "Endpoint", "Copy address"}, {"receipt", "Logs", "Copy command"}, {"slack-logo", "Thread", "1 linked"}, {"copy", "Brief", "Copy 4 links"},
	})
	storyboard("review", "Fix CI", "Example PR", [][3]string{
		{"git-pull-request", "PR #412", "API · latest"}, {"git-branch", "Head", "b91a80f"}, {"x-circle", "Broken", "2 checks"},
		{"file-text", "First error", "Unit tests"}, {"receipt", "CI log", "Open failed"}, {"stack", "Job list", "2 of 11 fail"}, {"agent-claude", "Agent", "Focus chat"}, {"copy", "Prompt", "Copy context"},
		{"git-branch", "Diff", "Open files"}, {"worktree", "Worktree", "Open folder"}, {"browsers", "Existing tab", "Focus Dia"}, {"clock-counter-clockwise", "Recheck", "Read CI"}, {"list-checks", "Review", "See gate"},
	})
	single("macro", face.Key{Kind: face.Tile, Name: "Macros", State: "20 in tabs", Icon: "shortcuts", Mark: face.MarkPage, Lane: face.Quiet})
	single("links", face.Key{Kind: face.Tile, Name: "Brief", State: "Copy links", Icon: "receipt", Lane: face.Quiet})

	single("spectrum", spectrumKey().Face)
	single("dockerdb", face.Key{Kind: face.Tile, Name: "Prisma 7 DB", State: "Healthy", Badge: "5432", Icon: "stack", Mark: face.MarkPage, Lane: face.OK})
}
