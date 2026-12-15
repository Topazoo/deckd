// Package app is deckd, the deck engine and Stream Deck plugin in one binary: Main runs it. cmd/deckd's main is a
// call to Main, and a module of your own can build a deckd with your extensions linked in the same way (EXTENDING.md).
//
//	deckd -port N -pluginUUID X -registerEvent E -info J   run as the Stream Deck plugin (the app passes these)
//	deckd snap [-wait 3s] [-json]                            watch the live sessions briefly and print the picture
//	deckd frame [-wait 12s] [-out deck.png] [-view home]     draw the live deck to a picture, no Stream Deck needed
//	deckd doctor                                             check the settings and what the deck needs
//	deckd preview [-port 0] [-live] [-live-extensions]       the deck in a browser page on 127.0.0.1 (dry runs unless -live)
//	deckd bundle [-out dist] [-native]                       build the plugin folder and the profile
//	deckd install [-yes] [-console] [-from dist/...]         copy this plugin and optionally seed a first Console layout
//	deckd --version                                         report the build without starting a plugin
//	deckd statusline                                         Claude Code's statusLine command: keep the usage figures for the deck
//	deckd replay [-turn-debounce 20s]                        answer the replay harness on stdin and stdout
//	                                                         (tools/replay/ADAPTER.md: replay.mjs --engine "deckd replay")
package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	_ "time/tzdata" // usage-limit reset times name their zone; the plugin may start without the system zone files

	"github.com/topazoo/deckd/internal/actions"
	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/auto"
	"github.com/topazoo/deckd/internal/bridge"
	"github.com/topazoo/deckd/internal/bundle"
	"github.com/topazoo/deckd/internal/calendar"
	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/device"
	"github.com/topazoo/deckd/internal/easelmetrics"
	"github.com/topazoo/deckd/internal/engine/gates"
	"github.com/topazoo/deckd/internal/engine/github"
	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/engine/model"
	_ "github.com/topazoo/deckd/internal/extensions" // files there register themselves (EXTENDING.md)
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/host"
	"github.com/topazoo/deckd/internal/intake/safe"
	"github.com/topazoo/deckd/internal/layout"
	"github.com/topazoo/deckd/internal/pairing"
	"github.com/topazoo/deckd/internal/pictures"
	"github.com/topazoo/deckd/internal/preview"
	"github.com/topazoo/deckd/internal/render"
	"github.com/topazoo/deckd/internal/render/label"
	"github.com/topazoo/deckd/internal/replay"
	"github.com/topazoo/deckd/internal/scripts"
	"github.com/topazoo/deckd/internal/sources"
	"github.com/topazoo/deckd/internal/spectrum"
	"github.com/topazoo/deckd/internal/version"
	"github.com/topazoo/deckd/internal/wake"
)

func Main() {
	if len(os.Args) == 2 && (os.Args[1] == "--version" || os.Args[1] == "version") {
		fmt.Println("deckd", version.Self())
		return
	}
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-") {
		switch os.Args[1] {
		case "easel":
			os.Exit(easelCmd(os.Args[2:]))
		case "snap":
			os.Exit(snap(os.Args[2:]))
		case "frame":
			os.Exit(frame(os.Args[2:]))
		case "doctor":
			os.Exit(doctor())
		case "preview":
			os.Exit(previewCmd(os.Args[2:]))
		case "bundle":
			os.Exit(bundleCmd(os.Args[2:]))
		case "install":
			os.Exit(install(os.Args[2:]))
		case "unpair":
			os.Exit(unpair(os.Args[2:]))
		case "replay":
			os.Exit(replayCmd(os.Args[2:]))
		case "statusline":
			os.Exit(statusline())
		}
		fmt.Fprintf(os.Stderr, "unknown command %q\n", os.Args[1])
		os.Exit(2)
	}
	os.Exit(plugin(os.Args[1:]))
}

// stateDir is where the deck keeps its own files: receipts, spot memory, the log.
func stateDir() string {
	home, _ := os.UserHomeDir()
	d := filepath.Join(home, ".deckd")
	_ = os.MkdirAll(d, 0o700)
	return d
}

// browserProblems names the browsers "browsers" lists that the deck cannot read: their tabs stay off the deck. The
// config package cannot say so itself, as the browsers are package apps's.
func browserProblems(cfg *config.Config) []string {
	var out []string
	for _, b := range cfg.Browsers {
		if apps.BrowserNamed(b) == "" {
			out = append(out, fmt.Sprintf("browsers: the deck cannot read %q's tabs (it reads %s)", b, strings.Join(apps.Browsers(), ", ")))
		}
	}
	return out
}

// setup loads the config and applies it to the packages that read it.
func setup(logf func(string, ...any)) *config.Config {
	cfg, err := config.Load(config.Path())
	if cfg.EaselEnabled() {
		render.LoadTheme(filepath.Join(filepath.Dir(config.Path()), "theme"))
	}
	if err != nil {
		logf("config: %v (using defaults)", err)
		layout.SetSettingsProblem(err.Error()) // MORE and SETTINGS say so on the deck
	}
	for _, p := range append(cfg.Check(), browserProblems(cfg)...) {
		logf("config: %s", p)
	}
	gates.SetMe(cfg.Login(github.GH))
	gates.TrustedAuthors = cfg.TrustedAuthors
	github.Bot = cfg.ReviewBot
	github.AtlantisUser = cfg.AtlantisUser
	github.AtlantisOn = cfg.ToolOn("atlantis")
	layout.SetRepoWords(cfg.RepoDrop, cfg.RepoShort)
	model.SetLinkHosts(cfg.LinkHosts())
	model.SetJiraKeys(cfg.JiraKeys)
	label.AddGeneric(cfg.LabelDrop...)
	layout.ReceiptsPath = filepath.Join(stateDir(), "receipts.jsonl")
	if gates.Login() == "" {
		logf("github login unknown: every gate refuses until gh answers (asked again each minute), or set githubLogin")
	}
	return cfg
}

func snap(args []string) int {
	fs := flag.NewFlagSet("snap", flag.ExitOnError)
	wait := fs.Duration("wait", 3*time.Second, "how long to watch before printing")
	asJSON := fs.Bool("json", false, "print the whole picture as JSON")
	_ = fs.Parse(args) // ExitOnError: a bad flag exits with its message
	logf := func(f string, a ...any) { fmt.Fprintf(os.Stderr, f+"\n", a...) }
	setup(logf) // the same login, Review Bot and words as the deck, so this picture matches what the keys show
	h, err := live.New(live.Config{Log: logf})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), *wait)
	defer cancel()
	go h.Run(ctx)
	<-ctx.Done()
	s := h.Snapshot()
	if *asJSON {
		e := json.NewEncoder(os.Stdout)
		e.SetIndent("", " ")
		if err := e.Encode(s); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0
	}
	names := make([]string, 0, len(s.Sources))
	for k := range s.Sources {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		v := s.Sources[k]
		fmt.Printf("source %-12s ok=%-5v stale=%-5v %s\n", k, v.OK, v.Stale, v.Error)
	}
	fmt.Printf("focus %s %s; signing %d; sso token ends %s; prs %d\n", s.Focus.App, s.Focus.Tty, len(s.Signing), s.SSO.Local().Format("15:04"), len(s.PRs))
	for _, x := range s.Sessions {
		ask := ""
		if x.Ask != nil {
			ask = x.Ask.Verb + " " + x.Ask.Obj
		}
		fmt.Printf("%-8s %-6s %-6s %-10s %-12s gates=%d prs=%d links=%d focused=%v ask=%q activity=%q\n", x.ID[:8], x.Tty, x.Status, x.Lane, x.State, len(x.Gates), len(x.PRs), len(x.Links), x.Focused, ask, x.Activity)
	}
	return 0
}

