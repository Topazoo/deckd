// Package host runs extensions in any language: programs the settings name, which add keys, pages and actions over
// the extension protocol (docs/protocol.md), JSON-RPC 2.0 with one message per line on their standard input and
// output.
//
// It is an ordinary user of package deck. An extension's tiles are a family named after it ("weather:now" in the
// grid); its pages and actions are registered by name as its manifest arrives; and deckd's rules (a tap never changes
// anything, a receipt before an action) hold for it as for any Go extension. An extension only describes keys: it
// never draws, never touches the device, and can name no action but its own and deckd's open, copy and page.
package host

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/fsnotify/fsnotify"
	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/layout"
	"github.com/topazoo/deckd/internal/version"
	"github.com/topazoo/deckd/internal/wire"
)

// timing is how long deckd waits for things; tests shorten it.
type timing struct {
	backoff, maxBackoff time.Duration // between restarts, doubling from backoff to maxBackoff
	initialize          time.Duration // for the answer to initialize
	action              time.Duration // for the answer to action/run
	shutdown            time.Duration // for the answer to shutdown, and again for it to exit
	state               time.Duration // the least time between two state messages
	pageGone            time.Duration // a page not drawn for this long is closed
	settle              time.Duration // how long a changed file of an extension's must be quiet before it starts again
}

var defaults = timing{backoff: time.Second, maxBackoff: time.Minute, initialize: 10 * time.Second,
	action: 30 * time.Second, shutdown: 2 * time.Second, state: 250 * time.Millisecond, pageGone: time.Second,
	settle: 500 * time.Millisecond}

const (
	maxLine     = 1 << 20 // the longest line deckd reads from an extension
	maxBad      = 100     // lines deckd could not use before it stops the extension
	crashes     = 5       // stops within crashWindow after which deckd gives up until it starts again
	crashWindow = 5 * time.Minute
	maxPages    = 32  // pages (one per id) kept per extension
	maxKeys     = 120 // keys kept per tile or page
	logLines    = 20  // lines of an extension's standard error logged per minute
	logBytes    = 1 << 10
	maxWarned   = 200  // problems remembered so each is logged once
	maxChecked  = 1000 // keys remembered as checked
)

// errChanged ends a run because a file the extension's command names changed: it starts again at once, and the run
// does not count as a stop (customization review, E13).
var errChanged = errors.New("a file in its command changed")

// errTooManyBad stops an extension that keeps sending what deckd cannot use.
var errTooManyBad = fmt.Errorf("it sent %d lines deckd could not use", maxBad)

// What deckd has registered for the life of the process: registries take a name once, and a restarted extension,
// or a second Host in a test, finds its names taken. The registered functions find the extension by name.
var (
	regMu    sync.Mutex
	current  = map[string]*ext{}
	families = map[string]bool{}
	pagesReg = map[string]bool{}
	kindsReg = map[string]wire.Effect{}
)

func lookup(name string) *ext {
	regMu.Lock()
	defer regMu.Unlock()
	return current[name]
}

type status int

const (
	notStarted status = iota
	starting
	running
	stopped
	gaveUp
)

// Host runs the extensions the settings name.
type Host struct {
	exts []*ext
	wg   sync.WaitGroup
}

// Declare registers the tiles of every extension in cfg without starting any: deckd doctor does it before it checks
// the grid.
func Declare(cfg *config.Config) { newHost(cfg, nil, nil, defaults) }

// Start registers the extensions in cfg and runs each until ctx ends. One that stops starts again, a second later
// and then twice as long each time up to a minute, until it stops five times in five minutes. log writes a line to
// deckd's log; kick asks the deck to draw again.
func Start(ctx context.Context, cfg *config.Config, log func(string, ...any), kick func()) *Host {
	return start(ctx, cfg, log, kick, defaults)
}

func start(ctx context.Context, cfg *config.Config, log func(string, ...any), kick func(), t timing) *Host {
	h := newHost(cfg, log, kick, t)
	for _, x := range h.exts {
		h.wg.Add(1)
		go func() {
			defer h.wg.Done()
			x.supervise(ctx)
		}()
	}
	return h
}

// Wait waits until every extension has stopped, after Start's ctx ended.
func (h *Host) Wait() { h.wg.Wait() }

func newHost(cfg *config.Config, log func(string, ...any), kick func(), t timing) *Host {
	if log == nil {
		log = func(string, ...any) {}
	}
	if kick == nil {
		kick = func() {}
	}
	h := &Host{}
	if cfg == nil {
		return h
	}
	names := make([]string, 0, len(cfg.Extensions))
	for n := range cfg.Extensions {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, name := range names {
		xc := cfg.Extensions[name]
		if len(xc.Command) == 0 || config.ReservedName(name) || !partName.MatchString(name) {
			log("extension %q: not started (deckd doctor says why)", name)
			continue
		}
		x := &ext{name: name, command: xc.Command, settings: xc.Settings, places: placesOf(cfg.HomeGrid(), name), log: log,
			kick: kick, t: t, warned: map[string]bool{}, changed: make(chan struct{}, 1)}
		regMu.Lock()
		current[name] = x
		known := families[name]
		families[name] = true
		regMu.Unlock()
		if !known {
			if err := register(func() { wire.RegisterTiles(name, tileFunc(name)) }); err != nil {
				log("extension %s: its tiles: %v", name, err)
			}
		}
		h.exts = append(h.exts, x)
	}
	return h
}

// register runs a registration, turning the panic of a name already taken into an error.
func register(f func()) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	f()
	return nil
}

