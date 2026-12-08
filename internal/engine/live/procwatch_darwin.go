package live

import (
	"errors"
	"sync"
	"syscall"
)

// ProcWatch reports process exits as kqueue delivers them (EVFILT_PROC, NOTE_EXIT): a session that ends, even one
// killed without cleaning up its registry entry, leaves the deck at once.
type ProcWatch struct {
	kq    int
	mu    sync.Mutex
	pids  map[int]bool
	Exits chan int
}

// NewProcWatch starts the watcher.
func NewProcWatch() (*ProcWatch, error) {
	kq, err := syscall.Kqueue()
	if err != nil {
		return nil, err
	}
	p := &ProcWatch{kq: kq, pids: map[int]bool{}, Exits: make(chan int, 64)}
	go p.loop()
	return p, nil
}

// Add watches pid. A pid that is already gone is reported as exited.
func (p *ProcWatch) Add(pid int) {
	if pid <= 0 {
		return
	}
	p.mu.Lock()
	if p.pids[pid] {
		p.mu.Unlock()
		return
	}
	p.pids[pid] = true
	p.mu.Unlock()
	ev := syscall.Kevent_t{Ident: uint64(pid), Filter: syscall.EVFILT_PROC, Flags: syscall.EV_ADD | syscall.EV_ONESHOT, Fflags: syscall.NOTE_EXIT}
	if _, err := syscall.Kevent(p.kq, []syscall.Kevent_t{ev}, nil, nil); err != nil {
		if errors.Is(err, syscall.ESRCH) {
			p.exited(pid)
		}
	}
}

func (p *ProcWatch) exited(pid int) {
	p.mu.Lock()
	delete(p.pids, pid)
	p.mu.Unlock()
	select {
	case p.Exits <- pid:
	default: // the hub is far behind; it also drops sessions whose registry entry goes away
	}
}

func (p *ProcWatch) loop() {
	evs := make([]syscall.Kevent_t, 16)
	for {
		n, err := syscall.Kevent(p.kq, nil, evs, nil)
		if err != nil {
			if errors.Is(err, syscall.EINTR) {
				continue
			}
			return // closed
		}
		for _, ev := range evs[:n] {
			if ev.Filter == syscall.EVFILT_PROC && ev.Fflags&syscall.NOTE_EXIT != 0 {
				p.exited(int(ev.Ident)) // #nosec G115 -- Ident is a pid this watcher registered; pids fit in int
			}
		}
	}
}

// Close stops the watcher.
func (p *ProcWatch) Close() error { return syscall.Close(p.kq) }

// Alive reports whether a process exists.
func Alive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