// replayCmd feeds recorded transcript records through the engine and answers what each key would show, speaking the
// replay harness's NDJSON exchange on stdin and stdout (tools/replay/ADAPTER.md). It reads no files and runs nothing:
// the harness sends the records and the stand-in for Claude Code's live status.
func replayCmd(args []string) int {
	fs := flag.NewFlagSet("replay", flag.ExitOnError)
	debounce := fs.Duration("turn-debounce", live.DefaultTurnDebounce, "how long a finished turn stays finished before its key lights (0: at once)")
	_ = fs.Parse(args) // ExitOnError: a bad flag exits with its message
	d := *debounce
	if d <= 0 {
		d = -1 // Config: a negative wait lights at once
	}
	r := live.NewReplay(d)
	err := replay.Serve(os.Stdin, os.Stdout, r)
	fed, bad := r.Lines()
	fmt.Fprintf(os.Stderr, "deckd replay: %d records fed, %d the engine could not read\n", fed, bad)
	if err != nil {
		fmt.Fprintln(os.Stderr, "deckd replay:", err)
		return 1
	}
	return 0
}

// frame draws the live deck once, as the Stream Deck would show it, into a picture.
func frame(args []string) int {
	fs := flag.NewFlagSet("frame", flag.ExitOnError)
	wait := fs.Duration("wait", 12*time.Second, "how long to watch before drawing (GitHub's first read takes a few seconds)")
	out := fs.String("out", "deck.png", "where to write the picture")
	view := fs.String("view", "home", "a page: home, chats, closed, prs, plans, commands, newchat, docs, sites, artifacts, more; or pr:<owner/repo#n>, plan:<command>; an extension's page as <extension>:<page>[:<id>]; a page of your settings as page:<name>")
	_ = fs.Parse(args) // ExitOnError: a bad flag exits with its message
	logf := func(f string, a ...any) { fmt.Fprintf(os.Stderr, f+"\n", a...) }
	cfg := setup(logf)
	h, err := live.New(live.Config{Log: logf, SSOCheck: ssoCheck(cfg)})
	if err != nil {
		logf("%v", err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), *wait)
	defer cancel()
	go h.Run(ctx)
	// Auto-approve's saved state and their pull requests, read only: the deck's own process is the one that acts.
	approver := auto.New(cfg.AutoApprove, github.GH, github.Run, filepath.Join(stateDir(), "automations.json"), nil, nil).ReadOnly()
	go approver.Check(ctx)
	meetings := calendar.New(calendar.KeychainFeed, cfg.CalendarEmail, nil)
	go meetings.Check(ctx)
	// The app reads that need no permission (Slack's badge, the Mac's input level, the AWS roles): run from a shell,
	// reading the browser or Zoom would make macOS ask on the shell's behalf.
	desk := apps.New(cfg, apps.SystemRun, nil, nil).Only("slack", "mic", "aws")
	go desk.Run(ctx)
	extSources := sources.Start(ctx, nil)
	console := startConsole(ctx, cfg, nil, nil, nil)
	// The extensions in other languages run until the picture is drawn, not only while it waits.
	extCtx, stopExts := context.WithCancel(context.Background())
	exts := host.Start(extCtx, cfg, logf, nil)
	defer func() {
		stopExts()
		exts.Wait()
	}()
	v := frameView(*view, cfg)
	pics := pictureStore(cfg, nil, logf)
	mem := layout.Load(filepath.Join(stateDir(), "spots.json"))
	// The keep-awake the deck started, read the way the device reads it (only reads: awake.json and a signal-0 check).
	awake := (&actions.Env{AwakePath: filepath.Join(stateDir(), "awake.json"), Run: actions.SystemRunner()}).AwakeUntil(time.Now())
	input := func() layout.Input {
		return layout.Input{Snap: h.Snapshot(), Now: time.Now(), View: v, Mem: mem, Cfg: cfg, Auto: approver.State(), Calendar: meetings.State(),
			Apps: desk.State(), Ext: extOf(extSources.Values, console)(), AwakeUntil: awake}
	}
	// Drawn while it waits too, as the deck draws: an extension's page hears it is on show and sends its keys.
	tick := time.NewTicker(500 * time.Millisecond)
	for waiting := true; waiting; {
		select {
		case <-ctx.Done():
			waiting = false
		case <-tick.C:
			layout.Layout(input())
		}
	}
	tick.Stop()
	keys := layout.Layout(input())
	faces := make([]face.Key, len(keys))
	for i, k := range keys {
		faces[i] = k.Face
	}
	loadPictures(pics, faces, 5*time.Second)
	img, overflow := preview.Grid(faces, layout.Cols)
	if err := os.WriteFile(*out, preview.PNG(img), 0o600); err != nil { // a picture of your real sessions: yours only
		logf("%v", err)
		return 1
	}
	for _, o := range overflow {
		logf("overflow %s: %q", o.Where, o.Text)
	}
	fmt.Println(*out)
	return 0
}

// previewCmd shows the live deck in a browser page. Presses go to the same runtime the device uses; actions are dry
// runs (written to the receipts as such) unless -live is given.
func previewCmd(args []string) int {
	fs := flag.NewFlagSet("preview", flag.ExitOnError)
	port := fs.Int("port", 0, "port on 127.0.0.1 (0 picks a free one)")
	live_ := fs.Bool("live", false, "let presses really run actions (merges, applies, launchers)")
	liveExt := fs.Bool("live-extensions", false, "let presses run your extensions' and Go keys' own actions for real; deckd's own stay dry runs")
	_ = fs.Parse(args) // ExitOnError: a bad flag exits with its message
	logf := func(f string, a ...any) { fmt.Fprintf(os.Stderr, f+"\n", a...) }
	cfg := setup(logf)
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer cancel()
	var rt atomic.Pointer[device.Runtime]
	kick := func() {
		if r := rt.Load(); r != nil {
			r.Kick()
		}
	}
	var quiet atomic.Bool // nobody can see the deck: no key shows yet (device.Config.Quiet)
	quiet.Store(true)
	hub, err := live.New(live.Config{Log: logf, OnChange: kick, SSOCheck: ssoCheck(cfg), Quiet: quiet.Load})
	if err != nil {
		logf("hub: %v", err)
		return 1
	}
	srv := preview.New(func(i int, down bool) {
		if r := rt.Load(); r != nil {
			ev := device.Event{Event: "keyUp", Context: "k" + strconv.Itoa(i)}
			if down {
				ev.Event = "keyDown"
			}
			r.Handle(ev)
		}
	})
	desk := apps.New(cfg, apps.SystemRun, func() string { return hub.Snapshot().Focus.App }, kick)
	calls := bridge.New(bridge.ExtensionIDs, func() { desk.Refresh("call") })
	calls.Log = logf
	if *live_ { // a dry run presses nothing, and must not hold the port the deck's own bridge needs
		callsKey(calls, logf)
		callsPairings(calls, logf)
	}
	desk.SetCalls(calls)
	desk.SetSignIn(hub.SSOUntil) // the role keys follow a sign-in at once
	desk.SetQuiet(quiet.Load)
	desk.SetLog(logf) // Zoom's Meeting menu names, for the call keys
	receipts := actions.NewReceipts(layout.ReceiptsPath)
	// The preview reads auto-approve but never acts on it: the deck's own process does.
	approver := auto.New(cfg.AutoApprove, github.GH, github.Run, filepath.Join(stateDir(), "automations.json"), nil, kick).ReadOnly()
	meetings := calendar.New(calendar.KeychainFeed, cfg.CalendarEmail, kick)
	env := &actions.Env{Cfg: cfg, Receipts: receipts, Hub: hub, Snap: hub.Snapshot,
		Fetch: actions.Fetcher(github.Run), Exec: actions.Exec,
		FetchRun: actions.RunFetcher(github.Run), Reviews: actions.ReviewFetcher(github.Run), Run: actions.SystemRunner(), DryRun: !*live_, LiveExtensions: *liveExt,
		AwakePath: filepath.Join(stateDir(), "awake.json"), Apps: desk, Auto: approver}
	scriptRunner := scripts.New(cfg, kick)
	extSources := sources.Start(ctx, kick)
	console := startConsole(ctx, cfg, env, quiet.Load, kick)
	pics := pictureStore(cfg, kick, logf)
	r := device.New(device.Config{
		Quiet:    deckSeen(&quiet, logf, hub, desk),
		Ext:      extOf(scriptRunner.Results, extSources.Values, console),
		Apps:     desk.State,
		Auto:     approver.State,
		Calendar: meetings.State,
		Send: func(msg any) error {
			m, ok := msg.(map[string]any)
			if !ok || m["event"] != "setImage" {
				return nil
			}
			c, _ := m["context"].(string)
			p, _ := m["payload"].(map[string]any)
			img, _ := p["image"].(string)
			if i, err := strconv.Atoi(strings.TrimPrefix(c, "k")); err == nil {
				srv.SetImage(i, img)
			}
			return nil
		},
		PictureClock: pics.Clock,
		Draw: func(f face.Key) ([]byte, error) {
			b, _ := render.Draw(f)
			return b, nil
		},
		Snap:    hub.Snapshot,
		Perform: env.Perform,
		Idle:    func() (time.Duration, bool) { return 0, false }, // the page is in front of you: never away
		Log:     logf,
		Memory:  layout.NewMemory(),
		Cfg:     cfg,
		Clip:    clipboard,
		Awake:   env.AwakeUntil,
	})
	rt.Store(r)
	for i := 0; i < layout.N; i++ {
		ev := device.Event{Event: "willAppear", Context: "k" + strconv.Itoa(i)}
		ev.Payload.Coordinates = &struct {
			Column int `json:"column"`
			Row    int `json:"row"`
		}{i % layout.Cols, i / layout.Cols}
		ev.Payload.Controller = "Keypad"
		r.Handle(ev)
	}
	url, err := srv.Listen(*port)
	if err != nil {
		logf("listen: %v", err)
		return 1
	}
	scriptRunner.Start(ctx)
	exts := host.Start(ctx, cfg, logf, kick)
	go hub.Run(ctx)
	go loginLater(ctx, cfg, logf, kick)
	slept := &sleeper{logf: logf, hub: hub, desk: desk, zoneAtStart: zoneLink(), zoneNow: zoneLink, redraw: kick}
	go wake.Watch(ctx, slept.woke)
	go desk.Run(ctx)
	go approver.Run(ctx)
	go meetings.Run(ctx)
	if *live_ {
		go func() {
			if err := calls.Serve(ctx, bridge.Port); err != nil {
				logf("calls bridge: %v", err)
			}
		}()
	} else {
		logf("calls bridge: off in a dry run, so the deck keeps port %d (Meet and Teams on the web show here with -live)", bridge.Port)
	}
	go r.Run(ctx)
	mode := "dry runs: presses run nothing (start with -live to change that)"
	switch {
	case *live_:
		mode = "LIVE: holds run real merges, applies and launchers"
	case *liveExt:
		mode = "dry runs, but your extensions' and Go keys' own actions run for real (-live-extensions)"
	}
	fmt.Printf("%s\n%s\nopen the address above in your browser; it carries this run's token. Ctrl-C stops.\n", url, mode)
	<-ctx.Done()
	exts.Wait()
	return 0
}

