package live

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/topazoo/deckd/internal/engine/github"
	"github.com/topazoo/deckd/internal/engine/model"
	"github.com/topazoo/deckd/internal/intake/tail"
)

// backfillBytes is how much of a transcript is read when a session is first seen: enough for the turn state, the
// last reply and the recent links of a long session (the JavaScript engine read the same 2 MB). When that holds no
// prompt, the deck reads further back, four times as much each time up to backfillMax: 94 of 1,720 turns in a week
// were longer than 2 MB, and 44 of them, started by a peer, a /loop or a task report, read as yours (audit
// 2026-12-08). Past backfillMax the turn's origin is unknown, and it lights only when it asks.
const (
	backfillBytes = 2 << 20
	backfillMax   = 32 << 20
)

// Session is one live Claude Code session.
type Session struct {
	Reg       Registry
	Agent     *Agent // from claude agents: background jobs only have this
	Model     *model.Session
	Path      string // transcript; "" until it exists
	Tty       string
	FirstSeen time.Time
	ReadAt    time.Time // last transcript read
	ReadErr   string
	tl        *tail.Tailer
}

// ID is the session id.
func (s *Session) ID() string {
	if s.Reg.SessionID != "" {
		return s.Reg.SessionID
	}
	if s.Agent != nil {
		return s.Agent.SessionID
	}
	return ""
}

// Source is the freshness of one input.
type Source struct {
	At    time.Time
	OK    bool
	Error string
}

// Config wires the hub to the machine. Zero values mean the real machine.
type Config struct {
	Home     string               // user home; default os.UserHomeDir
	Now      func() time.Time     // default wallNow: the time without its monotonic reading, so ages count sleep
	Run      github.Runner        // runs gh, claude, lsappinfo, osascript; default github.Run
	NoPoll   bool                 // tests: no focus, agents, GitHub or process-table reads
	OnChange func()               // called (from the hub's goroutine) after state changes; must not block
	Log      func(string, ...any) // default: nothing

	// TurnDebounce is how long a finished turn must stay finished before its key lights in the turn lane, so a
	// session that carries on by itself within moments never lights. Zero means DefaultTurnDebounce; a negative
	// value lights at once. The decide lane (questions, permission prompts, offered commands) never waits.
	TurnDebounce time.Duration

	// SSOCheck asks AWS whether the sign-in still works (see actions.CheckSSO); nil: the deck trusts the token cache.
	SSOCheck func(ctx context.Context) (signedIn bool, err error)

	// Quiet says whether nobody can see the deck (the screen is locked, or no deckd key shows). The front app is then
	// read once a QuietEvery instead of every second, and offered gates' PRs with the rest, each minute. nil: never.
	Quiet func() bool
}

// QuietEvery is the most often the front app is read while nobody can see the deck (Config.Quiet).
const QuietEvery = time.Minute

func (h *Hub) quiet() bool { return h.cfg.Quiet != nil && h.cfg.Quiet() }

// SSOCheckEvery is the most often the hub asks AWS about the sign-in, and only while the cached token is ending.
const SSOCheckEvery = 10 * time.Minute

// DefaultTurnDebounce is the wait the deck uses (Config.TurnDebounce).
const DefaultTurnDebounce = 20 * time.Second

// Hub owns the deck's picture of the sessions. Run it in one goroutine; read it with Snapshot from any goroutine.
type Hub struct {
	cfg      Config
	sessDir  string
	projects string

	mu       sync.Mutex
	sessions map[string]*Session // by session id
	pidOf    map[string]int
	byPath   map[string]string // transcript path -> session id
	pending  map[string]bool   // sessions whose transcript does not exist yet
	prs      map[string]github.PR
	runs     map[string]github.WorkflowRun // the runs chats linked to, as GitHub last said
	sources  map[string]*Source
	desk     Desk
	usage    *Usage
	extra    extraRead // ~/.claude.json's extra usage field, as last read (extraUsage)
	focus    Focus
	gone     map[string]time.Time // recently ended sessions, so a late event does not bring one back
	closed   []ClosedSnap         // recent transcripts, newest first (closedLoop); live ones are left out at Snapshot

	w     *fsnotify.Watcher
	procs *ProcWatch
	kick  chan string // poller names to run now
	// earlier and merges carry the background reads of transcripts' earlier parts (earlier.go).
	earlier chan earlierJob
	merges  chan func(*Hub)
}

// New makes a hub; Run starts it.
func New(cfg Config) (*Hub, error) {
	if cfg.Home == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		cfg.Home = h
	}
	if cfg.Now == nil {
		cfg.Now = wallNow
	}
	if cfg.Run == nil {
		cfg.Run = github.Run
	}
	if cfg.Log == nil {
		cfg.Log = func(string, ...any) {}
	}
	if cfg.TurnDebounce == 0 {
		cfg.TurnDebounce = DefaultTurnDebounce
	}
	h := &Hub{cfg: cfg, sessDir: filepath.Join(cfg.Home, ".claude", "sessions"), projects: filepath.Join(cfg.Home, ".claude", "projects"),
		sessions: map[string]*Session{}, pidOf: map[string]int{}, byPath: map[string]string{}, pending: map[string]bool{},
		prs: map[string]github.PR{}, runs: map[string]github.WorkflowRun{}, sources: map[string]*Source{}, gone: map[string]time.Time{}, kick: make(chan string, 16),
		earlier: make(chan earlierJob, earlierQueue), merges: make(chan func(*Hub), 4)}
	for _, k := range sourceNames {
		h.sources[k] = &Source{}
	}
	return h, nil
}