// placesOf is how many places the grid gives each of the extension's tiles.
func placesOf(grid [][]string, name string) []Places {
	count := map[string]int{}
	var order []string
	for _, row := range grid {
		for _, cell := range row {
			if tile, ok := strings.CutPrefix(cell, name+":"); ok && tile != "" {
				if count[tile] == 0 {
					order = append(order, tile)
				}
				count[tile]++
			}
		}
	}
	out := make([]Places, 0, len(order))
	for _, t := range order {
		out = append(out, Places{Tile: t, Places: count[t]})
	}
	return out
}

// ext is one extension, across its restarts.
type ext struct {
	name     string
	command  []string
	settings json.RawMessage
	places   []Places
	log      func(string, ...any)
	kick     func()
	t        timing

	mu        sync.Mutex
	status    status
	why       string // why it stopped
	man       Manifest
	c         *conn // nil while it is not running
	tiles     map[string][]wire.Key
	pages     map[PageRef]PageSet
	order     []PageRef // the pages in the order they came, to drop the oldest
	suspended PageRef
	open      PageRef    // the page on show, as page/open said; zero when none
	drawn     time.Time  // when that page was last drawn
	view      wire.State // the state as it subscribed to it, from the latest frame
	viewSet   bool
	sent      *wire.State     // the state last sent; nil before the first
	stale     map[string]bool // kinds whose effect changed since deckd registered them
	bad       int
	warned    map[string]bool
	silent    bool            // past maxWarned problems: the log has said so once, and says no more until a restart
	checked   map[vetted]bool // keys already checked for what would not draw: checking one draws it
	changed   chan struct{}   // a file its command names changed (watchFiles); one waiting is enough
}

// vetted is what decides whether a key draws whole: its face and its actions' kinds and links, as JSON.
type vetted string

func actionKey(a *wire.Action) string {
	if a == nil {
		return ""
	}
	return a.Kind + " " + a.Link
}

// supervise runs the extension, and again after it stops, until ctx ends or it stops too often.
func (x *ext) supervise(ctx context.Context) {
	files := commandFiles(x.command)
	go x.watchFiles(ctx, files)
	backoff := x.t.backoff
	var stops []time.Time
	for {
		x.set(starting, "")
		began := time.Now()
		err := x.once(ctx)
		if ctx.Err() != nil {
			x.set(stopped, "deckd stopped")
			return
		}
		if errors.Is(err, errChanged) { // you saved your file: not a stop, and no wait
			x.log("extension %s: %s; starting it again", x.name, errChanged)
			backoff = x.t.backoff
			continue
		}
		why := "it exited"
		if err != nil {
			why = err.Error()
		}
		now := time.Now()
		stops = append(slices.DeleteFunc(stops, func(t time.Time) bool { return now.Sub(t) > crashWindow }), now)
		if len(stops) >= crashes {
			x.set(gaveUp, why)
			if len(files) == 0 { // nothing of its own to watch: only a restart of deckd brings it back
				x.log("extension %s stopped %d times in %s, the last because %s: deckd starts it again when deckd starts again",
					x.name, crashes, crashWindow, why)
				return
			}
			x.log("extension %s stopped %d times in %s, the last because %s: deckd starts it again when deckd starts "+
				"again, or when a file its command names changes", x.name, crashes, crashWindow, why)
			select {
			case <-ctx.Done():
				return
			case <-x.changed: // the fix may be in
				x.log("extension %s: %s; starting it again", x.name, errChanged)
				stops, backoff = nil, x.t.backoff
				continue
			}
		}
		x.set(stopped, why)
		x.log("extension %s stopped: %s; starting it again in %s", x.name, why, backoff)
		if now.Sub(began) > time.Minute {
			backoff = x.t.backoff
		}
		select {
		case <-ctx.Done():
			return
		case <-x.changed: // the fix may be in: try it now
			backoff = x.t.backoff
			continue
		case <-time.After(backoff):
		}
		backoff = min(2*backoff, x.t.maxBackoff)
	}
}

func (x *ext) set(s status, why string) {
	x.mu.Lock()
	x.status, x.why = s, why
	if s != running {
		x.c = nil
	}
	x.mu.Unlock()
	x.kick()
}

// session is one run of the extension's program.
type session struct {
	cmd    *exec.Cmd
	c      *conn
	read   chan error    // what ended the reader
	exited chan error    // what cmd.Wait said
	errLog chan struct{} // closed when its standard error ends
	out    *os.File      // our end of its standard output, closed to stop the reader
	waited atomic.Bool   // cmd.Wait has returned: its process id may belong to another process now
}