// bundleCmd builds the plugin folder (with this binary inside) and the MK.2 profile.
func bundleCmd(args []string) int {
	fs := flag.NewFlagSet("bundle", flag.ExitOnError)
	out := fs.String("out", "dist", "folder to write into")
	native := fs.Bool("native", false, "let the app run the binary directly instead of through the Node starter")
	extZip := fs.String("extension-zip", "", "write only the calls extension, as the zip the Chrome Web Store takes, to this file")
	_ = fs.Parse(args) // ExitOnError: a bad flag exits with its message
	if *extZip != "" {
		var buf bytes.Buffer
		err := bundle.ExtensionZip(&buf)
		if err == nil {
			err = os.WriteFile(*extZip, buf.Bytes(), 0o600)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "calls extension zip:", err)
			return 1
		}
		fmt.Println(*extZip)
		return 0
	}
	self, err := os.Executable()
	if err == nil {
		dir, err2 := bundle.Plugin(*out, self, *native)
		err = err2
		if err == nil {
			fmt.Println(dir)
		}
	}
	if err == nil {
		p := filepath.Join(*out, "deckd.streamDeckProfile")
		if err = bundle.Profile(p, "mk2"); err == nil {
			fmt.Println(p)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

// Install the running binary unless the user explicitly picked another bundle.
// A dist folder in the working directory may belong to an older checkout.
func install(args []string) int {
	fs := flag.NewFlagSet("install", flag.ExitOnError)
	from := fs.String("from", "", "install a built plugin folder instead of the running deckd")
	console := fs.Bool("console", false, "create the Console layout only if there are no settings yet")
	yes := fs.Bool("yes", false, "really copy it")
	extOnly := fs.Bool("extension", false, "write only the browser extension for Meet and Teams, not the plugin")
	_ = fs.Parse(args) // ExitOnError: a bad flag exits with its message
	if *console && *extOnly {
		fmt.Fprintln(os.Stderr, "-console needs a plugin install, remove -extension")
		return 1
	}
	ext := filepath.Join(stateDir(), bundle.ExtensionDir)
	if *extOnly {
		if err := bundle.Extension(ext); err != nil {
			fmt.Fprintln(os.Stderr, "browser extension:", err)
			return 1
		}
		extensionSteps(ext)
		return 0
	}
	to := pluginDir()
	if *from != "" {
		if _, err := os.Stat(filepath.Join(*from, "manifest.json")); err != nil {
			fmt.Fprintln(os.Stderr, "no built plugin at", *from, "(run deckd bundle first)")
			return 1
		}
	} else {
		tmp, err := os.MkdirTemp("", "deckd-install-")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer os.RemoveAll(tmp)
		self, err := os.Executable()
		if err == nil {
			*from, err = bundle.Plugin(tmp, self, false)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "building the plugin around this deckd:", err)
			return 1
		}
		fmt.Println("built the plugin around this deckd:", self)
	}
	fmt.Printf("copy %s\n  to %s\nand write the browser extension for Meet and Teams to %s\n", *from, to, ext)
	if *console {
		fmt.Println("create the Console layout only if missing:", config.Path())
	}
	if !*yes {
		fmt.Println("not copied: run again with -yes, then quit and reopen the Stream Deck app")
		return 0
	}
	if *console {
		if err := installConsole(config.Path()); err != nil {
			fmt.Fprintln(os.Stderr, "Console settings:", err)
			return 1
		}
	}
	if err := os.RemoveAll(to); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err := bundle.CopyTree(*from, to); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Println("copied: quit and reopen the Stream Deck app; deckd asks it for deckd's profile if the device shows none of its keys")
	if err := bundle.Extension(ext); err != nil {
		fmt.Fprintln(os.Stderr, "browser extension:", err)
		return 1
	}
	extensionSteps(ext)
	return 0
}

// extensionSteps says what to do with the browser extension deckd install wrote to ext.
func extensionSteps(ext string) {
	fmt.Println("browser extension written to " + ext + ". In each browser you join Meet or Teams calls from: open its")
	fmt.Println("  extensions page (dia://extensions, chrome://extensions), turn on Developer mode, Load unpacked, then")
	fmt.Println("  Cmd+Shift+G and " + ext + ". Its pairing page opens: pair it with a hold on the deck.")
	fmt.Println("  Already loaded: press the extension's reload button on that page.")
}

// watchSettings follows the settings file while the deck runs: a file that did not read became the defaults with no
// sign on the deck, and a fixed file needed a restart (audit 2026-12-08). An edit that does not read is shown on the
// deck while the deck keeps the settings it has; an edit back to those settings clears that; an edit that reads stops
// deckd so the Stream Deck app starts it again, and the new run reads the file at its start. It stops once in two
// minutes.
func watchSettings(ctx context.Context, running *config.Config, ready chan<- struct{}, logf func(string, ...any),
	redraw func(), problem func(string), restart func() error) {
	var asked time.Time
	err := config.Watch(ctx, config.Path(), ready, func(next *config.Config, err error) {
		switch {
		case err != nil:
			problem(err.Error())
			logf("settings: %v (the deck keeps the settings it has)", err)
		case config.Same(next, running):
			problem("")
		case asked.IsZero() || time.Since(asked) > 2*time.Minute:
			asked = time.Now()
			problem("")
			logf("settings changed: deckd starts again to read them")
			if err := restart(); err != nil {
				logf("settings: deckd did not stop (%v): quit and reopen the Stream Deck app", err)
			}
		}
		redraw()
	})
	if err != nil {
		logf("settings: not watched (%v): a change needs a restart of the plugin", err)
	}
}

// startAgainStatus is the exit status after which the Stream Deck app starts deckd again: it did within 3 s after deckd
// stopped with status 2, 2 of 2 (2026-12-09, Stream Deck 7.6.1).
const startAgainStatus = 2

// refresher reads again on a wake: the hub and the apps poller.
type refresher interface{ Refresh(names ...string) }

// sleeper reads again what a sleep made old. Go's clock stops while the Mac sleeps, so the pollers waited out the rest
// of their intervals after a wake, up to 10 minutes for AWS's roles (audit 2026-12-08, lifecycle 11). Go also reads
// the time zone at the start only, so after travel the deck showed times in the old zone (lifecycle 12).
type sleeper struct {
	logf        func(string, ...any)
	hub, desk   refresher
	zoneAtStart string        // the time zone link at the start (zoneLink); "" never moves
	zoneNow     func() string // the link now
	restart     func() error  // stops deckd so the Stream Deck app starts it again; nil in a preview
	redraw      func()
	asked       bool // a restart was asked for (wake.Watch calls woke on one goroutine)
}

func (s *sleeper) woke(slept time.Duration) {
	s.logf("woke after about %s asleep: reading GitHub, AWS and the apps again", slept.Round(time.Minute))
	s.hub.Refresh("github", "agents", "focus")
	s.desk.Refresh("aws", "browser", "call", "slack", "mic")
	if now := s.zoneNow(); s.zoneAtStart != "" && now != "" && now != s.zoneAtStart && !s.asked {
		from, to := zoneName(s.zoneAtStart), zoneName(now)
		if s.restart == nil {
			s.logf("time zone: %s now, %s at the start: restart deckd preview to show times in %s", to, from, to)
		} else {
			s.asked = true
			s.logf("time zone: %s now, %s at the start: deckd starts again to read it", to, from)
			if err := s.restart(); err != nil {
				s.logf("time zone: deckd did not stop (%v): quit and reopen the Stream Deck app", err)
			}
		}
	}
	s.redraw()
}

// zoneFile is the link macOS keeps to the time zone. Go reads the local zone from it once, at the start.
const zoneFile = "/etc/localtime"

// zoneLink is where zoneFile points now; "" when TZ is set (Go took the zone from it, which a move does not change)
// or the link does not read.
func zoneLink() string {
	if _, set := os.LookupEnv("TZ"); set {
		return ""
	}
	l, err := os.Readlink(zoneFile)
	if err != nil {
		return ""
	}
	return l
}

// zoneName is a zone link's name: America/Los_Angeles for /var/db/timezone/zoneinfo/America/Los_Angeles.
func zoneName(link string) string {
	if _, n, ok := strings.Cut(link, "zoneinfo/"); ok {
		return n
	}
	return link
}

// deckSeen is the runtime's Quiet. While nobody can see the deck the reads slow down (quiet, which the hub and the
// apps poller read), and once it is seen again the fast reads run at once (audit 2026-12-08, lifecycle 10). AWS's
// roles and the read of every PR keep their pace either way, so they are not asked for.
func deckSeen(quiet *atomic.Bool, logf func(string, ...any), hub, desk refresher) func(bool, string) {
	return func(q bool, why string) {
		quiet.Store(q)
		if q {
			logf("deck out of view (%s): the front app and Slack are read once a minute; the browser, mic and calls not at all", why)
			return
		}
		logf("deck in view: reading the front app, GitHub and the apps at once")
		hub.Refresh("focus", "github")
		desk.Refresh("browser", "call", "slack", "mic")
	}
}

// loginEvery is how often the deck asks gh for your login while it does not know it.
var loginEvery = time.Minute

// loginLater asks gh for your GitHub login every loginEvery while the deck does not know it, keeps the first answer and
// redraws. Read only at the start, a start before the network was up, or while gh's sign-in had lapsed, left every PR
// not yours until a restart (audit 2026-12-08).
func loginLater(ctx context.Context, cfg *config.Config, logf func(string, ...any), redraw func()) {
	if gates.Login() != "" {
		return
	}
	t := time.NewTicker(loginEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if l := cfg.Login(github.GH); l != "" {
				gates.SetMe(l)
				logf("github login: %s (gh answered after the start)", l)
				redraw()
				return
			}
		}
	}
}

