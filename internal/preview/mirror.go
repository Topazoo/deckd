package preview

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Mirror keeps the last picture the deck sent to each key and writes them, composed as the device shows them, to
// one file. It is how to see what the deck shows without standing at it (deckd writes ~/.deckd/live/deck.png,
// private to the owner, like every file the deck keeps).
type Mirror struct {
	path string
	cols int
	wait time.Duration

	mu   sync.Mutex
	keys []image.Image
	due  bool
}

// NewMirror writes to path a picture of n keys in cols columns, a moment after the last change.
func NewMirror(path string, n, cols int) *Mirror {
	return &Mirror{path: path, cols: cols, wait: 300 * time.Millisecond, keys: make([]image.Image, n)}
}

// Key records the picture sent to key i (a PNG). Safe from any goroutine.
func (m *Mirror) Key(i int, b []byte) {
	if i < 0 || i >= len(m.keys) {
		return
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.keys[i] = img
	if !m.due {
		m.due = true
		time.AfterFunc(m.wait, m.write)
	}
}

func (m *Mirror) write() {
	m.mu.Lock()
	keys := append([]image.Image(nil), m.keys...)
	m.due = false
	m.mu.Unlock()
	var buf bytes.Buffer
	if png.Encode(&buf, Compose(keys, m.cols)) != nil {
		return
	}
	if os.MkdirAll(filepath.Dir(m.path), 0o700) != nil {
		return
	}
	tmp := m.path + ".tmp"
	if os.WriteFile(tmp, buf.Bytes(), 0o600) == nil {
		_ = os.Rename(tmp, m.path)
	}
}