func (h *Hub) changed() {
	if h.cfg.OnChange != nil {
		h.cfg.OnChange()
	}
}

func (h *Hub) mark(name string, ok bool, err error) {
	s := h.sources[name]
	if ok {
		s.At, s.OK, s.Error = h.cfg.Now(), true, ""
		return
	}
	s.OK = false
	if err != nil {
		s.Error = clip(err.Error(), 120)
	}
}

// Run watches until ctx ends.
func (h *Hub) Run(ctx context.Context) error {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	defer w.Close()
	h.w = w
	go h.readEarlier(ctx)
	procs, err := NewProcWatch()
	if err != nil {
		return err
	}
	defer procs.Close()
	h.procs = procs
	if err := w.Add(h.sessDir); err != nil {
		h.cfg.Log("watch %s: %v", h.sessDir, err)
	}
	h.watchDesk()
	h.mu.Lock()
	h.scanRegistry()
	h.mu.Unlock()
	h.changed()

	polls := h.startPollers(ctx)
	safety := time.NewTicker(5 * time.Second) // transcripts still missing; registry entries whose events were missed
	defer safety.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case ev, ok := <-w.Events:
			if !ok {
				return errors.New("watcher closed")
			}
			h.onFile(ev)
		case err := <-w.Errors:
			h.cfg.Log("watch: %v", err)
		case pid := <-procs.Exits:
			h.mu.Lock()
			n := h.dropPid(pid)
			h.mu.Unlock()
			if n {
				h.changed()
			}
		case r := <-polls:
			h.mu.Lock()
			r(h)
			h.mu.Unlock()
			h.changed()
		case m := <-h.merges:
			h.mu.Lock()
			m(h)
			h.mu.Unlock()
			h.changed()
		case <-safety.C:
			h.mu.Lock()
			moved := h.scanRegistry()
			h.mu.Unlock()
			if moved {
				h.changed()
			}
		}
	}
}

func (h *Hub) onFile(ev fsnotify.Event) {
	h.mu.Lock()
	moved := false
	switch {
	case filepath.Dir(ev.Name) == h.sessDir:
		if pid := RegistryPid(ev.Name); pid != 0 {
			moved = h.registryEvent(pid, ev.Name)
		}
	case h.byPath[ev.Name] != "":
		moved = h.transcriptEvent(h.byPath[ev.Name], ev)
	default:
		moved = h.deskEvent(ev)
	}
	h.mu.Unlock()
	if moved {
		h.changed()
	}
}

// scanRegistry reads every registry entry: at the start, and as a safety net for missed events. It reports whether
// anything changed.
func (h *Hub) scanRegistry() bool {
	ents, err := os.ReadDir(h.sessDir)
	if err != nil {
		h.mark("sessions", false, err)
		return false
	}
	moved := false
	seen := map[int]bool{}
	for _, e := range ents {
		pid := RegistryPid(e.Name())
		if pid == 0 {
			continue
		}
		seen[pid] = true
		if h.registryEvent(pid, filepath.Join(h.sessDir, e.Name())) {
			moved = true
		}
	}
	for id, pid := range h.pidOf {
		if !seen[pid] && h.sessions[id] != nil && h.sessions[id].Reg.Pid != 0 {
			h.drop(id)
			moved = true
		}
	}
	for id := range h.pending {
		if h.attach(h.sessions[id]) {
			moved = true
		}
	}
	h.mark("sessions", true, nil)
	return moved
}

// registryEvent reads one registry entry after a change.
func (h *Hub) registryEvent(pid int, path string) bool {
	r, err := ReadRegistry(path)
	if errors.Is(err, fs.ErrNotExist) {
		return h.dropPid(pid)
	}
	if err != nil {
		return false // half written; the next event or the safety scan reads it
	}
	if !Alive(pid) || headless(r) {
		return h.dropPid(pid)
	}
	if t, ok := h.gone[r.SessionID]; ok && h.cfg.Now().Sub(t) < time.Minute {
		return false
	}
	// A process that moved to another session (/clear, /resume) drops the one it left.
	for id, p := range h.pidOf {
		if p == pid && id != r.SessionID {
			h.drop(id)
		}
	}
	s := h.sessions[r.SessionID]
	if s == nil {
		s = &Session{Reg: r, Model: model.New(r.SessionID), FirstSeen: h.cfg.Now()}
		h.sessions[r.SessionID] = s
		h.pidOf[r.SessionID] = pid
		h.procs.Add(pid)
		h.attach(s)
		return true
	}
	moved := s.Reg != r
	s.Reg = r
	if s.Path == "" && h.attach(s) {
		moved = true
	}
	return moved
}