// callsKey gives the calls bridge its pairing key, from the extension's folder that deckd install writes. Without one
// the bridge does not listen, and says so in the log.
func callsKey(calls *bridge.Bridge, logf func(string, ...any)) {
	k, err := pairing.ReadKey(filepath.Join(stateDir(), bundle.ExtensionDir, pairing.KeyFile))
	switch {
	case err == nil:
		calls.Key = k
	case !errors.Is(err, os.ErrNotExist):
		logf("calls bridge: %v", err)
	}
}

// pairingsFile is where deckd keeps the keys of the browsers paired on the deck.
func pairingsFile() string { return filepath.Join(stateDir(), "pairings.json") }

// callsPairings gives the calls bridge the browsers paired on the deck, so a copy of the extension with no key file
// (one from a store) can pair. A file deckd cannot use is logged and left alone; the key file still works.
func callsPairings(calls *bridge.Bridge, logf func(string, ...any)) {
	s, err := pairing.OpenStore(pairingsFile())
	if err != nil {
		logf("calls bridge: %v", err)
		return
	}
	calls.Pairings = s
}

// unpair lists the browsers paired on the deck and, given an id (or its first letters) or "all", forgets them: that
// browser's extension pairs again the next time it connects.
func unpair(args []string) int {
	s, err := pairing.OpenStore(pairingsFile())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if len(args) == 0 {
		for _, p := range s.List() {
			fmt.Printf("%s  %s, paired %s\n", p.ID[:8], p.Browser, p.Added.Local().Format("2006-01-02 15:04"))
		}
		if len(s.List()) == 0 {
			fmt.Println("no browsers paired on the deck")
		}
		fmt.Println("deckd unpair <id> forgets one (its first letters will do); deckd unpair all forgets every one")
		return 0
	}
	prefix := args[0]
	if prefix == "all" {
		prefix = ""
	} else if len(prefix) < 4 {
		fmt.Fprintln(os.Stderr, "give at least the first 4 letters of an id, or all")
		return 2
	}
	n, err := s.Remove(prefix)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Printf("forgot %d %s: each pairs again on the deck at its next connection\n", n, map[bool]string{true: "browser", false: "browsers"}[n == 1])
	return 0
}

// pluginDir is where the Stream Deck app keeps deckd's plugin.
func pluginDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "Application Support", "com.elgato.StreamDeck", "Plugins", bundle.PluginUUID+".sdPlugin")
}

// startLine is the log's first line from each plugin start. It names the build, so the log tells two builds apart.
func startLine(pid int, b version.Build) string {
	return fmt.Sprintf("start, pid %d, %s", pid, b)
}

// lastStart reads the deck's log for its last start: when, and the build it named ("" from a build that names none).
func lastStart(log string) (at, build string) {
	for _, l := range strings.Split(log, "\n") {
		if len(l) < 25 { // "2006-01-02 15:04:05.000 " and a word
			continue
		}
		if msg := l[24:]; strings.HasPrefix(msg, "start, pid ") {
			at, build = l[:19], ""
			if _, rest, ok := strings.Cut(strings.TrimPrefix(msg, "start, pid "), ", "); ok {
				build = rest
			}
		}
	}
	return at, build
}

