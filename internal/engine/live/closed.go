package live

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ClosedSnap is a chat that has ended: its transcript is recent and no live session has it. The closed-chats page
// lists these so a chat can be reopened with claude --resume.
type ClosedSnap struct {
	ID    string    `json:"id"`
	Title string    `json:"title"` // the name you gave it, else Claude Code's own title; "" when neither was written
	Cwd   string    `json:"cwd"`
	Repo  string    `json:"repo"`
	At    time.Time `json:"at"` // last activity: the transcript's modification time
}

const (
	closedEvery = time.Minute
	closedDays  = 14      // transcripts older than this are not offered
	closedMax   = 40      // at most this many transcripts are read
	closedHead  = 2 << 20 // bytes read from the start of a transcript (folder, early titles)
	closedTail  = 1 << 20 // bytes read from its end (a later rename)
)

// closedEntry is one transcript as last read, kept while its size and time stay the same.
type closedEntry struct {
	size int64
	mod  time.Time
	snap ClosedSnap
}

// closedLoop reads the recent transcripts once a minute. Only titles and the folder are read, never what was said.
func (h *Hub) closedLoop(ctx context.Context, send func(func(*Hub))) {
	cache := map[string]closedEntry{}
	t := time.NewTicker(closedEvery)
	defer t.Stop()
	for {
		var list []ClosedSnap
		list, cache = scanClosed(h.projects, cache, h.cfg.Now())
		send(func(h *Hub) { h.closed = list })
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// scanClosed lists the top-level transcripts changed in the last closedDays, newest first, with their titles. It
// returns the cache to use next time (entries for files no longer listed are dropped).
func scanClosed(projects string, cache map[string]closedEntry, now time.Time) ([]ClosedSnap, map[string]closedEntry) {
	type file struct {
		path, id string
		size     int64
		mod      time.Time
	}
	var files []file
	dirs, err := os.ReadDir(projects)
	if err != nil {
		return nil, map[string]closedEntry{}
	}
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		dir := filepath.Join(projects, d.Name())
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			id, ok := strings.CutSuffix(e.Name(), ".jsonl")
			if !ok || e.IsDir() || !sessionIDRx.MatchString(id) {
				continue
			}
			info, err := e.Info()
			if err != nil || !info.Mode().IsRegular() || now.Sub(info.ModTime()) > closedDays*24*time.Hour {
				continue
			}
			files = append(files, file{filepath.Join(dir, e.Name()), id, info.Size(), info.ModTime()})
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].mod.After(files[j].mod) })
	if len(files) > closedMax {
		files = files[:closedMax]
	}
	next := make(map[string]closedEntry, len(files))
	out := make([]ClosedSnap, 0, len(files))
	for _, f := range files {
		c, ok := cache[f.path]
		if !ok || c.size != f.size || !c.mod.Equal(f.mod) {
			title, cwd := readTitle(f.path, f.size)
			c = closedEntry{size: f.size, mod: f.mod, snap: ClosedSnap{ID: f.id, Title: title, Cwd: cwd, At: f.mod}}
			if cwd != "" {
				c.snap.Repo = filepath.Base(cwd)
			}
		}
		next[f.path] = c
		out = append(out, c.snap)
	}
	return out, next
}

// readTitle reads a transcript's title (the last custom title, else the last of Claude Code's own titles) and its
// folder (the first cwd), from the first closedHead and the last closedTail bytes.
func readTitle(path string, size int64) (title, cwd string) {
	f, err := os.Open(path) // #nosec G304 -- a transcript under ~/.claude/projects, named by a session id
	if err != nil {
		return "", ""
	}
	defer f.Close()
	head := make([]byte, min(size, closedHead))
	n, _ := io.ReadFull(f, head)
	chunks := [][]byte{head[:n]}
	if size > closedHead {
		start := max(size-closedTail, closedHead)
		tail := make([]byte, size-start)
		if m, err := f.ReadAt(tail, start); err == nil || err == io.EOF {
			chunks = append(chunks, tail[:m])
		}
	}
	var custom, ai string
	for _, b := range chunks {
		for _, line := range bytes.Split(b, []byte("\n")) {
			isTitle := bytes.Contains(line, []byte(`"type":"custom-title"`)) || bytes.Contains(line, []byte(`"type":"ai-title"`))
			if !isTitle && (cwd != "" || !bytes.Contains(line, []byte(`"cwd":"`))) {
				continue
			}
			var r struct {
				Type        string `json:"type"`
				AITitle     string `json:"aiTitle"`
				CustomTitle string `json:"customTitle"`
				Cwd         string `json:"cwd"`
			}
			if json.Unmarshal(line, &r) != nil {
				continue // a line cut by the head or tail edge
			}
			if cwd == "" && filepath.IsAbs(r.Cwd) {
				cwd = r.Cwd
			}
			switch {
			case r.Type == "custom-title" && strings.TrimSpace(r.CustomTitle) != "":
				custom = r.CustomTitle
			case r.Type == "ai-title" && strings.TrimSpace(r.AITitle) != "":
				ai = r.AITitle
			}
		}
	}
	title = custom
	if title == "" {
		title = ai
	}
	return clip(strings.TrimSpace(title), 120), cwd
}