// attach finds a session's transcript, reads its recent past and starts watching it. It reports whether it found one.
func (h *Hub) attach(s *Session) bool {
	if s == nil || s.Path != "" {
		return false
	}
	p := FindTranscript(h.projects, s.Reg.Cwd, s.ID())
	if p == "" {
		h.pending[s.ID()] = true
		return false
	}
	delete(h.pending, s.ID())
	s.Path = p
	h.byPath[p] = s.ID()
	s.tl = tail.New(p, s.Model)
	if fi, err := os.Stat(p); err == nil {
		off := lineStart(p, fi.Size())
		s.tl.SetOffset(off)
		s.tl.SetFile(fi)
		n := int64(backfillBytes)
		for ; ; n *= 4 {
			s.Model.LastOrigin = model.Unknown // until a prompt is read
			if _, err := s.tl.Backfill(n); err != nil {
				s.ReadErr = clip(err.Error(), 80)
				break
			}
			if s.Model.LastOrigin != model.Unknown || n >= off || n >= backfillMax {
				break
			}
			s.Model.ResetPending() // read again from further back, to the turn's prompt
		}
		if n < off {
			h.readLater(s, off) // what the chat mentioned before that part (earlier.go)
		}
	}
	h.poll(s)
	if h.w != nil {
		if err := h.w.Add(p); err != nil {
			s.ReadErr = clip(err.Error(), 80)
		}
	}
	return true
}

// lineStart is the start of the line that is still being written at the end of a file, or size when the file ends
// with a newline: the offset a tailer can follow from without reading half a line.
func lineStart(path string, size int64) int64 {
	f, err := os.Open(path) // #nosec G304 -- a transcript path built from a checked session id
	if err != nil {
		return size
	}
	defer f.Close()
	const chunk = 64 << 10
	buf := make([]byte, chunk)
	for end := size; end > 0; {
		start := max(0, end-chunk)
		n, err := f.ReadAt(buf[:end-start], start)
		if err != nil && n == 0 {
			return size
		}
		for i := n - 1; i >= 0; i-- {
			if buf[i] == '\n' {
				return start + int64(i) + 1
			}
		}
		end = start
	}
	return 0
}

func (h *Hub) poll(s *Session) bool {
	if s.tl == nil {
		return false
	}
	moved := false
	for i := 0; i < 64; i++ { // a session that wrote a lot: read it all now, a chunk at a time
		n, err := s.tl.Poll()
		if err != nil {
			s.ReadErr = clip(err.Error(), 80)
			break
		}
		s.ReadErr = ""
		if n > 0 {
			moved = true
		}
		if !s.tl.Behind() {
			break
		}
	}
	s.ReadAt = h.cfg.Now()
	h.mark("transcripts", true, nil)
	return moved
}

func (h *Hub) transcriptEvent(id string, ev fsnotify.Event) bool {
	s := h.sessions[id]
	if s == nil {
		return false
	}
	if ev.Has(fsnotify.Remove) || ev.Has(fsnotify.Rename) {
		// Replaced: watch the file now at the path, if any, from its start.
		_ = h.w.Remove(s.Path)
		delete(h.byPath, s.Path)
		s.Path, s.tl = "", nil
		s.Model = model.New(id)
		return h.attach(s) || true
	}
	return h.poll(s)
}

func (h *Hub) dropPid(pid int) bool {
	moved := false
	for id, p := range h.pidOf {
		if p == pid {
			h.drop(id)
			moved = true
		}
	}
	return moved
}

func (h *Hub) drop(id string) {
	s := h.sessions[id]
	if s == nil {
		return
	}
	if s.Path != "" && h.w != nil {
		_ = h.w.Remove(s.Path)
		delete(h.byPath, s.Path)
	}
	delete(h.sessions, id)
	delete(h.pidOf, id)
	delete(h.pending, id)
	h.gone[id] = h.cfg.Now()
	for k, t := range h.gone {
		if h.cfg.Now().Sub(t) > time.Hour {
			delete(h.gone, k)
		}
	}
}

// Refresh asks the pollers named (focus, github, agents) to run now: a key press wants fresh facts.
func (h *Hub) Refresh(names ...string) {
	for _, n := range names {
		select {
		case h.kick <- n:
		default:
		}
	}
}

// ids returns the live session ids in first-seen order.
func (h *Hub) ids() []string {
	ids := make([]string, 0, len(h.sessions))
	for id := range h.sessions {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		a, b := h.sessions[ids[i]], h.sessions[ids[j]]
		if !a.FirstSeen.Equal(b.FirstSeen) {
			return a.FirstSeen.Before(b.FirstSeen)
		}
		return ids[i] < ids[j]
	})
	return ids
}

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// wallNow is the hub's clock: the time without Go's monotonic reading, so the age of anything the hub read counts the
// time the Mac slept. Go measures two times that both carry the reading on a clock that stops in sleep, so a GitHub
// read from before a night's sleep looked minutes old in the morning, and the keys that refuse on old data (CAN'T
// APPROVE, GITHUB 4M OLD) did not (reliability review 2026-12-11).
func wallNow() time.Time { return time.Now().Round(0) }