// launch starts the program with its own pipes: Wait never closes them under the reader, and a child it started
// that keeps them open cannot hide that it exited.
func (x *ext) launch() (*session, error) {
	inR, inW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		closeAll(inR, inW)
		return nil, err
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		closeAll(inR, inW, outR, outW)
		return nil, err
	}
	argv := config.ExpandArgs(x.command)
	if !strings.Contains(argv[0], "/") {
		if _, err := exec.LookPath(argv[0]); err != nil { // not on deckd's PATH, which the Stream Deck app keeps short
			argv[0] = config.Program(argv[0])
		}
	}
	cmd := exec.Command(argv[0], argv[1:]...) // #nosec G204 -- the person's own command from their private settings file; no shell
	cmd.Dir = home()
	cmd.Env = append(os.Environ(), "DECKD_PROTOCOL="+strconv.Itoa(Protocol), "DECKD_EXTENSION_NAME="+x.name)
	if bin, err := os.Executable(); err == nil {
		cmd.Env = append(cmd.Env, "DECKD_BIN="+bin)
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = inR, outW, errW
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // its own process group, so what it starts stops with it
	if err := cmd.Start(); err != nil {
		closeAll(inR, inW, outR, outW, errR, errW)
		return nil, err
	}
	closeAll(inR, outW, errW) // the child has them now
	s := &session{cmd: cmd, c: newConn(), read: make(chan error, 1), exited: make(chan error, 1),
		errLog: make(chan struct{}), out: outR}
	go s.c.writeTo(inW)
	go func() {
		defer close(s.errLog)
		x.logStderr(errR)
		_ = errR.Close()
	}()
	go func() {
		err := x.read(bufio.NewReaderSize(outR, 64<<10), s.c)
		s.c.end()
		s.read <- err
	}()
	go func() {
		err := cmd.Wait()
		s.waited.Store(true)
		s.exited <- err
	}()
	return s, nil
}

func closeAll(fs ...*os.File) {
	for _, f := range fs {
		_ = f.Close()
	}
}

func home() string {
	if h, err := os.UserHomeDir(); err == nil {
		return h
	}
	return "/"
}

// kill stops the program and everything in its process group, while it has not been waited for.
func (s *session) kill() {
	if p := s.cmd.Process; p != nil && !s.waited.Load() {
		_ = syscall.Kill(-p.Pid, syscall.SIGKILL)
		_ = p.Kill()
	}
}

// finish waits for the program to exit (killing it if it does not within d), then for the reader and its standard
// error, and says how it exited.
func (s *session) finish(d time.Duration) error {
	var werr error
	select {
	case werr = <-s.exited:
	case <-time.After(d):
		s.kill()
		werr = <-s.exited
	}
	select {
	case <-s.read:
	case <-time.After(d):
		_ = s.out.Close() // a child holds its output open: stop reading
		<-s.read
	}
	_ = s.out.Close()
	select {
	case <-s.errLog:
	case <-time.After(d):
	}
	s.c.end()
	return werr
}

// initialize asks for the manifest and checks it.
func (x *ext) initialize(ctx context.Context, s *session) (Manifest, error) {
	ctx, cancel := context.WithTimeout(ctx, x.t.initialize)
	defer cancel()
	res, err := s.c.call(ctx, mInitialize, InitializeParams{Capabilities: []string{"pagePolicies", "pageLifecycle", "easelV1"}, Protocol: Protocol, Deckd: version.Self().String(), Name: x.name,
		Settings: x.settings, Tiles: x.places})
	if errors.Is(err, context.DeadlineExceeded) {
		err = fmt.Errorf("no answer to initialize in %s", x.t.initialize)
	}
	var m Manifest
	if err == nil {
		err = json.Unmarshal(res, &m)
	}
	if err == nil {
		err = m.check()
	}
	return m, err
}

// stop asks the extension to shut down, closes its input, and kills it if it has not exited after that.
func (x *ext) stop(s *session) {
	ctx, cancel := context.WithTimeout(context.Background(), x.t.shutdown)
	_, _ = s.c.call(ctx, mShutdown, nil)
	cancel()
	s.c.closeInput()
	_ = s.finish(x.t.shutdown)
}

// once runs the program until it stops or ctx ends.
func (x *ext) once(ctx context.Context) error {
	s, err := x.launch()
	if err != nil {
		return err
	}
	m, err := x.initialize(ctx, s)
	if err != nil {
		close(s.c.ready)
		s.kill()
		_ = s.finish(x.t.shutdown)
		return fmt.Errorf("initialize: %w", err)
	}
	s.c.notify(mInitialized, struct{}{})
	x.accept(s.c, m)
	close(s.c.ready)
	go x.keepUp(s.c)
	select {
	case err := <-s.read:
		s.read <- err // finish reads it again
		if errors.Is(err, errTooManyBad) {
			s.kill()
			_ = s.finish(x.t.shutdown)
			return err
		}
		werr := s.finish(x.t.shutdown)
		if werr != nil {
			return fmt.Errorf("it exited: %w", werr)
		}
		return errors.New("it exited")
	case err := <-s.exited:
		s.exited <- err // finish reads it again
		werr := s.finish(x.t.shutdown)
		if werr != nil {
			return fmt.Errorf("it exited: %w", werr)
		}
		return errors.New("it exited")
	case <-ctx.Done():
		x.stop(s)
		return nil
	case <-x.changed:
		x.stop(s)
		return errChanged
	}
}

