// Adapted from the author's earlier event-driven daemon, to a Feeder that returns nothing.

package tail

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/topazoo/deckd/internal/intake/safe"
)

// lineFeeder keeps every line it is fed, so tests can see exactly which lines the tailer delivered.
type lineFeeder struct {
	resets int
	lines  []string
}

func (f *lineFeeder) Feed(line []byte) { f.lines = append(f.lines, string(line)) }

func (f *lineFeeder) ResetPending() { f.resets++ }

func (f *lineFeeder) got() []string { return f.lines }

func commands(lines []string) []string { return lines }

func write(t *testing.T, path, content string, appendMode bool) {
	t.Helper()
	flags := os.O_CREATE | os.O_WRONLY
	if appendMode {
		flags |= os.O_APPEND
	} else {
		flags |= os.O_TRUNC
	}
	f, err := os.OpenFile(path, flags, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(content); err != nil {
		t.Fatal(err)
	}
}

func setup(t *testing.T) (string, *Tailer, *lineFeeder) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "f.jsonl")
	f := &lineFeeder{}
	return path, New(path, f), f
}

func TestPollDeliversCompleteLinesOnce(t *testing.T) {
	path, tl, _ := setup(t)
	write(t, path, "a\nb\n", true)
	if got := commands(must(t, tl)); strings.Join(got, ",") != "a,b" {
		t.Fatalf("first poll: %v", got)
	}
	if got := must(t, tl); len(got) != 0 {
		t.Fatalf("nothing new: %v", commands(got))
	}
	write(t, path, "c\n", true)
	if got := commands(must(t, tl)); strings.Join(got, ",") != "c" {
		t.Fatalf("after append: %v", got)
	}
}

// A line still being written is left for the next poll.
func TestTornLineWaits(t *testing.T) {
	path, tl, _ := setup(t)
	write(t, path, "first\nsec", true)
	if got := commands(must(t, tl)); strings.Join(got, ",") != "first" || tl.Offset() != int64(len("first\n")) {
		t.Fatalf("torn: %v offset %d", got, tl.Offset())
	}
	write(t, path, "ond\n", true)
	if got := commands(must(t, tl)); strings.Join(got, ",") != "second" {
		t.Fatalf("completed: %v", got)
	}
}

func TestRotationRestartsFromZero(t *testing.T) {
	path, tl, f := setup(t)
	write(t, path, strings.Repeat("x", 100)+"\n", true)
	must(t, tl)
	write(t, path, "new\n", false)
	if got := commands(must(t, tl)); strings.Join(got, ",") != "new" || tl.Rotations != 1 || f.resets != 1 {
		t.Fatalf("after rotation: %v rotations %d resets %d", got, tl.Rotations, f.resets)
	}
}

// A file written again under the same inode, longer than before, is
// another file: a filesystem can give a deleted file's inode to the next
// one at once. It is read from its start, not from the old offset.
func TestARewriteUnderTheSameInodeIsReadFromTheStart(t *testing.T) {
	path, tl, f := setup(t)
	write(t, path, "a1\na2\n", true)
	must(t, tl)
	write(t, path, "b1-longer\nb2\nb3\n", false) // truncated and written: the same inode
	if got := commands(must(t, tl)); strings.Join(got, ",") != "b1-longer,b2,b3" || tl.Rotations != 1 || f.resets != 1 {
		t.Fatalf("after the rewrite: %v rotations %d resets %d", got, tl.Rotations, f.resets)
	}
	write(t, path, "b4\n", true) // and then followed on as usual
	if got := commands(must(t, tl)); strings.Join(got, ",") != "b4" || tl.Rotations != 1 {
		t.Fatalf("after an append: %v rotations %d", got, tl.Rotations)
	}
}

