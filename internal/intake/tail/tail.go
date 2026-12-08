// Adapted from the author's earlier event-driven daemon. The deck feeds lines to its own
// session model, so Feed returns nothing and Poll reports how many lines it fed.
//
// Package tail follows an append-only line file (a Claude transcript, a Codex
// rollout) from a byte offset and feeds complete lines to a parser.
//
// Transcripts reach 102 MB, and re-reading them whole every few seconds
// costs gigabytes of memory. A tailer only ever holds one chunk and one line.
package tail

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"
	"slices"

	"github.com/topazoo/deckd/internal/intake/safe"
)

// stageIntake names intake's lines among the units of work that may panic.
const stageIntake = "intake"

const (
	// DefaultMaxChunkBytes is how much a single Poll reads.
	DefaultMaxChunkBytes = 1 << 20
	// DefaultMaxLineBytes is the longest line handed to the parser. Longer
	// lines (inlined images, huge pastes) are skipped and counted.
	DefaultMaxLineBytes = 8 << 20
	// readBufferBytes sizes the line reader; longer lines are assembled.
	readBufferBytes = 64 << 10
	// markBytes is how much of what was read last is kept to know the file
	// again: the end of a transcript line, whose ids and times differ from
	// one file to the next.
	markBytes = 64
)

// Feeder takes the lines of one file in order. It keeps state across lines (a call's start and end are on
// different lines), so one feeder serves one file.
type Feeder interface {
	Feed(line []byte)
	// ResetPending drops state tied to earlier lines, for when the file was
	// truncated or replaced.
	ResetPending()
}

// Primer is a Feeder that needs a file's first line even when tailing starts
// later in the file. Codex rollouts name the thread and its parent there.
type Primer interface {
	Prime(first []byte)
}

// Tailer follows one file. It is not safe for concurrent use; one intake
// goroutine owns each tailer.
type Tailer struct {
	Path          string
	Feeder        Feeder
	MaxChunkBytes int64
	MaxLineBytes  int

	offset int64
	behind bool        // the last Poll stopped at MaxChunkBytes with lines left
	file   os.FileInfo // the file the offset belongs to; nil before the first Poll
	// mark is the bytes just before the offset, as this tailer read them: a
	// file at the path with other bytes there is another file, even under
	// the same inode, which a filesystem can give a file written again at
	// once. Empty when the offset came from a stored cursor.
	mark []byte
	// Rotations counts the times the file shrank, or another file took its
	// path, and was read again from the start.
	Rotations int
	Oversized int // lines skipped for exceeding MaxLineBytes
	Panicked  int // lines skipped because the feeder panicked on them
}

// feed hands one line to the feeder. A line the feeder panics on is skipped
// and counted: anyone can write a line into a transcript, and at the start
// the tail of every active one is read again, so the daemon must not end on
// a line it cannot read.
func (t *Tailer) feed(line []byte) int {
	if !safe.Do(stageIntake, func() { t.Feeder.Feed(line) }) {
		t.Panicked++
		return 0
	}
	return 1
}

// Behind reports whether the last Poll stopped at MaxChunkBytes with more
// written after it: a reader that waits for the next write would leave the
// rest, often a turn's end or a question, unread until then.
func (t *Tailer) Behind() bool { return t.behind }

// New returns a tailer at offset 0 with default limits.
func New(path string, f Feeder) *Tailer {
	return &Tailer{Path: path, Feeder: f, MaxChunkBytes: DefaultMaxChunkBytes, MaxLineBytes: DefaultMaxLineBytes}
}

// Offset is where the next Poll starts: just past the last complete line.
func (t *Tailer) Offset() int64 { return t.offset }

// SetOffset resumes from a stored cursor.
func (t *Tailer) SetOffset(off int64) { t.offset, t.mark = off, nil }

// Mark is the bytes just before the offset as this tailer read them, for a
// tailer that takes over its cursor later.
func (t *Tailer) Mark() []byte { return slices.Clone(t.mark) }

// Resume takes over a cursor: the offset, the file it belongs to, and the
// bytes read just before it, so a file written again at the path is known
// for another even under the same inode.
func (t *Tailer) Resume(offset int64, file os.FileInfo, mark []byte) {
	t.offset, t.file, t.mark = offset, file, slices.Clone(mark)
}

// HasMark reports whether the file at path holds mark just before offset:
// whether it is still the file a cursor was taken in. An empty mark cannot
// tell, and says yes.
func HasMark(path string, offset int64, mark []byte) (bool, error) {
	f, err := os.Open(path) // #nosec G304 -- a transcript path built from a checked session id under ~/.claude/projects
	if err != nil {
		return false, err
	}
	defer f.Close()
	t := Tailer{offset: offset, mark: mark}
	return t.marked(f), nil
}

// SetFile names the file a stored cursor belongs to, so a Poll that finds
// another file at the path reads that one from its start.
func (t *Tailer) SetFile(fi os.FileInfo) { t.file = fi }