// watchFiles says when a file the extension's command names changes (the script you are editing, or a program you
// built), once the file has been quiet for settle: supervise then starts it again. It watches each file's folder, as
// editors save by renaming a new file over the old one, and a linked file where it really lives.
func (x *ext) watchFiles(ctx context.Context, files map[string]bool) {
	if len(files) == 0 {
		return
	}
	w, err := fsnotify.NewWatcher()
	if err != nil {
		x.log("extension %s: its files are not watched: %v", x.name, err)
		return
	}
	defer w.Close()
	dirs := map[string]bool{}
	for f := range files {
		dirs[filepath.Dir(f)] = true
	}
	for d := range dirs {
		if err := w.Add(d); err != nil {
			x.log("extension %s: %s is not watched: %v", x.name, d, err)
		}
	}
	var settle <-chan time.Time
	var sent []time.Time // the changes said in the last minute
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-w.Events:
			if !ok {
				return
			}
			if files[filepath.Clean(ev.Name)] && ev.Op&(fsnotify.Write|fsnotify.Create|fsnotify.Rename) != 0 {
				settle = time.After(x.t.settle)
			}
		case _, ok := <-w.Errors:
			if !ok {
				return
			}
		case <-settle:
			settle = nil
			now := time.Now()
			sent = append(slices.DeleteFunc(sent, func(t time.Time) bool { return now.Sub(t) > time.Minute }), now)
			if len(sent) > maxChanges { // something keeps writing it: not you saving your work
				x.log("extension %s: its files changed %d times in a minute; deckd stops watching them until it starts again",
					x.name, len(sent))
				return
			}
			select {
			case x.changed <- struct{}{}:
			default: // one is waiting already
			}
		}
	}
}

// maxChanges is the most changes a minute watchFiles takes as you saving your work.
const maxChanges = 10

// systemDirs hold programs deckd never watches: the system's and a package manager's, which change with updates, not
// with your work, and whose folders are large (watching /usr/bin took about 930 file descriptors).
var systemDirs = []string{"/usr/", "/bin/", "/sbin/", "/opt/homebrew/", "/usr/local/", "/System/", "/Library/", "/Applications/"}

// codeExts are the files watchFiles takes as code by their name; a program you built is taken by its x bit.
var codeExts = map[string]bool{".py": true, ".mjs": true, ".js": true, ".cjs": true, ".ts": true, ".mts": true, ".rb": true,
	".sh": true, ".zsh": true, ".pl": true, ".lua": true, ".php": true, ".go": true}

// commandFiles are the files of yours a command names, as deckd runs it (~ is your home, and a relative path is from
// your home folder): a script, by its name (.py, .mjs and the rest), or a program you built, by its x bit. A data file
// it is handed (notes.json) is not one: an extension that writes it would start again each time. Neither is a program
// of the system's or a package manager's (/usr/bin/python3, /opt/homebrew/bin/node).
func commandFiles(command []string) map[string]bool {
	out := map[string]bool{}
	for _, a := range config.ExpandArgs(command) {
		if a == "" || strings.HasPrefix(a, "-") {
			continue
		}
		if !filepath.IsAbs(a) {
			a = filepath.Join(home(), a)
		}
		st, err := os.Stat(a)
		if err != nil || !st.Mode().IsRegular() || !(codeExts[strings.ToLower(filepath.Ext(a))] || st.Mode()&0o111 != 0) {
			continue
		}
		real, err := filepath.EvalSymlinks(a)
		if err != nil {
			real = a
		}
		if slices.ContainsFunc(systemDirs, func(d string) bool { return strings.HasPrefix(a, d) || strings.HasPrefix(real, d) }) {
			continue
		}
		out[filepath.Clean(a)], out[real] = true, true
	}
	return out
}