func TestOversizedLineIsSkipped(t *testing.T) {
	path, tl, _ := setup(t)
	const testMaxLine = 1 << 10
	tl.MaxLineBytes = testMaxLine
	write(t, path, string(bytes.Repeat([]byte("x"), 4*testMaxLine))+"\nok\n", true)
	if got := commands(must(t, tl)); strings.Join(got, ",") != "ok" || tl.Oversized != 1 {
		t.Fatalf("got %v oversized %d", got, tl.Oversized)
	}
}

// poisonFeeder panics on a line that says poison, as a parser with a bug
// would on a line it cannot read, and reads the rest as lineFeeder does.
type poisonFeeder struct{ lineFeeder }

func (f *poisonFeeder) Feed(line []byte) {
	if strings.Contains(string(line), "poison") {
		panic("cannot read " + string(line))
	}
	f.lineFeeder.Feed(line)
}

// A line the parser panics on is skipped and counted, live and when the
// tail is read again at the start, and the lines around it still come.
func TestAPoisonLineIsSkipped(t *testing.T) {
	safe.Lenient(t)
	safe.SetLog(&bytes.Buffer{})
	t.Cleanup(func() { safe.SetLog(nil) })
	path := filepath.Join(t.TempDir(), "f.jsonl")
	tl := New(path, &poisonFeeder{})
	write(t, path, "before\npoison here\nafter\n", true)
	if got := commands(must(t, tl)); strings.Join(got, ",") != "before,after" || tl.Panicked != 1 {
		t.Fatalf("polled %v, panicked %d", got, tl.Panicked)
	}
	again := New(path, &poisonFeeder{})
	again.SetOffset(tl.Offset())
	_, err := again.Backfill(tl.Offset())
	if err != nil {
		t.Fatal(err)
	}
	recs := again.Feeder.(*poisonFeeder).lines
	if got := commands(recs); strings.Join(got, ",") != "before,after" || again.Panicked != 1 {
		t.Fatalf("backfilled %v, panicked %d", got, again.Panicked)
	}
}

func TestChunkLimitSpreadsWork(t *testing.T) {
	path, tl, _ := setup(t)
	const lines = 200
	write(t, path, strings.Repeat("0123456789\n", lines), true)
	const testChunk = 256
	tl.MaxChunkBytes = testChunk
	total, polls := 0, 0
	for {
		got := must(t, tl)
		polls++
		total += len(got)
		if st, _ := os.Stat(path); tl.Offset() == st.Size() {
			break
		}
	}
	if total != lines || polls < 2 {
		t.Fatalf("total %d over %d polls", total, polls)
	}
}

func TestCRLFLines(t *testing.T) {
	path, tl, _ := setup(t)
	write(t, path, "a\r\nb\r\n", true)
	if got := commands(must(t, tl)); strings.Join(got, ",") != "a,b" {
		t.Fatalf("got %q", got)
	}
}

func TestMissingFile(t *testing.T) {
	if _, err := New(filepath.Join(t.TempDir(), "absent"), &lineFeeder{}).Poll(); err == nil {
		t.Fatal("expected an error")
	}
}

// must polls once and returns the lines fed during that poll.
func must(t *testing.T, tl *Tailer) []string {
	t.Helper()
	l := tl.Feeder.(interface{ got() []string })
	before := len(l.got())
	if _, err := tl.Poll(); err != nil {
		t.Fatal(err)
	}
	return l.got()[before:]
}

type primer struct {
	lineFeeder
	first []byte
}

func (p *primer) Prime(first []byte) { p.first = append([]byte(nil), first...) }

func TestPrimeHandsOverTheFirstLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f.jsonl")
	if err := os.WriteFile(path, []byte("{\"first\":1}\n{\"second\":2}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := &primer{}
	tl := New(path, p)
	if err := tl.Prime(); err != nil {
		t.Fatal(err)
	}
	if string(p.first) != `{"first":1}` || tl.Offset() != 0 {
		t.Fatalf("first %q offset %d", p.first, tl.Offset())
	}
	if err := New(path, &lineFeeder{}).Prime(); err != nil {
		t.Fatalf("a feeder that is not a Primer: %v", err)
	}
}
