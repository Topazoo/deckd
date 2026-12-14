package device

import (
	"slices"
	"strings"
	"time"

	"github.com/topazoo/deckd/internal/easel"
	"github.com/topazoo/deckd/internal/easelmetrics"
	"github.com/topazoo/deckd/internal/layout"
)

func boardView(v layout.View) string {
	if v.Name != "consoleeasel" && v.Name != "consoleeaseldetail" && v.Name != "consoleeaselinfo" {
		return ""
	}
	id, _, _ := strings.Cut(v.ID, "/")
	return id
}
func (r *Runtime) easelMode() string {
	if mode := r.cfg.Memory.EaselMode; mode != "" {
		return mode
	}
	return "auto"
}

// Check a complete bank of visible keys on one connected device. A preview
// creates its own key contexts but never registers a physical device.
func (r *Runtime) deckStateLocked(now time.Time) easel.Response {
	status := easel.Response{OK: true, Mode: r.easelMode(), Columns: layout.Cols, Rows: layout.Rows}
	shown := false
	for id, d := range r.devices {
		if !d.fits {
			continue
		}
		status.Connected = true
		if r.gone[id] {
			continue
		}
		n := 0
		for _, owner := range r.ctxDev {
			if owner == id {
				n++
			}
		}
		if n == layout.N {
			shown = true
			break
		}
	}
	switch {
	case !status.Connected:
		status.Reason = "no connected 5x3 deck"
	case !shown:
		status.Reason = "deckd profile not visible"
	case !r.cfg.Cfg.EaselEnabled():
		status.Reason = "Easel disabled in settings"
	case r.locked || r.away || r.awayNow(now):
		status.Reason = "display asleep or locked"
	case status.Mode == "off":
		status.Reason = "Easel is off"
	default:
		status.Ready = true
	}
	if !status.Ready {
		status.Disposition = "unavailable"
	}
	return status
}
func (r *Runtime) meetingHasPriority() bool {
	// Protect both the controls currently under the user's fingers and a
	// newly reported call that hasn't reached its first frame yet.
	return r.callActive || r.cfg.Apps != nil && layout.InCall(layout.Input{Apps: r.cfg.Apps()})
}