// accept takes a manifest: it registers the pages and actions deckd has not seen, and the extension's keys show from
// now on.
func (x *ext) accept(c *conn, m Manifest) {
	for _, p := range x.man.Pages {
		if !slices.Contains(m.Pages, p) {
			layout.SetPagePolicy(x.name+":"+p, layout.PagePolicy{})
			layout.SetStays(x.name+":"+p, false)
		}
	}
	for _, p := range m.Pages {
		full := x.name + ":" + p
		policy := layout.PagePolicy{YieldToCall: m.PagePolicies[p].OnCall == "yield"}
		if m.PageLifecycle {
			policy.Notify = x.leavePage
		}
		layout.SetPagePolicy(full, policy)
		layout.SetStays(full, false)
		regMu.Lock()
		known := pagesReg[full]
		pagesReg[full] = true
		regMu.Unlock()
		if !known {
			if err := register(func() { wire.RegisterPage(full, pageFunc(x.name, p)) }); err != nil {
				x.log("extension %s: page %s: %v", x.name, p, err)
			}
		}
	}
	stale := map[string]bool{}
	for _, a := range m.Actions {
		full := x.name + ":" + a.Kind
		regMu.Lock()
		was, known := kindsReg[full]
		if !known {
			kindsReg[full] = a.Effect
		}
		regMu.Unlock()
		switch {
		case !known:
			if err := register(func() { wire.RegisterAction(full, a.Effect, actionFunc(x.name, a.Kind)) }); err != nil {
				x.log("extension %s: action %s: %v", x.name, a.Kind, err)
			}
		case was != a.Effect:
			stale[a.Kind] = true
			x.log("extension %s: action %s changed its effect since deckd started: it is refused until deckd starts again",
				x.name, a.Kind)
		}
	}
	declareLayouts(x.name, m)
	if unknown := m.unknownSubscriptions(); len(unknown) > 0 {
		x.log("extension %s: subscribes to %s, which this deckd does not have: left out (deckd has %s)", x.name,
			strings.Join(unknown, ", "), strings.Join(wire.Subscriptions, ", "))
	}
	var more []string
	for _, t := range m.More {
		if !slices.Contains(m.Tiles, t) {
			x.log("extension %s: more names %q, which is not one of its tiles", x.name, t)
			continue
		}
		more = append(more, x.name+":"+t)
	}
	layout.SetMoreTiles(x.name, more)
	replaces := map[string]string{}
	for t, spot := range m.Replaces {
		if !slices.Contains(m.Tiles, t) {
			x.log("extension %s: replaces names %q, which is not one of its tiles", x.name, t)
			continue
		}
		replaces[x.name+":"+t] = spot
	}
	layout.SetReplaces(x.name, replaces)
	x.mu.Lock()
	x.man, x.c, x.status, x.why = m, c, running, ""
	x.tiles, x.pages, x.order = map[string][]wire.Key{}, map[PageRef]PageSet{}, nil
	x.open, x.suspended, x.sent, x.stale, x.bad = PageRef{}, PageRef{}, nil, stale, 0
	x.viewSet = false
	x.mu.Unlock()
	x.kick()
}

// keepUp sends the state when what the extension subscribed to changes, at most every t.state, and closes a page
// that is no longer drawn, until the connection ends.
func (x *ext) keepUp(c *conn) {
	tick := time.NewTicker(x.t.state)
	defer tick.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-tick.C:
		}
		x.mu.Lock()
		if x.c != c {
			x.mu.Unlock()
			return
		}
		var state *wire.State
		if x.viewSet && len(x.man.Subscribe) > 0 && (x.sent == nil || !reflect.DeepEqual(*x.sent, x.view)) {
			v := x.view
			state, x.sent = &v, &v
		}
		var gone *PageRef
		if !x.man.PageLifecycle && x.open != (PageRef{}) && time.Since(x.drawn) > x.t.pageGone {
			p := x.open
			gone, x.open = &p, PageRef{}
		}
		x.mu.Unlock()
		if state != nil {
			c.notify(mState, state)
		}
		if gone != nil {
			c.notify(mPageClose, gone)
		}
	}
}

// seeLocked keeps the state the extension subscribed to, from a frame.
func (x *ext) seeLocked(s wire.State) {
	if len(x.man.Subscribe) == 0 {
		return
	}
	v := wire.State{Page: s.Page, ID: s.ID}
	for _, name := range x.man.Subscribe {
		switch name {
		case "chats":
			v.Chats = s.Chats
		case "pullRequests":
			v.PullRequests = s.PullRequests
		case "commands":
			v.Commands = s.Commands
		case "usage":
			v.Usage = s.Usage
		case "aws":
			v.AWS = s.AWS
		case "call":
			v.Call = s.Call
		case "granola":
			v.Granola = s.Granola
		case "slack":
			v.Slack = s.Slack
		case "badges":
			v.Badges = s.Badges
		case "tabs":
			v.Tabs = s.Tabs
		case "meetings":
			v.Meetings = s.Meetings
		case "mac":
			v.Mac = s.Mac
		}
	}
	x.view, x.viewSet = v, true
}

func tileFunc(name string) func(tile string, s wire.State, n int) []wire.Key {
	return func(tile string, s wire.State, n int) []wire.Key {
		if x := lookup(name); x != nil {
			return x.tileKeys(tile, s, n)
		}
		return nil
	}
}

// tileKeys is what one of the extension's tiles shows: its keys, or why there are none.
func (x *ext) tileKeys(tile string, s wire.State, n int) []wire.Key {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.seeLocked(s)
	switch x.status {
	case running:
	case notStarted, starting:
		return []wire.Key{x.notice(tile, "STARTING", wire.Quiet)}
	default:
		return []wire.Key{x.notice(tile, "STOPPED", wire.Notice)}
	}
	if !slices.Contains(x.man.Tiles, tile) {
		return []wire.Key{x.notice(tile, "NO TILE", wire.Notice)}
	}
	keys, ok := x.tiles[tile]
	if !ok {
		return []wire.Key{x.notice(tile, "LOADING", wire.Quiet)}
	}
	return keys[:min(n, len(keys))]
}

// notice is a key that says what is going on with the extension, in one of its tile's places.
func (x *ext) notice(tile, word string, lane wire.Lane) wire.Key {
	return wire.Key{Face: wire.Face{Kind: wire.Label, Words: strings.ToUpper(x.name), State: word, Lane: lane},
		ID: x.name + ":" + tile + ":" + strings.ToLower(word)}
}

