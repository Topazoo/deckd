package config

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"time"

	"github.com/fsnotify/fsnotify"
)

// settleFor is how long the settings file must be quiet after a change before it is read: an editor saves in steps.
var settleFor = 500 * time.Millisecond

// Watch calls changed with the settings file read again after each change, once it has been quiet for settleFor. It
// watches the file's folder, since editors save by renaming a new file over the old one, and for a linked file the
// folder it really lives in. ready, if not nil, is closed once the folders are watched. It returns when ctx ends.
func Watch(ctx context.Context, path string, ready chan<- struct{}, changed func(*Config, error)) error {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	defer w.Close()
	names := map[string]bool{filepath.Clean(path): true}
	dirs := []string{filepath.Dir(path)}
	if real, err := filepath.EvalSymlinks(path); err == nil && real != filepath.Clean(path) {
		names[real] = true
		dirs = append(dirs, filepath.Dir(real))
	}
	for _, d := range dirs {
		if err := w.Add(d); err != nil {
			return err
		}
	}
	if ready != nil {
		close(ready)
	}
	var settle <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return nil
		case ev, ok := <-w.Events:
			if !ok {
				return nil
			}
			if names[filepath.Clean(ev.Name)] {
				settle = time.After(settleFor)
			}
		case _, ok := <-w.Errors: // a missed event is followed by the next save
			if !ok {
				return nil
			}
		case <-settle:
			settle = nil
			changed(Load(path))
		}
	}
}

// Same reports whether two settings are the same once read: what a changed file must differ by to need a restart.
func Same(a, b *Config) bool {
	x, err1 := json.Marshal(a)
	y, err2 := json.Marshal(b)
	return err1 == nil && err2 == nil && bytes.Equal(x, y)
}
