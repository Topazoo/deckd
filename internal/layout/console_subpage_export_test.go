package layout

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/auto"
	"github.com/topazoo/deckd/internal/calendar"
	"github.com/topazoo/deckd/internal/codexrecent"
	quota "github.com/topazoo/deckd/internal/codexusage/model"
	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/dockerview"
	"github.com/topazoo/deckd/internal/easel"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/logissues"
	"github.com/topazoo/deckd/internal/pictures"
	"github.com/topazoo/deckd/internal/prinbox"
	"github.com/topazoo/deckd/internal/render"
	"github.com/topazoo/deckd/internal/spectrum"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

// Opt-in visual regression check. Only synthetic inputs and bundled local
// artwork are used. No press is dispatched. Keep the native 72 px PNGs in
// both the individual images and the sheets so small type stays apparent.
// DECKD_SUBPAGE_DIR="$PWD/dist/subpages" go test ./internal/layout -run '^TestConsoleSubpageExport$' -count=1
func TestConsoleSubpageExport(t *testing.T) {
	dir := os.Getenv("DECKD_SUBPAGE_DIR")
	if dir == "" {
		t.Skip("set DECKD_SUBPAGE_DIR for the offline subpage checks")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	busy, empty := subpageFixtures(t)
	out := &subpageProof{t: t, dir: dir, covered: map[string]bool{}}
	// Use the production page dispatcher, including the traditional pages
	// still exposed through custom grids or via Tools and More.
	names := strings.Fields("home consoleeasels consoleexamples consoleeasel consoleeaseldetail consoleeaselinfo consoleagents consolecodex consoleusage consolemacros consolesystem consoleissues consolefeeds more consoleaudio consolemeeting callsetup meetings call consoleslack consolegithub consolebrowsers consoleaws consoledocker autoapprove chats closed newchat commands prs pr plans plan docs sites artifacts slack aws browser frames consolefun consolecity consolegame consolespectrum gallery landscape")
	ids := map[string]string{"consoleeasel": "Example:release", "consoleeaseldetail": "Example:release/ci", "consoleeaselinfo": "Example:release", "pr": "ledgerly/bank-sync#563", "plan": "gh pr comment 512 --repo ledgerly/platform --body 'atlantis apply -p prod-platform'", "consolegithub": "inbox"}
	for _, name := range names {
		in := busy
		in.View = View{Name: name, ID: ids[name]}
		out.pages(name, in)
	}
	reduced := busy
	reduced.View = View{Name: "home"}
	reduced.Mem = NewMemory()
	reduced.Mem.ReducedHome = true
	out.pages("home-reduced", reduced)
	for _, mode := range skyOptions[1:] {
		reduced.Mem.SetSky(mode.id)
		out.pages("home-reduced-"+mode.id, reduced)
	}
	reduced.Mem.SetSky("")
	for i, k := range Layout(reduced) {
		if i >= Cols && i < 2*Cols && (k.Face.Icon != "skyline" || k.Tap == nil || k.Tap.Kind != "homeMode" || k.Tap.ID != "full" || k.Hold != nil || k.DoubleTap != nil) {
			t.Errorf("reduced Home key %d must restore the full grid without another action", i+1)
		}
	}
	focus := busy
	focus.View = View{Name: "consolemacros"}
	focus.Ext = maps.Clone(busy.Ext)
	focus.Ext[MacroStateKey] = MacroState{Minutes: 25, Until: t0.Add(20 * time.Minute), Last: "Focus PR", Result: "Started"}
	out.pages("macro-running", focus)
	for _, id := range []string{"active", "denied", "unknown"} {
		busy.View = View{Name: "consoleaws", ID: id}
		out.pages("aws-"+id, busy)
	}
	busy.View = View{Name: prinbox.Key}
	out.pages("github-filters", busy)
	for _, filter := range inboxFilters {
		busy.View.ID = filter.id
		out.pages("github-"+filter.id, busy)
	}
	for _, id := range append(slices.Clone(tabGroups), busy.Cfg.Browsers...) {
		busy.View = View{Name: "consolebrowsers", ID: id}
		out.pages("tabs-"+strings.ToLower(strings.ReplaceAll(id, " ", "-")), busy)
	}
	busy.View = View{Name: "consoledocker", ID: busy.Ext[dockerview.Key].(dockerview.Snapshot).Rows[0].ID}
	out.pages("docker-detail", busy)
	busy.View = View{Name: "browser", ID: "Dia"}
	out.pages("browser-detail", busy)
	busy.View = View{Name: "pr", ID: "ledgerly/api-docs#640"}
	out.pages("pr-ready", busy)
	busy.View = View{Name: "landscape", Page: 1}
	out.pages("landscape-full", busy)
	busy.View = View{Name: "consolespectrum"}
	busy.Ext["spectrum"] = spectrum.Snapshot{Device: "USB microphone", Active: true, DB: -18, Peak: -7, Levels: []float64{.12, .45, .8, .52, .22, .5, .77, .81, .67, .53, .45, .53, .48, .61, .75, .61, .4, .38, .32, .14}}
	out.pages("spectrum-active", busy)
	busy.View = View{Name: "consolemeeting"}
	busy.Apps.MacMic.Volume = 72
	busy.Apps.MacMic.InputMute = "off"
	busy.Apps.Call = apps.Call{App: "meet", Joined: true, Mic: "off", Cam: "on", Hand: "down", Share: "off", Leave: true, Since: t0.Add(-13 * time.Minute)}
	busy.Apps.Granola.Recording = true
	busy.Apps.Granola.Since = t0.Add(-10 * time.Minute)
	out.pages("meeting-live", busy)
	inCall := busy
	inCall.View = View{Name: "home"}
	inCall.Mem = NewMemory()
	inCall.Mem.ReducedHome = true
	out.pages("home-reduced-call", inCall)
	inCall.View = View{Name: "consolesystem"}
	inCall.Ext = maps.Clone(busy.Ext)
	inCall.Ext[easel.ExtKey] = easel.Snapshot{Items: []easel.Entry{{}, {}}}
	out.pages("tools-in-call", inCall)
	busy.Apps.Call = apps.MultipleCalls()
	out.pages("meeting-ambiguous", busy)
	out.pages("meeting-review", pastMeeting(t, "Decision", "Action", "Action"))
	stale := busy
	stale.View = View{Name: "home"}
	stale.Now = t0.Add(30 * time.Minute)
	stale.Apps.Call = apps.Call{}
	out.pages("home-stale", stale)
	for _, name := range []string{"consolefeeds", "consoleusage", "consolebrowsers", "consolegithub", "consoleslack", "consoleaudio", "consoledocker", "consoleaws", "consolemacros"} {
		stale.View = View{Name: name, ID: ids[name]}
		out.pages(name+"-stale", stale)
	}
	for _, name := range strings.Fields("consoleagents consoleusage consolecodex consolemacros consolesystem consolefeeds consoleissues consoleslack consolebrowsers consoleaws consoledocker consolegithub meetings consoleaudio consolemeeting autoapprove more chats closed commands prs pr plan plans docs sites artifacts gallery browser aws slack newchat") {
		empty.View = View{Name: name, ID: ids[name]}
		out.pages(name+"-empty", empty)
	}
	for _, name := range slices.Sorted(maps.Keys(builtin)) {
		if !out.covered[name] {
			t.Errorf("built-in page %q missing from export", name)
		}
	}
	pageMu.RLock()
	registered := slices.Sorted(maps.Keys(pages))
	pageMu.RUnlock()
	for _, name := range registered {
		if strings.HasPrefix(name, "console") && !out.covered[name] {
			t.Errorf("registered console page %q missing from export", name)
		}
	}
	out.finish()
}

// Use file paths in a temporary home for settings and AWS, independent of
// which account (if any) is logged in on the development machine.
func subpageFixtures(t *testing.T) (Input, Input) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("DECKD_CONFIG", filepath.Join(root, "settings.json"))
	t.Setenv("AWS_CONFIG_FILE", filepath.Join(root, "aws"))
	if err := os.WriteFile(config.Path(), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	old := ReceiptsPath
	ReceiptsPath = filepath.Join(root, "receipts.jsonl")
	t.Cleanup(func() { ReceiptsPath = old })
	in := slackTestInput(t, 11)
	in.Cfg.Grid = proofGrid
	in.Cfg.CallRow = -1
	in.Cfg.Gates = []string{"merge", "apply", "run", "deploy"}
	in.Snap = afternoon(t0)
	in.Snap.SSO = t0.Add(4 * time.Hour)
	in.Snap.Usage.At = t0
	in.Snap.Usage.FiveResetsAt = t0.Add(2 * time.Hour)
	for i := range in.Snap.Sessions {
		in.Snap.Sessions[i].Transcript = true
	}
	in.Apps.MacMic = apps.MacMic{InputName: "Studio Microphone", OutputName: "Studio Speakers", InputMute: "on", OutputMute: "off", OutputKnown: true, OutputVolume: 63, Known: true, DeviceID: "usb-test", GainWritable: true, MuteWritable: true, Observed: t0}
	in.Apps.Granola = apps.Granola{Installed: true, Known: true, Observed: t0}
	in.Apps.Slack.Observed = t0
	in.Apps.Slack.Inbox[0] = apps.SlackItem{ID: "D0000001", Name: "Example DM", Unread: true}
	in.Apps.Slack.Inbox[1] = apps.SlackItem{ID: "C0000002", Name: "Product updates", Unread: true}
	in.Auto = auto.State{Enabled: true, Hours: 2, Name: "Sam", At: t0, PRs: []auto.PR{{Repo: "org/api", Number: 33, Key: "org/api#33", URL: "https://github.com/org/api/pull/33", Status: auto.Waiting}}}
	in.Calendar = calendar.State{Enabled: true, At: t0, Events: []calendar.Event{{UID: "a", Title: "Platform weekly sync", Start: t0.Add(2 * time.Minute), End: t0.Add(30 * time.Minute), Link: "https://meet.google.com/abc-defg-hij"}, {UID: "b", Title: "Launch retrospective", Start: t0.Add(90 * time.Minute), End: t0.Add(2 * time.Hour)}}}
	in.Cfg.Folders = []config.Folder{{Name: "Dashboard", Dir: filepath.Join(root, "dashboard")}, {Name: "Mobile", Dir: filepath.Join(root, "mobile")}}
	in.Cfg.Docs = []config.Link{{Name: "API reference", URL: "https://docs.example.com/api"}, {Name: "Migration guide", URL: "https://docs.example.com/migrate"}}
	in.Cfg.Sites = []config.Link{{Name: "Operations", URL: "https://ops.example.com/"}}
	in.Cfg.Apps = []string{"Calendar", "Notes"}
	in.Cfg.SSOSession = "test"
	in.Cfg.AWSPortal = "https://example.awsapps.com/start"
	in.Apps.AWS.At = t0
	var profiles strings.Builder
	for i := range 11 {
		label := fmt.Sprintf("workspace-%02d", i+1)
		fmt.Fprintf(&profiles, "[profile %s]\nsso_session = test\nsso_account_id = %012d\nsso_role_name = ReadOnly\n", label, i+1)
		role := apps.Role{Profile: label, At: t0, OK: i < 5}
		if i >= 5 && i < 8 {
			role.Err = "NO ACCESS"
		}
		in.Apps.AWS.Roles = append(in.Apps.AWS.Roles, role)
	}
	if err := os.WriteFile(os.Getenv("AWS_CONFIG_FILE"), []byte(profiles.String()), 0600); err != nil {
		t.Fatal(err)
	}
	in.Ext = dockerTestInput(t).Ext
	in.Ext["spectrum"] = spectrum.Snapshot{Status: "Off"}
	in.Ext["actionIssues"] = logissues.Snapshot{Rows: []logissues.Issue{{Action: "AWS sign in", Reason: "Expired", At: t0.Add(-6 * time.Minute), Path: ReceiptsPath, ID: "first"}}, Files: []logissues.File{{Path: ReceiptsPath, Label: "Receipts"}, {Path: filepath.Join(root, "deckd.log"), Label: "Plugin"}}}
	in.Ext["codexUsage"] = quota.Snapshot{Enabled: true, At: t0, Status: "ready", Week: &quota.Window{Used: 37, ResetsAt: t0.Add(72 * time.Hour)}, Five: &quota.Window{Used: 14, ResetsAt: t0.Add(3 * time.Hour)}}
	recent := codexrecent.Snapshot{At: t0}
	for i, name := range []string{"Accessibility review", "Service health indicators", "Usage dashboard", "Data import tests", "Account history", "Fix charging retries"} {
		recent.Rows = append(recent.Rows, codexrecent.Thread{ID: fmt.Sprintf("00000000-0000-4000-8000-%012d", i+1), Name: name, Project: "Dashboard", At: t0.Add(-time.Duration(i+1) * time.Hour)})
	}
	in.Ext[codexrecent.ExtKey] = recent
	s := inboxInput(t, 26).Ext[prinbox.Key].(prinbox.Snapshot)
	s.Reviews.Rows = []prinbox.PR{{Repo: "org/web", Number: 1342, Title: "Rework account setup", Checks: "pass"}}
	in.Cfg.Browsers = []string{"Dia", "Google Chrome", "Safari"}
	for _, app := range in.Cfg.Browsers {
		in.Apps.Browser.Browsers = append(in.Apps.Browser.Browsers, apps.BrowserRead{App: app, Running: true, At: t0})
	}
	for i := range s.Authored.Rows {
		p := &s.Authored.Rows[i]
		p.Draft = i%7 == 0
		p.Review = []string{"APPROVED", "REVIEW_REQUIRED", "CHANGES_REQUESTED", ""}[i%4]
		p.Title = []string{"fix: handle malformed invoice rows", "feat: reporting interface improvements", "chore: rotate integration report", "docs: update partner setup"}[i%4]
		app := "Dia"
		if i > 16 {
			app = "Google Chrome"
		}
		in.Apps.Browser.Tabs = append(in.Apps.Browser.Tabs, apps.Tab{App: app, Window: "2", ID: itoa(i + 1), Title: p.Title, URL: p.URL() + "/files", Pinned: i < 5, Seen: t0.Add(-time.Duration(i) * time.Minute)})
	}
	in.Ext[prinbox.Key] = s
	// Public, deterministic fixtures independent of any installed theme.
	loaded := make(chan struct{}, 1)
	store := pictures.New(root, nil, func() { loaded <- struct{}{} }, nil)
	for _, scene := range []string{"easel-relay", "sdk-key", "sdk-gauges"} {
		path := filepath.Join("..", "..", "docs", "media", scene+".png")
		in.Cfg.Gallery.Items = append(in.Cfg.Gallery.Items, config.GalleryItem{Name: scene, Image: path})
		k := face.Key{Kind: face.Picture, Image: path, Span: 3}
		store.Part(k)
		select {
		case <-loaded:
		case <-time.After(5 * time.Second):
			t.Fatal("gallery fixture load timed out")
		}
		if _, ready, why := store.Part(k); !ready {
			t.Fatalf("fixture missing: %s", why)
		}
	}
	render.SetPictures(store.Part)
	t.Cleanup(func() { render.SetPictures(nil) })
	empty := inp(t, snapOf(), NewMemory())
	empty.Cfg.Console = true
	empty.Cfg.Grid = proofGrid
	empty.Cfg.CallRow = -1
	return in, empty
}

const (
	subpageGap    = 9
	subpageStep   = render.DevicePixels + subpageGap
	subpageWidth  = Cols*subpageStep + subpageGap
	subpageHeight = Rows*subpageStep + subpageGap
	subpageCols   = 3
	subpageRows   = 3
	subpageCount  = subpageCols * subpageRows
	subpageHeader = 24
)

type subpageProof struct {
	t       *testing.T
	dir     string
	covered map[string]bool
	index   strings.Builder
	sheet   *image.RGBA
	count   int
}

func (out *subpageProof) pages(name string, in Input) {
	out.t.Helper()
	// Follow the actual Next action to the tail, preserving custom page sizes.
	page := in.View.Page
	seen := map[int]bool{}
	for !seen[page] {
		seen[page] = true
		in.View.Page = page
		keys := Layout(in)
		title := name
		if len(seen) > 1 {
			title += fmt.Sprintf("-p%d", page+1)
		}
		out.write(title, in.View, keys)
		next := page
		for i, k := range keys {
			a := k.Tap
			if a == nil {
				continue
			}
			if a.Kind == "page" && a.Page == page+1 && in.View.Name != "gallery" && in.View.Name != "consolegame" && in.View.Name != "landscape" && !strings.HasPrefix(in.View.ID, "review:") {
				next = a.Page
			}
			if name == "consolemacros" && a.Kind == "view" && strings.Contains(a.View, "macro") && (a.View != in.View.Name || a.ID != in.View.ID) {
				detail := in
				detail.View = View{Name: a.View, ID: a.ID, Page: a.Page}
				out.pages(fmt.Sprintf("macro-%02d", i+1), detail)
			}
		}
		page = next
		if len(seen) > 40 {
			out.t.Errorf("pagination loop in %s", name)
			break
		}
	}
}

func subpageActionText(a *Action) string {
	if a == nil {
		return "-"
	}
	if a.Kind == "view" {
		return strings.TrimSpace("view " + a.View + " " + a.ID)
	}
	if a.Kind == "page" {
		return "page " + itoa(a.Page+1)
	}
	return strings.TrimSpace(a.Kind + " " + a.Label)
}

func (out *subpageProof) write(name string, view View, keys [N]Key) {
	out.t.Helper()
	out.covered[view.Name] = true
	grid := image.NewRGBA(image.Rect(0, 0, subpageWidth, subpageHeight))
	draw.Draw(grid, grid.Bounds(), image.NewUniform(color.RGBA{27, 29, 32, 255}), image.Point{}, draw.Src)
	var fields strings.Builder
	var issues []string
	seen := map[string]int{}
	pixels := map[[32]byte]int{}
	back := keys[0]
	full := view.Name == "consolecity" || view.Name == "landscape" && view.Page%2 == 1
	if view.Name != "home" && !full && (back.Tap == nil || back.Tap.Kind != "back" || back.Hold == nil || back.Hold.Kind != "home") {
		issues = append(issues, "missing Back or Home")
	}
	for i, k := range keys {
		f := k.Face
		raw, over := render.DrawAt(f, render.DevicePixels)
		im, err := png.Decode(bytes.NewReader(raw))
		if err != nil || im.Bounds().Size() != image.Pt(render.DevicePixels, render.DevicePixels) {
			out.t.Fatalf("%s key %d image %v", name, i+1, err)
		}
		at := image.Pt(subpageGap+(i%Cols)*subpageStep, subpageGap+(i/Cols)*subpageStep)
		draw.Draw(grid, im.Bounds().Add(at), im, image.Point{}, draw.Src)
		issue := func(s string) { issues = append(issues, fmt.Sprintf("%02d %s", i+1, s)) }
		if len(over) > 0 {
			issue(fmt.Sprint(over))
		}
		if f.Kind == face.Blank {
			issue("blank")
		}
		if f.Name == "PAGE FAILED" || f.Name == "NO TILE" || f.Name == "NO KEY" {
			issue("unavailable route")
		}
		// Check the image, too. Different IDs can still get the same label
		// after text fitting. Connected media and game cells are treated as
		// a single board, with deliberate repetition of their exit action.
		if (k.Tap != nil || k.Hold != nil) && f.Icon != "skyline" && f.Icon != "circuit-cell" && f.Kind != face.Picture {
			h := sha256.Sum256(raw)
			if j, ok := pixels[h]; ok {
				issue(fmt.Sprintf("same face as %02d", j))
			}
			pixels[h] = i + 1
		}
		if f.Icon == "scenery" {
			if k.Tap != nil || k.Hold != nil || k.DoubleTap != nil || f.Kind != face.Flat {
				issue("active backdrop")
			}
			// A panorama can span several passive status keys.
			fmt.Fprintf(&fields, "  %02d   %s backdrop    no action\n", i+1, f.Head)
			continue
		}
		for _, id := range []string{k.Ident, subpageDestination(k)} {
			if id == "" {
				continue
			}
			if j, ok := seen[id]; ok {
				issue(fmt.Sprintf("duplicate of %02d (%s)", j, id))
			}
			seen[id] = i + 1
		}
		fmt.Fprintf(&fields, "  %02d   %s | %s | %s | %s    tap %s    hold %s    double %s\n", i+1, f.Head, strings.TrimSpace(f.Name+" "+strings.Join(f.Lines, " ")), f.Badge, f.State, subpageActionText(k.Tap), subpageActionText(k.Hold), subpageActionText(k.DoubleTap))
	}
	health := "OK"
	if len(issues) != 0 {
		health = strings.Join(issues, ", ")
		out.t.Errorf("%s: %s", name, health)
	}
	fmt.Fprintf(&out.index, "\n%03d %s.png  [%s]\n%s", out.count+1, name, health, fields.String())
	out.save(name, grid)
	slot := out.count % subpageCount
	if slot == 0 {
		out.sheet = image.NewRGBA(image.Rect(0, 0, subpageCols*subpageWidth, subpageRows*(subpageHeight+subpageHeader)))
		draw.Draw(out.sheet, out.sheet.Bounds(), image.Black, image.Point{}, draw.Src)
	}
	x, y := slot%subpageCols*subpageWidth, slot/subpageCols*(subpageHeight+subpageHeader)
	label := font.Drawer{Dst: out.sheet, Src: image.White, Face: basicfont.Face7x13, Dot: fixed.P(x+8, y+16)}
	label.DrawString(fmt.Sprintf("%03d  %s", out.count+1, name))
	draw.Draw(out.sheet, grid.Bounds().Add(image.Pt(x, y+subpageHeader)), grid, image.Point{}, draw.Src)
	out.count++
	if slot == subpageCount-1 {
		out.save(fmt.Sprintf("sheet-%02d", out.count/subpageCount), out.sheet)
	}
}

func subpageDestination(k Key) string {
	a := k.Tap
	if a == nil || k.Face.Icon == "skyline" || k.Face.Kind == face.Picture || k.Face.Icon == "circuit-cell" {
		return ""
	}
	switch a.Kind {
	case "view", "page":
		return "@" + subpageActionText(a)
	case "url":
		return "@url " + a.URL
	case "slacknav", "settings", "app", "meetingApp":
		return "@" + a.Kind + " " + a.Text
	case "raise", "resume", "codex-recent", "slack":
		return "@" + a.Kind + " " + a.Session + " " + a.ID
	case "tab":
		return "@tab " + a.ID + " " + a.TabURL
	}
	return ""
}

func (out *subpageProof) save(name string, im image.Image) {
	var b bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&b, im); err != nil {
		out.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out.dir, name+".png"), b.Bytes(), 0600); err != nil {
		out.t.Fatal(err)
	}
}

func (out *subpageProof) finish() {
	if n := out.count % subpageCount; n != 0 {
		bounds := out.sheet.Bounds()
		bounds.Max.Y = ((n + subpageCols - 1) / subpageCols) * (subpageHeight + subpageHeader)
		out.save(fmt.Sprintf("sheet-%02d", out.count/subpageCount+1), out.sheet.SubImage(bounds))
	}
	if err := os.WriteFile(filepath.Join(out.dir, "index.txt"), []byte(out.index.String()), 0600); err != nil {
		out.t.Fatal(err)
	}
	out.t.Logf("%d offline grids, %d keys, %d named routes", out.count, out.count*N, len(out.covered))
}