func pageFunc(name, page string) func(s wire.State) (string, string, []wire.Key) {
	return func(s wire.State) (string, string, []wire.Key) {
		if x := lookup(name); x != nil {
			return x.pageKeys(page, s)
		}
		return strings.ToUpper(name), "STOPPED", nil
	}
}

// pageKeys is what one of the extension's pages shows; the first time it shows for an id, the extension hears of it.
func (x *ext) pageKeys(page string, s wire.State) (title, state string, keys []wire.Key) {
	ref := PageRef{Page: page, ID: s.ID}
	x.mu.Lock()
	x.seeLocked(s)
	x.drawn = time.Now()
	title = strings.ToUpper(x.name)
	if x.status != running {
		word := "STOPPED"
		if x.status == starting || x.status == notStarted {
			word = "STARTING"
		}
		x.mu.Unlock()
		return title, word, nil
	}
	if !slices.Contains(x.man.Pages, page) {
		x.mu.Unlock()
		return title, "NO PAGE", nil
	}
	if x.open != ref && x.c != nil {
		if x.man.PageLifecycle && x.open != (PageRef{}) {
			x.c.notify(mPageClose, x.open)
		}
		if x.suspended == ref {
			x.c.notify(mPageResume, pageTransition{PageRef: ref, Reason: "call"})
		} else {
			if x.suspended != (PageRef{}) {
				x.c.notify(mPageClose, x.suspended)
			}
			x.c.notify(mPageOpen, ref)
		}
		x.open, x.suspended = ref, PageRef{}
	}
	ps, ok := x.pages[ref]
	x.mu.Unlock()
	if !ok {
		return title, "LOADING", nil
	}
	return ps.Title, ps.State, ps.Keys
}

func actionFunc(name, kind string) func(ctx context.Context, env wire.Env, a wire.Action) wire.Outcome {
	return func(ctx context.Context, env wire.Env, a wire.Action) wire.Outcome {
		if x := lookup(name); x != nil {
			return x.run(ctx, kind, env.DryRun, a)
		}
		return wire.Outcome{Word: "STOPPED"}
	}
}

// run asks the extension to run one of its actions, which deckd's checks have let through.
func (x *ext) run(ctx context.Context, kind string, dry bool, a wire.Action) wire.Outcome {
	x.mu.Lock()
	c, stale, has := x.c, x.stale[kind], slices.Contains(kindsOf(x.man.Actions), kind)
	x.mu.Unlock()
	switch {
	case c == nil:
		return wire.Outcome{Word: "STOPPED"}
	case stale:
		return wire.Outcome{Word: "RESTART DECKD"}
	case !has:
		return wire.Outcome{Word: "UNKNOWN"}
	}
	ctx, cancel := context.WithTimeout(ctx, x.t.action)
	defer cancel()
	res, err := c.call(ctx, mActionRun, ActionRun{Kind: kind, ID: a.ID, Text: a.Text, Label: a.Label, DryRun: dry})
	if errors.Is(err, context.DeadlineExceeded) {
		x.log("extension %s: no answer to action %s in %s", x.name, kind, x.t.action)
		return wire.Outcome{Word: "NO ANSWER"}
	}
	if err != nil {
		x.log("extension %s: action %s: %v", x.name, kind, err)
		return wire.Outcome{Word: "FAILED"}
	}
	var o wire.Outcome
	if err := json.Unmarshal(res, &o); err != nil {
		x.log("extension %s: action %s answered %v", x.name, kind, err)
		return wire.Outcome{Word: "FAILED"}
	}
	return tidy(o)
}

// tidy keeps an outcome to what a key can show: a word of at most 24 characters, and at most 4 lines of at most 40.
func tidy(o wire.Outcome) wire.Outcome {
	if utf8.RuneCountInString(o.Word) > 24 {
		o.Word = map[bool]string{true: "DONE", false: "FAILED"}[o.OK]
	}
	var lines []string
	for _, l := range o.Lines {
		if len(lines) < 4 && utf8.RuneCountInString(l) <= 40 {
			lines = append(lines, l)
		}
	}
	o.Lines = lines
	return o
}

// read reads what the extension prints until it closes its output, handing answers to their requests and taking
// notifications once deckd has the manifest. A notification before its answer to initialize is dropped: waiting for
// the manifest there would wait for the answer behind it.
func (x *ext) read(r *bufio.Reader, c *conn) error {
	answered := false
	for {
		line, long, err := readLine(r, maxLine)
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, os.ErrClosed) {
				return nil
			}
			return err
		}
		if long {
			if x.badLine("a line over 1 MiB") {
				return errTooManyBad
			}
			continue
		}
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var m message
		if err := json.Unmarshal(line, &m); err != nil || m.JSONRPC != "2.0" {
			if x.badLine("a line that is not JSON-RPC 2.0") {
				return errTooManyBad
			}
			continue
		}
		var problem string
		switch {
		case m.Method == "" && len(m.ID) > 0:
			if !c.answer(m.ID, m.Result, m.Error) {
				problem = "an answer to nothing deckd asked"
			}
			answered = true
		case m.Method != "" && len(m.ID) > 0:
			c.refuse(m.ID, -32601, "deckd takes notifications only")
		case m.Method != "" && !answered:
			problem = "a notification before its answer to initialize"
		case m.Method != "":
			select {
			case <-c.ready:
			case <-c.done:
				return nil
			}
			if err := x.handle(c, m.Method, m.Params); err != nil {
				problem = err.Error()
			}
		default:
			problem = "a message with no method and no id"
		}
		if problem != "" && x.badLine(problem) {
			return errTooManyBad
		}
	}
}