// Easel is the plugin's only assistant entry point. It cannot dispatch
// actions. Source and slug scope a board, including readback of drill-downs.
func (r *Runtime) Easel(q easel.Request) easel.Response {
	now := r.cfg.Now()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.boards.Prune(now)
	s := r.deckStateLocked(now)
	// Call state may change between two frames. A status read, a duplicate
	// publication and a patch should all report the same library-only state.
	call := s.Ready && r.meetingHasPriority()
	if call {
		s.Reason = easel.MeetingPriority
		s.Disposition = "library_only"
	}
	fail := func(msg string) easel.Response { s.OK = false; s.Error = msg; return s }
	if !easel.SourceOK(q.Source) {
		return fail("unknown source")
	}
	active := boardView(r.view)
	id := q.ID
	if q.Op == "draw" && q.Board != nil {
		id = q.Board.ID
	}
	if (id != "" || q.Op != "status") && !easel.ValidID(id) {
		return fail("supply a stable board id")
	}
	key := q.Source + ":" + id
	s.ID = id
	switch q.Op {
	case "status":
	case "clear":
		if !r.boards.Remove(key) {
			return fail("board not found")
		}
		if r.homeEasel == key {
			r.homeEasel = ""
		}
		r.retainMetrics()
		if active == key && !call {
			r.easelHome(now)
		}
		r.Kick()
		return s
	case "draw", "patch":
		if !s.Ready {
			return fail(s.Reason)
		}
		if q.Op == "patch" {
			entry, ok := r.boards.Find(key)
			if !ok || q.Patch == nil {
				return fail("unknown board or missing edits")
			}
			board, err := easel.Apply(entry, *q.Patch)
			if err != nil {
				return fail(err.Error())
			}
			q.Board = &board
		}
		if q.Board == nil {
			return fail("missing board")
		}
		valid, err := easel.Validate(*q.Board)
		if err != nil {
			return fail(err.Error())
		}
		invalid := false
		valid.Metrics(func(_ string, m easel.Metric) {
			if easelmetrics.Validate(m) != nil {
				invalid = true
			}
		})
		if invalid {
			return fail("invalid CloudWatch metric")
		}
		item, changed, err := r.boards.Put(q.Source, *q.Board, now, active)
		if err != nil {
			return fail(err.Error())
		}
		if changed {
			r.retainMetrics()
			if r.homeEasel == key {
				r.homeEasel = ""
			}
			switch {
			case call:
				// A drawing made during a call must never replay on hangup.
				r.homeEasel = ""
			case active == key:
				// Keep the chosen branch while its data updates.
				r.view.Entered = now
			case s.Mode != "auto":
				s.Reason = "manual mode"
			case item.Hidden:
				s.Reason = "board dismissed"
			case item.Purpose == "":
				s.Reason = easel.ManualReason(item.Board)
			default:
				r.homeEasel = key
				r.openHomeEasel(now)
			}
			r.Kick()
		}
	default:
		return fail("unknown operation")
	}
	if item, ok := r.boards.Find(key); ok && id != "" {
		s.Revision = item.Revision
		s.Visible = s.Ready && !call && boardView(r.view) == key
		s.Queued = !s.Visible
		switch {
		case !s.Ready:
			s.Disposition = "unavailable"
		case s.Visible:
			s.Disposition = "visible"
		case item.Hidden:
			s.Disposition = "dismissed"
		case !call && r.homeEasel == key:
			s.Disposition = "waiting_for_home"
		default:
			s.Disposition = "library_only"
		}
		path := ""
		if s.Visible {
			path = r.view.ID
		}
		s.Cursor = r.boards.Observe(key, path)
		// Give the caller actionable layout feedback without sending any
		// measurements, other chat titles or board text back over the socket.
		if q.Op == "draw" || q.Op == "patch" {
			panel, _ := easel.Resolve(item.Board, path)
			_, s.Scene, s.Advice = layout.PrepareEasel(panel, r.easelSnapshot(), now)
		}
		if s.Visible {
			_, path, exists := strings.Cut(r.view.ID, "/")
			if exists {
				s.Selection = strings.Split(path, "/")
			}
		} else if s.Reason == "" {
			if item.Hidden {
				s.Reason = "board dismissed"
			} else if r.homeEasel == key {
				s.Reason = "waiting for Home"
			} else {
				s.Reason = "available in Tools > Easel"
			}
		}
	}
	return s
}
func (r *Runtime) easelHome(now time.Time) {
	r.view, r.stack = layout.View{Name: "home", Entered: now}, nil
	r.timedHome = now
}

const easelIdle = 2 * time.Minute

// A draw can arrive between a key going down and its action changing the
// view. Hold just the latest request until the first safe Home frame. Never
// replay the rest of the library. Called with the runtime lock held.
func (r *Runtime) openHomeEasel(now time.Time) {
	key := r.homeEasel
	if key == "" {
		return
	}
	item, ok := r.boards.Find(key)
	if !ok || item.Hidden || item.Purpose == "" || now.Sub(item.At) >= easelIdle ||
		boardView(r.view) == key || r.easelMode() != "auto" || !r.deckStateLocked(now).Ready {
		r.homeEasel = ""
		return
	}
	if r.view.Name != "home" || r.anyPress() || len(r.taps) != 0 || r.releasing > 0 {
		return
	}
	r.homeEasel = ""
	r.stack = []layout.View{r.view}
	r.view = layout.View{Name: "consoleeasel", ID: key, Entered: now}
	// The guard applies to the Home keys after a timeout. No Home key is
	// visible when a pending board takes the first frame.
	r.timedHome = time.Time{}
}

