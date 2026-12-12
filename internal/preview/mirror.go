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
// one file. It is how to see what the deck shows without standing at it (deckd writes ~/.deckd/deck.png,
// private to the owner, like every file the deck keeps).
type Mirror struct {
	path string
	cols int
	wait time.Duration

	mu   sync.Mutex
	keys [][]byte // the PNG last sent to each key, decoded only when the file is written
	due  bool
}

// NewMirror writes to path a picture of n keys in cols columns, a moment after the last change.
func NewMirror(path string, n, cols int) *Mirror {
	return &Mirror{path: path, cols: cols, wait: 300 * time.Millisecond, keys: make([][]byte, n)}
}

// Key records the picture sent to key i (a PNG the caller no longer changes). Safe from any goroutine. It is decoded
// when the file is written, at most every 300 ms: decoding each picture as it was sent took a sixth of deckd's time
// on an equalizer page at 120 frames a second (review of 2026-12-12).
func (m *Mirror) Key(i int, b []byte) {
	if i < 0 || i >= len(m.keys) {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.keys[i] = b
	if !m.due {
		m.due = true
		time.AfterFunc(m.wait, m.write)
	}
}

func (m *Mirror) write() {
	m.mu.Lock()
	sent := append([][]byte(nil), m.keys...)
	m.due = false
	m.mu.Unlock()
	keys := make([]image.Image, len(sent))
	for i, b := range sent {
		if img, err := png.Decode(bytes.NewReader(b)); b != nil && err == nil {
			keys[i] = img
		}
	}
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