// pluginBuild says which build the Stream Deck app runs: the binary in its plugin folder, and the build the deck's
// log named when it last started. Another copy of deckd installed under the same plugin id replaces this one without
// a word (on 2026-12-08, five times in a morning), so doctor names both and says when either is not this build.
func pluginBuild(dir string, self version.Build, logPath string) (bool, string) {
	var m struct{ Name, Version string }
	b, err := os.ReadFile(filepath.Join(dir, "manifest.json")) // #nosec G304 -- the app's folder for deckd's plugin id
	if err != nil {
		return false, "not installed at " + dir + ": deckd bundle, then deckd install -yes"
	}
	_ = json.Unmarshal(b, &m) // a manifest that does not read names no version
	installed := version.File(filepath.Join(dir, "bin", "deckd"))
	plug := "plugin " + orNone(clipWord(m.Version))
	if !installed.Same(self) {
		return false, "the app's plugin is another build: " + installed.String() + " (" + plug + "); this deckd is " +
			self.String() + ": deckd bundle, then deckd install -yes, then quit and reopen the Stream Deck app"
	}
	log, err := os.ReadFile(logPath) // #nosec G304 -- the deck's own log, in its state folder
	if err != nil {
		return true, "installed (" + plug + "); no start in the deck's log yet"
	}
	at, build := lastStart(string(log))
	switch {
	case at == "":
		return true, "installed (" + plug + "); no start in the deck's log yet"
	case build == "":
		return false, "installed (" + plug + "), but the deck started at " + at + " from a build that names no build (an " +
			"older deckd or another copy): quit and reopen the Stream Deck app"
	case build != self.String():
		return false, "installed (" + plug + "), but the deck started at " + at + " as " + clipWord(build) +
			": quit and reopen the Stream Deck app"
	}
	return true, "the app runs this build (" + plug + "), since " + at
}

// clipWord keeps a word read from another program's file to a line's length.
func clipWord(s string) string {
	if r := []rune(s); len(r) > 80 {
		return string(r[:80])
	}
	return s
}

func doctor() int {
	fmt.Printf("     %-16s %s\n", "version", version.Self())
	bad := 0
	say := func(ok bool, what, detail string) {
		mark := "ok  "
		if !ok {
			mark, bad = "FIX ", bad+1
		}
		fmt.Printf("%s %-16s %s\n", mark, what, detail)
	}
	cfg, err := config.Load(config.Path())
	say(err == nil, "config", config.Path()+errText(err))
	for _, p := range append(cfg.Check(), browserProblems(cfg)...) {
		say(false, "config", p)
	}
	host.Declare(cfg) // the grid may name their tiles
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	for _, r := range host.Check(ctx, cfg) {
		say(r.Err == nil && len(r.Missing) == 0, "extension", extensionLine(r))
	}
	// Each screen laid out in the settings or an extension's code, where its layout comes from, and what is wrong
	// with it: after the extensions' check, which reads the layouts in their code.
	for _, screen := range layout.LaidOutScreens(cfg) {
		problems := layout.CheckLayout(screen, layout.LayoutOf(cfg, screen))
		say(len(problems) == 0, "layout", screen+": from "+layout.LayoutSource(cfg, screen))
		for _, p := range problems {
			say(false, "layout", p)
		}
	}
	if len(cfg.Place) > 0 { // keys the settings put in the spot of deckd's own
		problems := layout.CheckPlace(cfg)
		var placed []string
		for _, t := range slices.Sorted(maps.Keys(cfg.Place)) {
			placed = append(placed, t+" in place of "+cfg.Place[t])
		}
		say(len(problems) == 0, "place", strings.Join(placed, ", "))
		for _, p := range problems {
			say(false, "place", p)
		}
	}
	if len(cfg.Gates) == 0 {
		fmt.Printf("     %-16s %s\n", "gates", "off: gate keys show status only (settings \"gates\": merge, apply, run, deploy)")
	} else {
		fmt.Printf("     %-16s %s\n", "gates", strings.Join(cfg.Gates, ", ")+": a completed hold runs them")
	}
	if cfg.GateOn("merge") && slices.Contains(cfg.Gates, "apply") && !cfg.GateOn("apply") {
		say(false, "gates", "apply is off until \"tools\" names atlantis")
	}
	fmt.Printf("     %-16s %s\n", "frames", fmt.Sprintf("%d a second for moving keys (settings \"frameRate\", %d to %d; \"frameTest\" puts FRAME RATE on MORE)", cfg.Frames(), config.MinFrameRate, config.MaxFrameRate))
	if cfg.GalleryOn() {
		web := 0
		for _, it := range cfg.Gallery.Items {
			if strings.HasPrefix(it.Image, "https://") {
				web++
			}
		}
		fmt.Printf("     %-16s %s\n", "gallery", fmt.Sprintf("%s: %d pictures (%d fetched with curl the first time each shows, kept in %s)",
			cfg.GalleryName(), len(cfg.Gallery.Items), web, filepath.Join(stateDir(), "gallery")))
	}
	var on, off []string
	for _, t := range config.KnownTools {
		if cfg.ToolOn(t) {
			on = append(on, t)
		} else {
			off = append(off, t)
		}
	}
	fmt.Printf("     %-16s on: %s; off: %s (settings \"tools\")\n", "tools", orNone(strings.Join(on, ", ")), orNone(strings.Join(off, ", ")))
	login := cfg.Login(github.GH)
	say(login != "", "github login", orNone(login))
	if cfg.ToolOn("aws") { // off, the tools line says so; no AWS is nothing to fix
		say(cfg.SSO() != "", "aws sso session", orNone(cfg.SSO()))
	}
	cctx, ccancel := context.WithTimeout(context.Background(), 60*time.Second)
	b, err := calendar.KeychainFeed(cctx)
	ccancel()
	switch {
	case errors.Is(err, calendar.ErrNoFeed):
		fmt.Printf("     %-16s %s\n", "calendar", "off: no feed address in the Keychain (security add-generic-password -U -s \""+calendar.KeychainService+"\" -a "+calendar.KeychainAccount+" -w)")
	case err != nil:
		say(false, "calendar", err.Error())
	default:
		now := time.Now()
		f, rerr := calendar.Read(b, now, now.Add(24*time.Hour), cfg.CalendarEmail)
		say(rerr == nil, "calendar", fmt.Sprintf("%d events, %d repeating (%d with rules not read), %d in the next day%s", f.Total, f.Repeat, f.Skipped, len(f.Events), errText(rerr)))
	}
	fmt.Printf("     %-16s %s\n", "calls extension", extensionWord(filepath.Join(stateDir(), "deckd.log"), filepath.Join(stateDir(), bundle.ExtensionDir)))
	if ps, err := pairing.OpenStore(pairingsFile()); err != nil {
		say(false, "paired browsers", err.Error())
	} else {
		var names []string
		for _, p := range ps.List() {
			names = append(names, p.Browser+" ("+p.Added.Local().Format("Jan 2")+")")
		}
		fmt.Printf("     %-16s %s\n", "paired browsers", orNone(strings.Join(names, ", "))+"; deckd unpair lists and forgets them")
	}
	fmt.Printf("     %-16s %s\n", "granola", granolaWord(apps.New(cfg, nil, nil, nil).ReadGranola(), cfg.Console))
	say(render.FontError() == nil, "fonts", errText(render.FontError()))
	_, err = exec.LookPath("claude")
	say(err == nil, "claude", errText(err))
	fmt.Printf("     %-16s %s\n", "run in chat", runInChatWord(cfg))
	_, err = os.Stat("/Applications/Elgato Stream Deck.app")
	say(err == nil, "stream deck app", errText(err))
	if err == nil {
		ok, detail := pluginBuild(pluginDir(), version.Self(), filepath.Join(stateDir(), "deckd.log"))
		say(ok, "plugin", detail)
		deviceProfiles(say)
	}
	fmt.Printf("     %-16s %s\n", "actions", strings.Join(actions.Kinds(), ", "))
	fmt.Printf("     %-16s %s\n", "tiles", strings.Join(layout.Tiles(), ", "))
	render.UserIcons = userIcons()
	fmt.Printf("     %-16s %s (yours go in %s, one path on a 256 grid each)\n", "icons", strings.Join(render.Icons(), ", "), userIcons())
	if bad > 0 {
		return 1
	}
	return 0
}