// badLine counts a line deckd could not use, logs the first of each problem, and says when there have been too many.
func (x *ext) badLine(why string) bool {
	x.mu.Lock()
	x.bad++
	n := x.bad
	x.mu.Unlock()
	x.warnOnce(why, "extension %s sent %s", x.name, why)
	return n >= maxBad
}

func (x *ext) warnOnce(key, format string, args ...any) {
	x.mu.Lock()
	first, say := x.noteLocked(key)
	x.mu.Unlock()
	switch {
	case first:
		x.log(format, args...)
	case say != "":
		x.log("%s", say)
	}
}

// noteLocked records a problem's key, so each is logged once: first says this is its first time. Past maxWarned keys
// nothing more is recorded or logged, and say is the one line that says so: before, every new problem past the cap was
// logged, with no end (review of PR 62: a key whose problem carried its value logged a line for each value). Called
// with x.mu held.
func (x *ext) noteLocked(key string) (first bool, say string) {
	if x.warned[key] || x.silent {
		return false, ""
	}
	if len(x.warned) >= maxWarned {
		x.silent = true
		return false, fmt.Sprintf("extension %s: over %d problems; no more are logged until it starts again", x.name, maxWarned)
	}
	x.warned[key] = true
	return true, ""
}

// handle takes a notification.
func (x *ext) handle(c *conn, method string, params json.RawMessage) error {
	switch method {
	case mTilesSet:
		var p TilesSet
		if err := json.Unmarshal(params, &p); err != nil {
			return fmt.Errorf("tiles/set it could not read: %v", err)
		}
		x.mu.Lock()
		if x.c != c || !slices.Contains(x.man.Tiles, p.Tile) {
			x.mu.Unlock()
			return fmt.Errorf("tiles/set for a tile it does not have: %q", p.Tile)
		}
		keys := x.vetLocked(p.Keys)
		x.tiles[p.Tile] = keys
		x.mu.Unlock()
	case mPageSet:
		var p PageSet
		if err := json.Unmarshal(params, &p); err != nil {
			return fmt.Errorf("page/set it could not read: %v", err)
		}
		x.mu.Lock()
		if x.c != c || !slices.Contains(x.man.Pages, p.Page) {
			x.mu.Unlock()
			return fmt.Errorf("page/set for a page it does not have: %q", p.Page)
		}
		p.Keys = x.vetLocked(p.Keys)
		ref := PageRef{Page: p.Page, ID: p.ID}
		if _, ok := x.pages[ref]; !ok {
			x.order = append(x.order, ref)
		}
		x.pages[ref] = p
		layout.SetStays(x.name+":"+p.Page, p.Stay)
		for len(x.order) > maxPages {
			old := x.order[0]
			x.order = x.order[1:]
			if old != x.open {
				delete(x.pages, old)
			} else {
				x.order = append(x.order, old)
			}
		}
		x.mu.Unlock()
	default:
		return fmt.Errorf("a notification deckd does not take: %q", method)
	}
	x.kick()
	return nil
}

// vetLocked makes an extension's keys safe to show: at most maxKeys, and each action one of its own or deckd's open,
// copy, page and chat, named as deckd registered them. A key that would not draw whole is logged once and shown anyway;
// each different key is checked once, since checking draws it.
func (x *ext) vetLocked(keys []wire.Key) []wire.Key {
	keys = keys[:min(len(keys), maxKeys)]
	out := make([]wire.Key, len(keys))
	for i, k := range keys {
		k.Tap = x.vetAction(k.Tap, "tap", k.ID)
		k.Hold = x.vetAction(k.Hold, "hold", k.ID)
		k.DoubleTap = x.vetAction(k.DoubleTap, "double tap", k.ID)
		if x.checked == nil || len(x.checked) >= maxChecked {
			x.checked = map[vetted]bool{}
		}
		if v := vettedOf(k); !x.checked[v] {
			x.checked[v] = true
			for _, p := range wire.Problems(k) {
				// once a key and field: a problem's words carry its value, which may change each draw
				field, _, _ := strings.Cut(p, ":")
				x.warnLocked(k.ID+"\x00"+field, "extension %s: key %q: %s", x.name, k.ID, p)
			}
		}
		out[i] = k
	}
	return out
}