// Called once before layout with the runtime lock held.
func (r *Runtime) easelFrame(now time.Time) {
	r.boards.Prune(now)
	r.retainMetrics()
	if r.quiet || r.away || r.locked {
		r.homeEasel = ""
	}
	// First resolve the open board, including idle returns. This allows a
	// subsequent drawing to take over without flashing the launcher.
	r.settleEasel(now)
	r.openHomeEasel(now)
	id := boardView(r.view)
	for _, board := range r.boards.Snapshot("").Items {
		path := ""
		if id == board.ID {
			path = r.view.ID
		}
		r.boards.Observe(board.ID, path)
	}
}

func (r *Runtime) settleEasel(now time.Time) {
	id := boardView(r.view)
	if id == "" {
		return
	}
	if strings.HasPrefix(id, "Example:") {
		if r.locked || r.quiet {
			r.easelHome(now)
		}
		return
	}
	item, ok := r.boards.Find(id)
	if !ok || r.locked || r.quiet {
		r.easelHome(now)
		return
	}
	if r.boards.Pinned != id && now.Sub(r.view.Entered) > easelIdle && now.Sub(r.lastPress) > easelIdle && !r.anyPress() {
		r.easelHome(now)
		return
	}
	b, node := easel.Resolve(item.Board, r.view.ID)
	path := b.ID
	if node != nil {
		path += "/" + node.ID
	}
	if path != r.view.ID && !r.anyPress() {
		// Drop breadcrumbs for a branch that disappeared during a revision.
		r.view = layout.View{Name: "consoleeasel", ID: id, Entered: now}
		r.stack = []layout.View{{Name: "home", Entered: now}}
	}
}
func (r *Runtime) easelAction(a *layout.Action, now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.meetingHasPriority() {
		return
	}
	switch a.Kind {
	case "easelMetric":
		if r.cfg.Metrics == nil || r.view.Name != "consoleeaseldetail" {
			return
		}
		entry, ok := r.boards.Find(boardView(r.view))
		if !ok {
			return
		}
		_, n := easel.Resolve(entry.Board, r.view.ID)
		if n == nil || n.Metric == nil || easel.MetricKey(r.view.ID, *n.Metric) != a.ID {
			return
		}
		if a.Text == "stop" {
			r.cfg.Metrics.Stop(a.ID)
			break
		}
		if a.Text != "start" || !r.deckStateLocked(now).Ready || !slices.Contains(r.cfg.Cfg.AWSRoleProfiles(), n.Metric.Profile) {
			return
		}
		r.cfg.Metrics.Start(a.ID, *n.Metric)
	case "easelMode":
		if r.view.Name != "consoleeasels" {
			return
		}
		switch a.ID {
		case "auto", "manual", "off":
			r.cfg.Memory.EaselMode = a.ID
			if a.ID != "auto" {
				r.homeEasel = ""
			}
		default:
			return
		}
		if a.ID == "off" {
			r.retainMetrics()
		}
	case "easelPin":
		if boardView(r.view) != a.ID {
			return
		}
		if _, ok := r.boards.Find(a.ID); !ok {
			return
		}
		if r.boards.Pinned == a.ID {
			r.boards.Pinned = ""
		} else {
			r.boards.Pinned = a.ID
		}
	case "easelClear":
		if r.view.Name == "consoleeasels" {
			r.boards.Reset()
			r.homeEasel = ""
			r.retainMetrics()
		}
	}
	r.Kick()
}

func (r *Runtime) retainMetrics() {
	m := r.cfg.Metrics
	if m == nil {
		return
	}
	if r.locked || r.quiet || r.easelMode() == "off" {
		m.Retain(nil)
		return
	}
	if len(m.Snapshot()) == 0 {
		return
	}
	allowed := map[string]bool{}
	for _, e := range r.boards.Snapshot("").Items {
		e.Board.Metrics(func(key string, _ easel.Metric) { allowed[key] = true })
	}
	m.Retain(allowed)
}

func (r *Runtime) easelSnapshot() easel.Snapshot {
	s := r.boards.Snapshot(r.easelMode())
	s.CanPoll = r.cfg.Metrics != nil
	if s.CanPoll {
		s.Readings = r.cfg.Metrics.Snapshot()
	}
	return s
}