// extensionWord says, from the deck's log, whether the deckd calls browser extension reached the deck since the plugin
// last started. Meet and Teams in a browser need it for their call keys; without it a Meet tab gets GO TO MEET only.
// dir is the folder deckd install writes it to, which is the copy that holds the pairing key.
func extensionWord(path, dir string) string {
	b, err := os.ReadFile(path) // #nosec G304 -- the deck's own log, in its state folder
	if err != nil {
		return "no deck log yet: start the deck, then look again"
	}
	start, ext, nokey := "", "", ""
	for _, l := range strings.Split(string(b), "\n") {
		if len(l) < 25 { // "2006-01-02 15:04:05.000 " and a word
			continue
		}
		switch at, msg := l[:19], l[24:]; {
		case strings.HasPrefix(msg, "start, pid "):
			start, ext, nokey = at, "", ""
		case strings.HasPrefix(msg, "calls bridge: no pairing key"):
			nokey = at
		case strings.HasPrefix(msg, "calls extension: "):
			ext = at + " " + strings.TrimPrefix(msg, "calls extension: ")
		}
	}
	setup := "deckd install -yes writes it to " + dir + "; load it in each browser you join calls from " +
		"(dia://extensions, chrome://extensions: Developer mode, Load unpacked), then pair it on the deck"
	switch {
	case nokey != "":
		return "the deck has no pairing key, so it takes no extension (since " + nokey + "): " + setup
	case len(ext) > 20 && strings.HasPrefix(ext[20:], "refused"): // ext is the line's time, a space, then its words
		return "refused one that could not pair at " + ext[:19] + ": an older copy, or one from another folder. Reload " +
			dir + " in that browser and pair it on the deck (its toolbar button opens its pairing page)"
	case ext != "" && strings.HasSuffix(ext, "disconnected"):
		return "last heard " + ext + "; it connects again when the browser opens"
	case ext != "":
		return "connected at " + strings.TrimSuffix(ext, " connected")
	case start != "":
		return "not heard from since the deck started at " + start + ": " + setup
	}
	return "not heard from in the deck's log: " + setup
}

// deviceProfiles says which profile the Stream Deck app has set for each device. The app announces deckd's keys only
// while the device shows a page holding them, so on any other profile the deck runs but cannot draw. The app's
// settings are read through `defaults` (its live values, not a stale file), and only their Devices part is kept.
func deviceProfiles(say func(ok bool, what, detail string)) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	devices, err := exec.CommandContext(ctx, "/usr/bin/defaults", "export", "com.elgato.StreamDeck", "-").Output()
	if err == nil {
		extract := exec.CommandContext(ctx, "/usr/bin/plutil", "-extract", "Devices", "json", "-o", "-", "-")
		extract.Stdin = bytes.NewReader(devices)
		devices, err = extract.Output()
	}
	var ds []device.DeviceProfile
	if err == nil {
		home, _ := os.UserHomeDir()
		ds, err = device.DeviceProfiles(devices, filepath.Join(home, "Library", "Application Support", "com.elgato.StreamDeck", "ProfilesV3"), bundle.PluginUUID)
	}
	if err != nil {
		fmt.Printf("     %-16s %s\n", "device profile", "unknown: "+err.Error())
		return
	}
	for _, v := range profileVerdicts(ds) {
		say(v.ok, "device profile", v.detail)
	}
	home, _ := os.UserHomeDir()
	defaults, err := device.DefaultProfiles(filepath.Join(home, "Library", "Application Support", "com.elgato.StreamDeck", "ProfilesV3"), bundle.PluginUUID)
	if err != nil {
		return
	}
	if smart, err := device.SmartProfiles(filepath.Join(home, "Library", "Application Support", "com.elgato.StreamDeck", "ProfilesV3")); err == nil && len(smart) > 0 {
		names := make([]string, 0, len(smart))
		for _, p := range smart {
			names = append(names, fmt.Sprintf("%q (%s)", clipWord(p.Name), clipWord(p.App)))
		}
		fmt.Printf("     %-16s %s take the deck while their app is in front; deckd's keys come back with the next app\n",
			"smart profiles", strings.Join(names, ", "))
	}
	for _, p := range defaults {
		if p.Keys > 0 {
			say(true, "default profile", fmt.Sprintf("%q, with %d deckd keys: the app keeps deckd's keys when apps change",
				clipWord(p.Name), p.Keys))
			continue
		}
		say(false, "default profile", fmt.Sprintf("%q holds no deckd keys, and the app shows it in place of deckd's whenever "+
			"the app in front changes: make deckd's profile the default in the Stream Deck app", clipWord(p.Name)))
	}
}

// placeList is places as doctor writes them: "1, 2 and 15".
func placeList(places []int) string {
	words := make([]string, len(places))
	for i, p := range places {
		words[i] = strconv.Itoa(p)
	}
	if len(words) == 1 {
		return words[0]
	}
	return strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1]
}

type verdict struct {
	ok     bool
	detail string
}

// profileVerdicts is doctor's line for each device. deckd draws on any device whose profile holds its keys, so while
// one does, a device on another profile is only noted; with none, each says what to pick.
func profileVerdicts(ds []device.DeviceProfile) []verdict {
	drawn := ""
	for _, d := range ds {
		if d.Keys > 0 && drawn == "" {
			drawn = d.Device
		}
	}
	out := make([]verdict, 0, len(ds))
	for _, d := range ds {
		var v verdict
		switch {
		case d.Keys > 0:
			v = verdict{true, fmt.Sprintf("%s is set to %q, with %d deckd keys", d.Device, d.Profile, d.Keys)}
			if len(d.Missing) > 0 { // another action holds these places: deckd lays out 15 and draws nothing there
				v.detail += fmt.Sprintf("; places %s hold something else, where deckd draws nothing", placeList(d.Missing))
				if slices.Contains(d.Missing, 1) {
					v.detail += " (BACK is at place 1 on every page)"
				}
			}
		case drawn != "":
			v = verdict{true, fmt.Sprintf("%s is set to %q, with no deckd keys; deckd draws on %s", d.Device, d.Profile, drawn)}
		case d.Err != "":
			v = verdict{false, fmt.Sprintf("%s: its profile could not be read (%s): pick deckd's profile in the Stream Deck window", d.Device, d.Err)}
		case !d.Found:
			v = verdict{false, fmt.Sprintf("%s is set to a profile missing from the app's profiles (%s): pick deckd's profile in the Stream Deck window", d.Device, d.Profile)}
		default:
			v = verdict{false, fmt.Sprintf("%s is set to %q, which has no deckd keys, so the deck cannot draw: pick deckd's profile in the Stream Deck window", d.Device, d.Profile)}
		}
		out = append(out, v)
	}
	return out
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return " (" + err.Error() + ")"
}

func orNone(s string) string {
	if s == "" {
		return "(none)"
	}
	return s
}

