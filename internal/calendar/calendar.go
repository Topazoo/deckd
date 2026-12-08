package calendar

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
)

// The Keychain item that holds the feed's address. Set it up once in Terminal (security asks for the address twice,
// so it never sits on a command line):
//
//	security add-generic-password -U -s "deckd calendar" -a ics -w
const (
	KeychainService = "deckd calendar"
	KeychainAccount = "ics"
)

const (
	every    = 5 * time.Minute  // a feed read
	offEvery = 10 * time.Minute // no feed set up: look for one this often
	ahead    = 24 * time.Hour   // how far ahead the deck looks
	maxFeed  = 20 << 20         // bytes; a bigger answer is not a calendar the deck can use
)

// ErrNoFeed means no feed address is in the Keychain: the calendar keys stay off.
var ErrNoFeed = errors.New("no calendar feed set up")

// Source returns the feed's bytes.
type Source func(ctx context.Context) ([]byte, error)

var feedURL = regexp.MustCompile(`^https://[A-Za-z0-9.-]+(?::\d+)?/[A-Za-z0-9._~%!$&'()*+,;=:@/?-]*$`)

// KeychainFeed reads the feed address from the Keychain and the feed with curl. The address goes to curl on its
// standard input, never on its command line; curl's own messages are not passed on, since they can carry it.
func KeychainFeed(ctx context.Context) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/bin/security", "find-generic-password", "-s", KeychainService, "-a", KeychainAccount, "-w").Output()
	if err != nil {
		return nil, ErrNoFeed
	}
	addr := strings.TrimSpace(string(out))
	if rest, ok := strings.CutPrefix(addr, "webcal://"); ok { // Outlook and Apple hand out webcal links to https feeds
		addr = "https://" + rest
	}
	return fetch(ctx, addr)
}

// fetch reads an https feed with curl, the address on curl's standard input.
func fetch(ctx context.Context, addr string) ([]byte, error) {
	if len(addr) > 4000 || !feedURL.MatchString(addr) {
		return nil, errors.New("the calendar address is not an https link")
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/curl", "-sS", "--fail", "--compressed", "--location", "--max-redirs", "3", "--proto", "=https",
		"--proto-redir", "=https", "--max-time", "30", "--max-filesize", "20000000", "--config", "-")
	cmd.Stdin = strings.NewReader("url = \"" + addr + "\"\n")
	var buf bytes.Buffer
	cmd.Stdout = &limited{w: &buf, n: maxFeed}
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return nil, errors.New("the calendar feed did not answer (curl exit " + strings.TrimPrefix(ee.ProcessState.String(), "exit status ") + ")")
		}
		return nil, errors.New("the calendar feed did not answer")
	}
	return buf.Bytes(), nil
}

type limited struct {
	w *bytes.Buffer
	n int
}

func (l *limited) Write(p []byte) (int, error) {
	if l.w.Len()+len(p) > l.n {
		return 0, errors.New("the calendar feed is too big")
	}
	return l.w.Write(p)
}

// State is what the deck shows.
type State struct {
	Enabled bool      // a feed is set up
	Events  []Event   // the next day's timed meetings you have not declined, from an hour back, by start
	Err     string    // the last read failed: a word for the key
	At      time.Time // the last good read
	Skipped int       // repeating meetings with a rule the deck does not read (only their first meeting shows)
}

// Watcher reads the feed every few minutes.
type Watcher struct {
	src  Source
	me   string
	kick func()
	now  func() time.Time

	mu sync.Mutex
	st State
}

// New makes a watcher. me is your email address (to leave out meetings you declined); kick may be nil.
func New(src Source, me string, kick func()) *Watcher {
	return &Watcher{src: src, me: me, kick: kick, now: time.Now}
}

// State is a copy of the latest state.
func (w *Watcher) State() State {
	w.mu.Lock()
	defer w.mu.Unlock()
	st := w.st
	st.Events = append([]Event(nil), w.st.Events...)
	return st
}

// Run reads until ctx ends.
func (w *Watcher) Run(ctx context.Context) {
	for {
		w.Check(ctx)
		wait := every
		if !w.State().Enabled {
			wait = offEvery
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}

// Check reads the feed once.
func (w *Watcher) Check(ctx context.Context) {
	b, err := w.src(ctx)
	now := w.now()
	st := State{Enabled: true}
	switch {
	case errors.Is(err, ErrNoFeed):
		st = State{}
	case err != nil:
		w.fail("CAN'T READ CALENDAR")
		return
	default:
		f, err := Read(b, now.Add(-time.Hour), now.Add(ahead), w.me)
		if err != nil {
			w.fail("NOT A CALENDAR")
			return
		}
		for _, e := range f.Events {
			if !e.AllDay && !e.Declined && e.End.After(e.Start) {
				st.Events = append(st.Events, e)
			}
		}
		st.At, st.Skipped = now, f.Skipped
	}
	w.mu.Lock()
	w.st = st
	w.mu.Unlock()
	if w.kick != nil {
		w.kick()
	}
}

// fail keeps the last meetings and says the read failed.
func (w *Watcher) fail(word string) {
	w.mu.Lock()
	w.st.Enabled, w.st.Err = true, word
	w.mu.Unlock()
	if w.kick != nil {
		w.kick()
	}
}