func (x *ext) vetAction(a *wire.Action, what, id string) *wire.Action {
	if a == nil {
		return nil
	}
	b := *a
	switch b.Kind {
	case "open", "copy", "chat":
	case "page":
		if slices.Contains(x.man.Pages, b.Page) {
			b.Page = x.name + ":" + b.Page
		}
	default:
		if !slices.Contains(kindsOf(x.man.Actions), b.Kind) {
			x.warnLocked(id+"\x00"+what, "extension %s: key %q: its %s names action %q, which is not one of its own: dropped",
				x.name, id, what, b.Kind)
			return nil
		}
		b.Kind = x.name + ":" + b.Kind
	}
	return &b
}

// warnLocked is warnOnce for a caller that holds x.mu.
func (x *ext) warnLocked(key, format string, args ...any) {
	first, say := x.noteLocked(key)
	switch { // the log may take a lock of its own: never under x.mu
	case first:
		go x.log(format, args...)
	case say != "":
		go x.log("%s", say)
	}
}

// logStderr writes what the extension prints on its standard error to deckd's log, a line at most 1 KiB, at most 20
// lines a minute, and reads the rest so it never blocks on a full pipe.
func (x *ext) logStderr(r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 4096), 64<<10)
	var since time.Time
	n, dropped := 0, 0
	for sc.Scan() {
		now := time.Now()
		if now.Sub(since) > time.Minute {
			if dropped > 0 {
				x.log("extension %s: %d more lines on its standard error", x.name, dropped)
			}
			since, n, dropped = now, 0, 0
		}
		if n >= logLines {
			dropped++
			continue
		}
		n++
		x.log("extension %s: %s", x.name, printable(sc.Text()))
	}
	if dropped > 0 {
		x.log("extension %s: %d more lines on its standard error", x.name, dropped)
	}
	_, _ = io.Copy(io.Discard, r)
}

// printable keeps a line to logBytes of printable text.
func printable(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return '?'
	}, s)
	if len(s) > logBytes {
		s = s[:logBytes] + "..."
	}
	return s
}

// Report is what deckd doctor says of one extension.
type Report struct {
	UnversionedSDK bool
	Name           string
	Manifest       Manifest
	Err            error
	Missing        []string // tiles the grid or the settings' place names that it does not have
}

// Check starts each extension in cfg, reads its manifest and stops it: what deckd doctor shows.
func Check(ctx context.Context, cfg *config.Config) []Report {
	h := newHost(cfg, nil, nil, defaults)
	out := make([]Report, 0, len(h.exts))
	for _, x := range h.exts {
		r := Report{Name: x.name}
		r.Manifest, r.Err = x.probe(ctx)
		if r.Err == nil {
			if r.Manifest.SDKVersion == "" {
				for _, arg := range config.ExpandArgs(x.command) {
					switch filepath.Ext(arg) {
					case ".py", ".js", ".ts", ".mjs", ".mts":
						r.UnversionedSDK = true
					}
				}
			}
			declareLayouts(x.name, r.Manifest)
			for _, p := range x.places {
				if !slices.Contains(r.Manifest.Tiles, p.Tile) {
					r.Missing = append(r.Missing, p.Tile)
				}
			}
			// The settings' place names its tiles too: a misspelt one would show NO TILE where it stands.
			for _, t := range slices.Sorted(maps.Keys(cfg.Place)) {
				if tile, ok := strings.CutPrefix(t, x.name+":"); ok && !slices.Contains(r.Manifest.Tiles, tile) &&
					!slices.Contains(r.Missing, tile) {
					r.Missing = append(r.Missing, tile)
				}
			}
		}
		out = append(out, r)
	}
	return out
}

// declareLayouts gives the layout the screens an extension's code lays out: its home, and its pages by view.
func declareLayouts(name string, m Manifest) {
	pages := map[string][][]string{}
	for screen, rows := range m.Layouts {
		if screen != "home" {
			pages[screen] = rows
		}
	}
	layout.SetExtensionLayouts(name, m.Layouts["home"], pages)
}

// probe starts the program, asks for its manifest and stops it.
func (x *ext) probe(ctx context.Context) (Manifest, error) {
	s, err := x.launch()
	if err != nil {
		return Manifest{}, err
	}
	m, err := x.initialize(ctx, s)
	close(s.c.ready)
	x.stop(s)
	return m, err
}

func vettedOf(k wire.Key) vetted {
	b, _ := json.Marshal(struct {
		Face                 wire.Face
		Tap, Hold, DoubleTap string
	}{k.Face, actionKey(k.Tap), actionKey(k.Hold), actionKey(k.DoubleTap)})
	return vetted(b)
}

type pageTransition struct {
	PageRef
	Reason string `json:"reason"`
}

// Only enqueue a notification on the render path. The script's event loop
// can be busy or absent without holding up the physical transition.
func (x *ext) leavePage(e layout.PageEvent) {
	if e.Kind != "suspend" && e.Kind != "hide" {
		return
	}
	ref := PageRef{Page: strings.TrimPrefix(e.Page, x.name+":"), ID: e.ID}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.c == nil || !x.man.PageLifecycle || x.open != ref {
		return
	}
	if e.Kind == "suspend" {
		x.suspended = ref
		x.c.notify(mPageSuspend, pageTransition{PageRef: ref, Reason: e.Reason})
	} else {
		x.c.notify(mPageClose, ref)
	}
	x.open = PageRef{}
}