// plugin runs the deck: the hub reads, the runtime draws and takes presses, actions run what a press asks for.
func plugin(args []string) int {
	fs := flag.NewFlagSet("deckd", flag.ContinueOnError)
	port := fs.Int("port", 0, "")
	uuid := fs.String("pluginUUID", "", "")
	register := fs.String("registerEvent", "", "")
	fs.String("info", "", "")
	if err := fs.Parse(args); err != nil || *port == 0 || *uuid == "" || *register == "" {
		fmt.Fprintln(os.Stderr, "Start deckd from the Stream Deck app, or see `deckd frame` and `deckd doctor`.")
		return 2
	}
	dir := stateDir()
	logf := openLog(filepath.Join(dir, "deckd.log"))
	logf("%s", startLine(os.Getpid(), version.Self()))
	cfg := setup(logf)

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer cancel()
	// startAgain stops this run so the Stream Deck app starts deckd again (startAgainStatus). A new run gets what this
	// one cannot: the keys of a deck the app attached again (device.HandBack), and the settings and time zone, which are
	// read at the start. The app's own restart link works only in its developer mode ("Feature only enabled in
	// developer mode", 2026-12-09). Ending the read drops the socket without a close message, as a stopped process does.
	var again atomic.Bool
	startAgain := func(why string) {
		if again.CompareAndSwap(false, true) {
			logf("stopping so the Stream Deck app starts deckd again: %s", why)
			cancel()
		}
	}
	// SIGQUIT starts deckd again, as Go's own SIGQUIT stop (status 2) did, but cleanly: that wrote a 79 KB dump of every
	// goroutine into the Stream Deck app's log each time (growth review of 2026-12-12), and a clean stop on its own
	// (status 0) would leave the plugin stopped, as the app starts deckd again only after status 2.
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGQUIT)
	go func() {
		select {
		case <-quit:
			startAgain("SIGQUIT")
		case <-ctx.Done():
		}
		signal.Stop(quit)
	}()

	var rt atomic.Pointer[device.Runtime]
	var quiet atomic.Bool // nobody can see the deck: no key shows yet (device.Config.Quiet)
	quiet.Store(true)
	hub, err := live.New(live.Config{Log: logf, SSOCheck: ssoCheck(cfg), Quiet: quiet.Load, OnChange: func() {
		if r := rt.Load(); r != nil {
			r.Kick()
		}
	}})
	if err != nil {
		logf("hub: %v", err)
		return 1
	}
	conn, err := device.Dial(ctx, *port, *register, *uuid)
	if err != nil {
		logf("connect: %v", err)
		return 1
	}
	defer func() {
		if !again.Load() {
			conn.Close()
		}
	}()

	spots := filepath.Join(dir, "spots.json")
	mem := layout.Load(spots)
	idle := idleRead // read once: goroutines that outlive plugin() never see a test put it back
	desk := apps.New(cfg, apps.SystemRun, func() string { return hub.Snapshot().Focus.App }, func() {
		if r := rt.Load(); r != nil {
			r.Kick()
		}
	})
	calls := bridge.New(bridge.ExtensionIDs, func() { desk.Refresh("call") })
	calls.Log = logf
	callsKey(calls, logf)
	callsPairings(calls, logf)
	desk.SetCalls(calls)
	desk.SetSignIn(hub.SSOUntil) // the role keys follow a sign-in at once
	desk.SetQuiet(quiet.Load)
	desk.SetLog(logf) // Zoom's Meeting menu names, for the call keys
	receipts := actions.NewReceipts(layout.ReceiptsPath)
	approver := auto.New(cfg.AutoApprove, github.GH, github.Run, filepath.Join(stateDir(), "automations.json"), approvalLog(receipts), func() {
		if r := rt.Load(); r != nil {
			r.Kick()
		}
	})
	meetings := calendar.New(calendar.KeychainFeed, cfg.CalendarEmail, func() {
		if r := rt.Load(); r != nil {
			r.Kick()
		}
	})
	env := &actions.Env{Cfg: cfg, Receipts: receipts, Hub: hub, Snap: hub.Snapshot,
		Fetch: actions.Fetcher(github.Run), Exec: actions.Exec,
		FetchRun: actions.RunFetcher(github.Run), Reviews: actions.ReviewFetcher(github.Run), Run: actions.SystemRunner(),
		AwakePath: filepath.Join(stateDir(), "awake.json"), Apps: desk, Auto: approver}
	var once sync.Map
	var overflows atomic.Int64
	// What the deck last sent to each key, as one picture: how to see the deck without standing at it.
	mirror := preview.NewMirror(filepath.Join(stateDir(), "deck.png"), layout.N, layout.Cols)
	// drawAt logs what a key's words did not fit, once each and no more than 500, and hands back the picture.
	drawAt := func(draw func(face.Key) ([]byte, []face.Overflow)) func(face.Key) ([]byte, error) {
		return func(f face.Key) ([]byte, error) {
			b, of := draw(f)
			for _, o := range of {
				if overflows.Load() >= 500 {
					break // logged once each, and no more than 500 remembered
				}
				if _, seen := once.LoadOrStore(o.Where+o.Text, true); !seen {
					overflows.Add(1)
					logf("overflow %s: %q", o.Where, o.Text)
				}
			}
			return b, nil
		}
	}
	pics := pictureStore(cfg, func() {
		if r := rt.Load(); r != nil {
			r.Kick()
		}
	}, logf)
	go pics.Tidy(ctx)
	go func() {
		if n := pictures.CleanCache(filepath.Join(stateDir(), "gallery"), time.Now()); n > 0 {
			logf("pictures: deleted %d cached pictures not used for 30 days", n)
		}
	}()
	scriptRunner := scripts.New(cfg, func() {
		if r := rt.Load(); r != nil {
			r.Kick()
		}
	})
	extSources := sources.Start(ctx, func() {
		if r := rt.Load(); r != nil {
			r.Kick()
		}
	})
	console := startConsole(ctx, cfg, env, quiet.Load, func() {
		if r := rt.Load(); r != nil {
			r.Kick()
		}
	})
	// Only the plugin gets a monitor. Construction performs no permission check
	// or capture. The physical console's Start hold is the sole entry point.
	var inputMeter device.SpectrumInput
	if cfg.Console {
		inputMeter = spectrum.New()
		defer inputMeter.Stop()
	}
	leave := takeHandOver(dir, time.Now()) // the decks the last run left on another profile, if it started deckd again
	r := device.New(device.Config{
		LeaveAlone: leave,
		Metrics: easelmetrics.New(ctx, func() {
			if v := rt.Load(); v != nil {
				v.Kick()
			}
		}),
		Spectrum:     inputMeter,
		Quiet:        deckSeen(&quiet, logf, hub, desk),
		Ext:          extOf(scriptRunner.Results, extSources.Values, console),
		Apps:         desk.State,
		Auto:         approver.State,
		Calendar:     meetings.State,
		Send:         conn.Send,
		Backlog:      conn.Backlog,
		Sent:         mirror.Key,
		PictureClock: pics.Clock,
		Draw:         drawAt(render.Draw),
		DrawSmall:    drawAt(func(f face.Key) ([]byte, []face.Overflow) { return render.DrawAt(f, render.DevicePixels) }),
		Snap:         hub.Snapshot,
		Perform:      env.Perform,
		Idle:         func() (time.Duration, bool) { return idle(ctx) },
		Log:          logf,
		Memory:       mem,
		Cfg:          cfg,
		Clip:         clipboard,
		Awake:        env.AwakeUntil,
		// The app announces deckd's keys only while a device shows a profile holding them: a device that shows none
		// 30 s after it connects is asked, once a run, for deckd's own (seen 2026-12-08: blank for hours after a
		// relaunch). The runtime logs what it saw and asked.
		Plugin:   *uuid,
		Profile:  bundle.ProfileName,
		Relaunch: startAgain,
	})
	rt.Store(r)
	if cfg.EaselEnabled() {
		go func() {
			if err := serveEasel(ctx, easelSocket(), r.Easel); err != nil {
				logf("easel: %s", err)
			}
		}()
	}
	scriptRunner.Start(ctx)
	exts := host.Start(ctx, cfg, logf, func() {
		if r := rt.Load(); r != nil {
			r.Kick()
		}
	})
	go hub.Run(ctx)
	go watchSettings(ctx, cfg, nil, logf, func() {
		if r := rt.Load(); r != nil {
			r.Kick()
		}
	}, layout.SetSettingsProblem, func() error { startAgain("the settings changed"); return nil })
	slept := &sleeper{logf: logf, hub: hub, desk: desk, zoneAtStart: zoneLink(), zoneNow: zoneLink,
		restart: func() error { startAgain("the time zone changed"); return nil },
		redraw: func() {
			if r := rt.Load(); r != nil {
				r.Kick()
			}
		}}
	go wake.Watch(ctx, slept.woke)
	go loginLater(ctx, cfg, logf, func() {
		if r := rt.Load(); r != nil {
			r.Kick()
		}
	})
	go desk.Run(ctx)
	go approver.Run(ctx)
	go meetings.Run(ctx)
	go func() {
		if err := calls.Serve(ctx, bridge.Port); err != nil {
			logf("calls bridge: %v", err)
		}
	}()
	go r.Run(ctx)
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				r.SaveMemory(spots)
			}
		}
	}()
	err = conn.Read(ctx, r.Handle)
	logf("stop: %v", err)
	// A write the app did not take in time closed the socket. The app starts deckd again only after status 2, so a
	// plain stop here left the deck dark until someone restarted the plugin (plugins review of 2026-12-12). A socket the
	// app closed itself, quitting or stopping the plugin, ends the run as before.
	if stall := conn.Stalled(); stall != nil && again.CompareAndSwap(false, true) {
		logf("stopping so the Stream Deck app starts deckd again: the app took no message for %s (%v)", device.WriteTimeout(), stall)
	}
	r.SaveMemory(spots)
	cancel() // the extensions are asked to stop, and given a moment to
	exts.Wait()
	if again.Load() {
		saveHandOver(dir, r.OnOtherProfiles(), time.Now())
		return startAgainStatus
	}
	return 0
}

