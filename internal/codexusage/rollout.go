package codexusage

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"os"
	"syscall"
	"time"

	"github.com/topazoo/deckd/internal/codexusage/model"
	"golang.org/x/sys/unix"
)

func (s *Source) readFile(c *fileState, now time.Time) error {
	d, e := s.openDay(c.day)
	if e != nil {
		return e
	}
	defer d.Close()
	fd, e := unix.Openat(int(d.Fd()), c.name, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NONBLOCK|unix.O_NOFOLLOW, 0)
	if e != nil {
		return e
	}
	f := os.NewFile(uintptr(fd), "Codex report")
	defer f.Close()
	st, e := f.Stat()
	if e != nil {
		return e
	}
	id, ok := st.Sys().(*syscall.Stat_t)
	if !ok || !st.Mode().IsRegular() || int(id.Uid) != os.Getuid() {
		return os.ErrInvalid
	}
	size := st.Size()
	restart := c.inode != id.Ino || size < c.size || (size == c.size && !c.scanned.Equal(st.ModTime()))
	if !restart && c.size > 0 {
		mark, e := fingerprint(f, c.size)
		if e != nil {
			return e
		}
		restart = mark != c.digest
	}
	if restart || c.scanned.IsZero() || c.headerPending {
		c.latest = model.Snapshot{}
		c.offset = 0
		c.skipLine = false
		b, e := readAt(f, 0, min(size, headerBytes))
		if e != nil {
			return e
		}
		var meta struct {
			Type    string
			Payload struct {
				Provider string `json:"model_provider"`
			}
		}
		end := bytes.IndexByte(b, '\n')
		c.headerPending = end < 0 && size < headerBytes
		c.provider = end >= 0 && json.Unmarshal(b[:end], &meta) == nil && meta.Type == "session_meta" && meta.Payload.Provider == "openai"
	}
	if c.provider {
		start := max(c.offset, size-tailBytes)
		b, e := readAt(f, start, size-start)
		if e != nil {
			return e
		}
		if start > c.offset {
			previous, e := readAt(f, start-1, 1)
			if e != nil {
				return e
			}
			c.skipLine = previous[0] != '\n'
		}
		if c.skipLine {
			// A bounded tail or a previous poll stopped within an oversized record.
			// Its suffix never becomes a new record even when a later write completes it.
			if i := bytes.IndexByte(b, '\n'); i >= 0 {
				b = b[i+1:]
				start += int64(i + 1)
				c.skipLine = false
			} else {
				b = nil
				start = size
			}
		}
		for len(b) > 0 {
			i := bytes.IndexByte(b, '\n')
			if i < 0 {
				break
			}
			if i <= lineBytes {
				sample := parse(b[:i], now)
				if !sample.At.IsZero() && !sample.At.Before(c.latest.At) {
					c.latest = sample
				}
			}
			start += int64(i + 1)
			b = b[i+1:]
		}
		c.offset = start
	}
	mark, e := fingerprint(f, size)
	if e != nil {
		return e
	}
	c.replaced = false
	c.digest, c.size, c.inode, c.scanned = mark, size, id.Ino, st.ModTime()
	return nil
}

func readAt(f *os.File, start, n int64) ([]byte, error) {
	b := make([]byte, n)
	if n == 0 {
		return b, nil
	}
	_, e := f.ReadAt(b, start)
	if e != nil {
		return nil, e
	}
	return b, nil
}
func fingerprint(f *os.File, size int64) ([32]byte, error) {
	n := min(size, 64)
	b, e := readAt(f, size-n, n)
	return sha256.Sum256(b), e
}