// File is the file the offset belongs to: the one the last Poll read, or
// the one SetFile named.
func (t *Tailer) File() os.FileInfo { return t.file }

// Prime hands the file's first complete line to the feeder when it is a
// Primer. Call it before following a file from its end.
func (t *Tailer) Prime() error {
	p, ok := t.Feeder.(Primer)
	if !ok {
		return nil
	}
	f, err := os.Open(t.Path)
	if err != nil {
		return err
	}
	defer f.Close()
	line, _, complete, err := readLine(bufio.NewReaderSize(f, readBufferBytes), t.MaxLineBytes)
	if err != nil || !complete || line == nil {
		return err
	}
	if !safe.Do(stageIntake, func() { p.Prime(line) }) {
		t.Panicked++
	}
	return nil
}

// Backfill feeds the complete lines in the maxBytes before the offset
// through the feeder and returns their records, leaving the offset where it
// is. It gives a session first seen mid-way its recent history: the parser's
// turn state and dedupe set, and the latest work focus. The first partial
// line of the window is skipped.
func (t *Tailer) Backfill(maxBytes int64) (int, error) {
	if t.offset == 0 || maxBytes <= 0 {
		return 0, nil
	}
	f, err := os.Open(t.Path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	start := max(0, t.offset-maxBytes)
	r := bufio.NewReaderSize(io.NewSectionReader(f, start, t.offset-start), readBufferBytes)
	if start > 0 {
		if _, _, complete, err := readLine(r, t.MaxLineBytes); err != nil || !complete {
			return 0, nil // no line boundary in the window
		}
	}
	n := 0
	for {
		line, _, complete, err := readLine(r, t.MaxLineBytes)
		if err != nil || !complete {
			return n, nil
		}
		if line != nil {
			n += t.feed(line)
		}
	}
}

// Poll reads complete lines written since the last poll, stopping at the
// first line boundary past MaxChunkBytes, and returns the records they
// produce, in file order (here: how many lines it fed). A final line without a newline may still be being
// written; it is left for the next poll.
func (t *Tailer) Poll() (int, error) {
	f, err := os.Open(t.Path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return 0, err
	}
	size := st.Size()
	if size < t.offset || t.file != nil && !os.SameFile(t.file, st) || !t.marked(f) {
		// Truncated, or another file now at the path (deleted and written
		// again, or replaced by a rename): the offset was the old file's.
		t.offset, t.mark = 0, nil
		t.Rotations++
		t.Feeder.ResetPending()
	}
	t.file = st
	t.behind = false
	if size == t.offset {
		return 0, nil
	}

	r := bufio.NewReaderSize(io.NewSectionReader(f, t.offset, size-t.offset), readBufferBytes)
	fed := 0
	var consumed int64
	for consumed < t.MaxChunkBytes {
		line, n, complete, err := readLine(r, t.MaxLineBytes)
		if err != nil {
			return fed, err
		}
		if !complete {
			break
		}
		consumed += n
		if line == nil {
			t.Oversized++
			continue
		}
		fed += t.feed(line)
	}
	t.offset += consumed
	t.behind = consumed >= t.MaxChunkBytes && t.offset < size
	if consumed > 0 {
		t.remark(f)
	}
	return fed, nil
}

// marked reports whether f holds the mark's bytes just before the offset,
// as the file the offset belongs to does. With no mark it cannot tell, and
// says so.
func (t *Tailer) marked(f *os.File) bool {
	if len(t.mark) == 0 {
		return true
	}
	got := make([]byte, len(t.mark))
	if _, err := f.ReadAt(got, t.offset-int64(len(got))); err != nil {
		return false
	}
	return bytes.Equal(got, t.mark)
}

// remark keeps the bytes just before the offset.
func (t *Tailer) remark(f *os.File) {
	n := min(int64(markBytes), t.offset)
	mark := make([]byte, n)
	if _, err := f.ReadAt(mark, t.offset-n); err != nil {
		t.mark = nil
		return
	}
	t.mark = mark
}

// readLine reads one newline-terminated line. It reports the bytes consumed
// and whether the line was complete. A line longer than maxLine comes back
// nil but complete, so the caller skips it and moves on.
func readLine(r *bufio.Reader, maxLine int) (line []byte, n int64, complete bool, err error) {
	var buf []byte
	oversized := false
	for {
		chunk, err := r.ReadSlice('\n')
		n += int64(len(chunk))
		if !oversized {
			if len(buf)+len(chunk) > maxLine {
				oversized, buf = true, nil
			} else {
				buf = append(buf, chunk...)
			}
		}
		switch {
		case err == nil:
			if oversized {
				return nil, n, true, nil
			}
			return bytes.TrimRight(buf, "\r\n"), n, true, nil
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		case errors.Is(err, io.EOF):
			return nil, n, false, nil
		default:
			return nil, n, false, err
		}
	}
}