// clipboard reads the clipboard; only START's tap calls it.
func clipboard() string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/bin/pbpaste").Output()
	if err != nil {
		return ""
	}
	if len(out) > 2048 {
		out = out[:2048]
	}
	return strings.TrimSpace(string(out))
}

// rotating is the deck's log file: it starts again (keeping one old file) whenever it passes 4 MB, so a fault that
// repeats every frame cannot fill the disk.
type rotating struct {
	mu   sync.Mutex
	path string
	f    *os.File
	size int64
}

const logMax = 4 << 20

func (r *rotating) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.f == nil || r.size+int64(len(p)) > logMax {
		if r.f != nil {
			_ = r.f.Close()
			_ = os.Rename(r.path, r.path+".1")
		} else if st, err := os.Stat(r.path); err == nil && st.Size() > logMax {
			_ = os.Rename(r.path, r.path+".1")
		}
		f, err := os.OpenFile(r.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			r.f = nil
			return len(p), nil // the deck runs on without a log
		}
		r.f = f
		r.size = 0
		if st, err := f.Stat(); err == nil {
			r.size = st.Size()
		}
	}
	n, err := r.f.Write(p)
	r.size += int64(n)
	return n, err
}

// openLog appends to the deck's log. Panics the deck contains are written there too, without their values.
func openLog(path string) func(string, ...any) {
	w := &rotating{path: path}
	safe.SetLog(w)
	return func(format string, a ...any) {
		fmt.Fprintf(w, "%s "+format+"\n", append([]any{time.Now().Format("2006-01-02 15:04:05.000")}, a...)...)
	}
}

// extOf joins what tiles read from Input.Ext: the script keys' results ("script:<name>") and the registered sources'
// values (by source name).
func extOf(parts ...func() map[string]any) func() map[string]any {
	return func() map[string]any {
		out := map[string]any{}
		for _, p := range parts {
			for k, v := range p() {
				out[k] = v
			}
		}
		return out
	}
}

// idleRead is how long the Mac has been idle and whether its screen is locked; the plugin test replaces it, since a
// locked screen makes the deck ignore presses.
var idleRead = live.Idle

// approvalLog writes auto-approve's approvals to the deck's receipts, before and after each runs.
func approvalLog(r *actions.Receipts) auto.Log {
	return func(phase, target string, cmd []string, ok *bool, word, out string) {
		_ = r.Write(actions.Receipt{At: time.Now(), Phase: phase, Kind: "autoApprove", Effect: "do", Label: "auto-approve",
			Target: target, Cmd: cmd, OK: ok, Word: word, Out: out})
	}
}

// ssoCheck is the hub's AWS sign-in check: nil while AWS is off, so the deck asks AWS nothing for someone who does
// not use it.
func ssoCheck(cfg *config.Config) func(context.Context) (bool, error) {
	if !cfg.ToolOn("aws") {
		return nil
	}
	return func(ctx context.Context) (bool, error) { return actions.CheckSSO(ctx, cfg) }
}

// runInChatWord says whether a hold types a chat's command into the chat: off until the settings' gates name "run",
// and off while ~/.claude/keybindings.json may change the keys it types.
func runInChatWord(cfg *config.Config) string {
	if !cfg.GateOn("run") {
		return "off: add \"run\" to gates to run a chat's commands in the chat on a hold"
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "off: no home folder"
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "keybindings.json")); err == nil {
		return "off: ~/.claude/keybindings.json may change ctrl+s, backspace or Return, so a hold copies instead"
	}
	return "on: a hold types a chat's command into its Terminal tab (Claude Code 2.1.333 or later)"
}

// frameView is the page deckd frame draws: an extension's page is <extension>:<page>, with :<id> after it when the
// page shows one of many things; deckd's own pages take one :<id>, as pr:<owner/repo#n>.
func frameView(view string, cfg *config.Config) layout.View {
	v := layout.View{Name: view, Entered: time.Now()}
	name, rest, ok := strings.Cut(view, ":")
	if !ok || name == "page" { // page:<name> is a page of the settings, by its whole name
		return v
	}
	if _, isExt := cfg.Extensions[name]; isExt {
		page, id, _ := strings.Cut(rest, ":")
		return layout.View{Name: name + ":" + page, ID: id, Entered: time.Now()}
	}
	return layout.View{Name: name, ID: rest, Entered: time.Now()}
}

// extensionLine is what deckd doctor says of an extension: what it adds, or why it would not start.
func extensionLine(r host.Report) string {
	if r.Err != nil {
		return r.Name + ": " + r.Err.Error()
	}
	m := r.Manifest
	kinds := make([]string, 0, len(m.Actions))
	for _, a := range m.Actions {
		e, _ := a.Effect.MarshalText()
		kinds = append(kinds, a.Kind+" ("+string(e)+")")
	}
	line := fmt.Sprintf("%s: protocol %d, version %s; tiles %s; pages %s; actions %s", r.Name, m.Protocol, orNone(m.Version),
		orNone(strings.Join(m.Tiles, ", ")), orNone(strings.Join(m.Pages, ", ")), orNone(strings.Join(kinds, ", ")))
	if m.SDKVersion != "" {
		line += "; SDK " + clipWord(m.SDKVersion)
		if m.SDKVersion != host.SDKVersion {
			line += " (bundled SDK " + host.SDKVersion + ")"
		}
	}
	if r.UnversionedSDK {
		line += "; SDK version unknown (check the extension's local copy)"
	}
	if m.PageLifecycle {
		line += "; page lifecycle"
	}
	if len(m.PagePolicies) > 0 {
		line += "; call policies " + strconv.Itoa(len(m.PagePolicies))
	}
	if len(r.Missing) > 0 {
		line += "; the grid or place names " + strings.Join(r.Missing, ", ") + ", which it does not have"
	}
	return line
}

// pictureStore keeps the pictures keys show, the gallery's in its order, and draws keys from it. Fetched pictures are
// kept in ~/.deckd/gallery, where the gallery kept them before any key had a picture of its own.
func pictureStore(cfg *config.Config, ready func(), logf func(string, ...any)) *pictures.Store {
	s := pictures.New(filepath.Join(stateDir(), "gallery"), pictures.Curl, ready, logf)
	addrs := make([]string, 0, len(cfg.Gallery.Items))
	for _, it := range cfg.Gallery.Items {
		addrs = append(addrs, it.Image)
	}
	s.Sequence(addrs)
	render.SetPictures(s.Part)
	render.UserIcons = userIcons()
	return s
}

// userIcons is the folder of your own icons, beside the settings file: ~/.config/deckd/icons.
func userIcons() string {
	if p := config.Path(); filepath.IsAbs(p) {
		return filepath.Join(filepath.Dir(p), "icons")
	}
	return ""
}

// loadPictures loads the pictures the faces show, waiting up to d for them, and sets each picture key at its first
// frame (or at why it has none), as the deck shows it when it first draws.
func loadPictures(pics *pictures.Store, faces []face.Key, d time.Duration) {
	for _, f := range faces {
		if f.Image != "" {
			pics.Part(f)
		}
	}
	for until := time.Now().Add(d); time.Now().Before(until); time.Sleep(50 * time.Millisecond) {
		waiting := false
		for _, f := range faces {
			if ph, _ := pics.Clock(f, 0); f.Image != "" && ph == pictures.PhaseLoading {
				waiting = true
			}
		}
		if !waiting {
			break
		}
	}
	for i, f := range faces {
		if f.Image != "" {
			faces[i].Phase, _ = pics.Clock(f, 0)
		}
	}
}

// Core Audio sees input activity, not the state of a transcript.
func granolaWord(g apps.Granola, console bool) string {
	if console && g.Installed {
		switch {
		case !g.Known:
			return "installed, input state unavailable. Transcribe is disabled"
		case g.Recording:
			return "input active. Open Granola to check or stop transcription"
		default:
			return "installed, input idle. Hold Transcribe for a new note with audio"
		}
	}
	switch {
	case !g.Installed:
		return "not on this Mac: no Granola keys"
	case !g.Known:
		return "installed; this macOS cannot say who records (14.2 and later can), so a hold starts a recording but no key says one runs"
	case g.Recording:
		return "installed, recording now (it takes audio input)"
	}
	return "installed, not recording; a hold on RECORD IN GRANOLA starts a note that records"
}
