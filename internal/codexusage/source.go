// Package codexusage samples locally reported Codex account limits. It opens recent session rollouts and emits
// only timestamps and numeric window fields. It neither starts Codex nor stores session contents or file offsets.
package codexusage

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/topazoo/deckd/internal/codexusage/model"
	"golang.org/x/sys/unix"
)

const (
	folderBatch  = 128
	fileLimit    = 24
	readsPerPoll = 8
	tailBytes    = 256 << 10
	lineBytes    = 128 << 10
	headerBytes  = 96 << 10
	cadence      = 30 * time.Second
	origin       = "Local Codex session report"
)

type fileState struct {
	headerPending bool
	skipLine      bool
	mode          uint32
	generation    uint64
	replaced      bool
	day, name     string
	mtime         time.Time
	size, offset  int64
	inode         uint64
	digest        [32]byte
	scanned       time.Time
	provider      bool
	latest        model.Snapshot
}

type Source struct {
	generations map[string]uint64
	root        string
	now         func() time.Time
	// A single scanner owns the directory iterators, fingerprints and cursors.
	scan  sync.Mutex
	dirs  map[string]*os.File
	files map[string]*fileState
	mu    sync.RWMutex
	state model.Snapshot
}

func New(enabled *bool) *Source {
	root := os.Getenv("CODEX_HOME")
	if root == "" {
		if h, e := os.UserHomeDir(); e == nil {
			root = filepath.Join(h, ".codex")
		}
	}
	on := enabled == nil || *enabled
	status := "checking"
	if !on {
		status = "disabled"
	}
	return &Source{generations: map[string]uint64{}, root: root, now: time.Now, dirs: map[string]*os.File{}, files: map[string]*fileState{}, state: model.Snapshot{Enabled: on, Status: status, Origin: origin}}
}
func (s *Source) Add(ext map[string]any) map[string]any {
	if ext == nil {
		ext = map[string]any{}
	}
	s.mu.RLock()
	ext["codexUsage"] = s.state
	s.mu.RUnlock()
	return ext
}
func (s *Source) Run(ctx context.Context, kick func()) {
	defer s.Close()
	s.mu.RLock()
	enabled := s.state.Enabled
	s.mu.RUnlock()
	if !enabled {
		return
	}
	t := time.NewTicker(cadence)
	defer t.Stop()
	for ctx.Err() == nil {
		s.Poll(ctx)
		if kick != nil {
			kick()
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
func (s *Source) Close() {
	s.scan.Lock()
	defer s.scan.Unlock()
	for k, d := range s.dirs {
		_ = d.Close()
		delete(s.dirs, k)
	}
}

// The trusted root is the user's selected CODEX_HOME. Every descendant directory and file is opened without
// following links. O_NONBLOCK keeps a replaced regular file, such as a FIFO, from blocking the reader.
func (s *Source) openDay(day string) (*os.File, error) {
	if !filepath.IsAbs(s.root) {
		return nil, os.ErrInvalid
	}
	const flags = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC
	fd, err := unix.Open(s.root, flags, 0)
	if err != nil {
		return nil, err
	}
	for _, part := range strings.Split("sessions/"+day, "/") {
		next, e := unix.Openat(fd, part, flags, 0)
		_ = unix.Close(fd)
		if e != nil {
			return nil, e
		}
		fd = next
	}
	return os.NewFile(uintptr(fd), "Codex report directory"), nil
}

func (s *Source) list(day string) (complete bool, err error) {
	dir := s.dirs[day]
	if dir == nil {
		dir, err = s.openDay(day)
		s.generations[day]++
		if err != nil {
			return true, err
		}
	}
	entries, err := dir.ReadDir(folderBatch)
	complete = len(entries) < folderBatch || err != nil
	if complete {
		defer dir.Close()
		delete(s.dirs, day)
	} else {
		s.dirs[day] = dir
	}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, "rollout-") || !strings.HasSuffix(name, ".jsonl") || !e.Type().IsRegular() {
			continue
		}
		// Stat relative to the opened directory; os.File's friendly diagnostic name is deliberately not a path.
		var info unix.Stat_t
		if unix.Fstatat(int(dir.Fd()), name, &info, unix.AT_SYMLINK_NOFOLLOW) != nil || info.Mode&unix.S_IFMT != unix.S_IFREG || int(info.Uid) != os.Getuid() {
			continue
		}
		key := day + "/" + name
		if s.files[key] == nil {
			s.files[key] = &fileState{day: day, name: name}
		}
		c := s.files[key]
		c.generation = s.generations[day]
		if c.mode != uint32(info.Mode) {
			c.replaced = true
		}
		c.mode = uint32(info.Mode)
		if c.inode != uint64(info.Ino) || c.size != info.Size {
			c.replaced = true
		}
		c.mtime = time.Unix(info.Mtim.Sec, info.Mtim.Nsec)
	}
	if complete && (err == nil || errors.Is(err, io.EOF)) {
		for key, c := range s.files {
			if c.day == day && c.generation != s.generations[day] {
				delete(s.files, key)
			}
		}
	}
	if errors.Is(err, io.EOF) {
		err = nil
	}
	return
}

func (s *Source) Poll(ctx context.Context) {
	s.scan.Lock()
	defer s.scan.Unlock()
	s.mu.RLock()
	on := s.state.Enabled
	s.mu.RUnlock()
	if !on || ctx.Err() != nil {
		return
	}
	now := s.now()
	days := map[string]bool{}
	for _, clock := range []time.Time{now.Local(), now.UTC()} {
		for i := 0; i < 8; i++ {
			days[clock.AddDate(0, 0, -i).Format("2006/01/02")] = true
		}
	}
	for day := range s.generations {
		if !days[day] {
			delete(s.generations, day)
		}
	}
	for day, d := range s.dirs {
		if !days[day] {
			_ = d.Close()
			delete(s.dirs, day)
		}
	}
	partial := false
	for day := range days {
		done, e := s.list(day)
		if errors.Is(e, os.ErrNotExist) || errors.Is(e, unix.ELOOP) || errors.Is(e, unix.ENOTDIR) {
			for key, f := range s.files {
				if f.day == day {
					delete(s.files, key)
				}
			}
		}
		if !done || (e != nil && !errors.Is(e, os.ErrNotExist)) {
			partial = true
		}
	}
	candidates := make([]*fileState, 0, len(s.files))
	for key, f := range s.files {
		if !days[f.day] {
			delete(s.files, key)
			continue
		}
		candidates = append(candidates, f)
	}
	sort.Slice(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if a.mtime.Equal(b.mtime) {
			return a.day+"/"+a.name < b.day+"/"+b.name
		}
		return a.mtime.After(b.mtime)
	})
	var latest model.Snapshot
	var deferred time.Time
	reads := 0
	for i, f := range candidates {
		if i >= fileLimit {
			delete(s.files, f.day+"/"+f.name)
			if deferred.IsZero() || f.mtime.After(deferred) {
				deferred = f.mtime
			}
			continue
		}
		if reads >= readsPerPoll || ctx.Err() != nil {
			if (f.replaced || !f.scanned.Equal(f.mtime)) && (deferred.IsZero() || f.mtime.After(deferred)) {
				deferred = f.mtime
			}
		} else if f.replaced || !f.scanned.Equal(f.mtime) {
			reads++
			if e := s.readFile(f, now); e != nil {
				if errors.Is(e, os.ErrNotExist) || errors.Is(e, unix.ELOOP) || errors.Is(e, os.ErrInvalid) {
					delete(s.files, f.day+"/"+f.name)
					continue
				}
				partial = true
			}
		}
		if f.latest.At.After(latest.At) {
			latest = f.latest
		}
	}
	if !deferred.IsZero() && deferred.After(latest.At) {
		partial = true
	}
	latest.Enabled, latest.Origin, latest.Status = true, origin, "ready"
	if partial {
		latest.Status = "partial"
	} else if latest.At.IsZero() {
		latest.Status = "unavailable"
	}
	s.mu.Lock()
	s.state = latest
	s.mu.Unlock()
}
