package pictures

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"image"
	"strings"
	"sync"
	"time"
)

// Pictures sent as data, and pictures made of frames, are kept here under short addresses, so a key's face carries
// a few bytes, not the picture: the deck compares faces on every frame.
const (
	dataPrefix   = "data:"
	framesPrefix = "frames:"
	sentBytes    = 64 << 20 // the data kept for pictures sent as data
	sentLists    = 256      // the pictures made of frames kept
)

type sentData struct {
	data []byte
	used time.Time
}

type frameList struct {
	addrs []string
	fps   int
	used  time.Time
}

var (
	sentMu    sync.Mutex
	sent      = map[string]*sentData{}
	sentTotal int
	lists     = map[string]*frameList{}
)

// Name is the address a key shows src by. A data: address (data:image/png;base64,...) is kept here and named by its
// hash; one that cannot be read is named data:invalid, which shows why. Any other address is its own name.
func Name(src string) string {
	if !strings.HasPrefix(src, dataPrefix) {
		return src
	}
	meta, payload, ok := strings.Cut(src[len(dataPrefix):], ",")
	if !ok || !strings.HasSuffix(meta, ";base64") || !strings.HasPrefix(meta, "image/") {
		return dataPrefix + "invalid"
	}
	data, err := base64.StdEncoding.DecodeString(payload)
	if err != nil || len(data) == 0 || len(data) > maxBytes {
		return dataPrefix + "invalid"
	}
	sum := sha256.Sum256(data)
	addr := dataPrefix + hex.EncodeToString(sum[:12])
	sentMu.Lock()
	defer sentMu.Unlock()
	now := time.Now()
	if d, ok := sent[addr]; ok {
		d.used = now
		return addr
	}
	sent[addr] = &sentData{data: data, used: now}
	sentTotal += len(data)
	for sentTotal > sentBytes && len(sent) > 1 {
		oldest := ""
		for a, d := range sent {
			if a != addr && (oldest == "" || d.used.Before(sent[oldest].used)) {
				oldest = a
			}
		}
		sentTotal -= len(sent[oldest].data)
		delete(sent, oldest)
	}
	return addr
}

// Frames is the address of a picture made of frames, each a picture's address (a data: one too), played fps a second
// (1 to 120) and looping. A GIF among them gives its first frame.
func Frames(srcs []string, fps int) string {
	fps = min(max(fps, 1), 120)
	addrs := make([]string, len(srcs))
	for i, s := range srcs {
		addrs[i] = Name(s)
	}
	h := sha256.New()
	fmt.Fprintf(h, "%d", fps)
	for _, a := range addrs {
		h.Write([]byte{0})
		h.Write([]byte(a))
	}
	addr := framesPrefix + hex.EncodeToString(h.Sum(nil)[:12])
	sentMu.Lock()
	defer sentMu.Unlock()
	now := time.Now()
	if l, ok := lists[addr]; ok {
		l.used = now
		return addr
	}
	lists[addr] = &frameList{addrs: addrs, fps: fps, used: now}
	for len(lists) > sentLists {
		oldest := ""
		for a, l := range lists {
			if a != addr && (oldest == "" || l.used.Before(lists[oldest].used)) {
				oldest = a
			}
		}
		delete(lists, oldest)
	}
	return addr
}

func lookup(addr string) ([]byte, bool) {
	sentMu.Lock()
	defer sentMu.Unlock()
	d, ok := sent[addr]
	if !ok {
		return nil, false
	}
	return d.data, true
}

func framesOf(addr string) (frameList, bool) {
	sentMu.Lock()
	defer sentMu.Unlock()
	l, ok := lists[addr]
	if !ok {
		return frameList{}, false
	}
	return frameList{addrs: append([]string(nil), l.addrs...), fps: l.fps}, true
}

// readFrames reads a picture made of frames: each one's first frame, all the size of the first, played at its fps.
func (s *Store) readFrames(l frameList) ([]*image.RGBA, []time.Duration, error) {
	switch {
	case len(l.addrs) == 0:
		return nil, nil, fmt.Errorf("%w: no frames", errNotImage)
	case len(l.addrs) > maxFrames:
		return nil, nil, fmt.Errorf("%w: %d frames, over %d", errTooBig, len(l.addrs), maxFrames)
	}
	step := time.Second / time.Duration(l.fps)
	frames := make([]*image.RGBA, 0, len(l.addrs))
	ends := make([]time.Duration, 0, len(l.addrs))
	pixels := 0
	for i, a := range l.addrs {
		if strings.HasPrefix(a, framesPrefix) {
			return nil, nil, fmt.Errorf("%w: frame %d is itself made of frames", errNotImage, i+1)
		}
		fs, _, err := s.read(a)
		if err != nil {
			return nil, nil, fmt.Errorf("frame %d: %w", i+1, err)
		}
		f := fs[0]
		if i > 0 && f.Bounds() != frames[0].Bounds() {
			return nil, nil, fmt.Errorf("%w: frame %d is %d x %d, the first %d x %d", errNotImage, i+1,
				f.Bounds().Dx(), f.Bounds().Dy(), frames[0].Bounds().Dx(), frames[0].Bounds().Dy())
		}
		if pixels += f.Bounds().Dx() * f.Bounds().Dy(); pixels > maxPixels {
			return nil, nil, fmt.Errorf("%w: over %d pixels", errTooBig, maxPixels)
		}
		frames = append(frames, f)
		ends = append(ends, time.Duration(i+1)*step)
	}
	return frames, ends, nil
}
