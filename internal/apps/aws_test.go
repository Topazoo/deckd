package apps

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/config"
)

// idle waits until none of the named reads is running.
func idle(t *testing.T, p *Poller, names ...string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		p.mu.Lock()
		busy := false
		for _, n := range names {
			busy = busy || p.busy[n]
		}
		p.mu.Unlock()
		if !busy {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%v still reading", names)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// slowSource answers the call read at once and holds one other read (matched by hold) until release is closed.
type slowSource struct {
	hold    string
	release chan struct{}
	mu      sync.Mutex
	held    int // runs of the held read
	calls   int // call reads (pgrep)
}

func (s *slowSource) run(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := name + " " + strings.Join(args, " ")
	switch {
	case strings.Contains(cmd, s.hold):
		s.mu.Lock()
		s.held++
		s.mu.Unlock()
		select {
		case <-s.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if strings.Contains(cmd, "prod") {
			return []byte("An error occurred (ForbiddenException) when calling the GetRoleCredentials operation: No access"), errors.New("exit status 254")
		}
		if strings.Contains(cmd, "sts") {
			return []byte("111111111111"), nil
		}
		return []byte("NOTRUNNING"), nil
	case strings.Contains(cmd, "pgrep"):
		s.mu.Lock()
		s.calls++
		s.mu.Unlock()
	}
	return nil, errors.New("exit status 1")
}

func (s *slowSource) count() (held, calls int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.held, s.calls
}

// A slow read must not hold up the others: a call's keys are read every 3 seconds, and AWS takes seconds.
func TestTheAWSCheckDoesNotHoldUpTheCall(t *testing.T) {
	src := &slowSource{hold: "sts get-caller-identity", release: make(chan struct{})}
	var kicks atomic.Int32
	p := New(&config.Config{Browser: "Dia", Tools: config.KnownTools}, src.run, nil, func() { kicks.Add(1) })
	p.awsCLI = func() string { return "/opt/aws" }
	p.awsRoles = func() []string { return []string{"dev", "prod"} }
	var clock atomic.Int64
	clock.Store(t0.UnixNano())
	p.now = func() time.Time { return time.Unix(0, clock.Load()).UTC() }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	p.Poll(ctx)
	idle(t, p, "call", "slack", "mic", "browser Dia")
	clock.Add(int64(callEvery))
	p.Poll(ctx) // the call is read again while the AWS check still runs
	idle(t, p, "call")
	if _, calls := src.count(); calls < 2 {
		t.Errorf("the call was read %d times while AWS was checked", calls)
	}
	if r := p.State().AWS.Roles; len(r) != 0 {
		t.Fatalf("roles before the check ended: %+v", r)
	}

	p.ask("aws") // Refresh("aws") after a sign-in, while the first check runs
	p.Poll(ctx)
	close(src.release)
	idle(t, p, "aws")
	if held, _ := src.count(); held != 4 {
		t.Errorf("a refresh asked for during a check runs once after it: %d role checks, want 4", held)
	}
	r := p.State().AWS.Roles
	if len(r) != 2 || !r[0].OK || r[1].OK || r[1].Err != "NO ACCESS" || kicks.Load() == 0 {
		t.Fatalf("roles after: %+v, kicks %d", r, kicks.Load())
	}
}

// A tick that lands while a slow read still runs leaves it alone: before ask, the first AWS check of every start ran
// twice (22 role checks for 11 roles), because a read that had never finished looked the same as one asked for.
func TestATickDuringASlowReadDoesNotRunItTwice(t *testing.T) {
	src := &slowSource{hold: "sts get-caller-identity", release: make(chan struct{})}
	p := New(&config.Config{Browser: "Dia", Tools: config.KnownTools}, src.run, nil, nil).Only("aws")
	p.awsCLI = func() string { return "/opt/aws" }
	p.awsRoles = func() []string { return []string{"dev", "prod"} }
	var clock atomic.Int64
	clock.Store(t0.UnixNano())
	p.now = func() time.Time { return time.Unix(0, clock.Load()).UTC() }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	p.Poll(ctx)
	for i := 0; i < 5; i++ { // five ticks while the first check runs
		clock.Add(int64(time.Second))
		p.Poll(ctx)
	}
	close(src.release)
	idle(t, p, "aws")
	if held, _ := src.count(); held != 2 {
		t.Errorf("one check of 2 roles, with ticks landing during it: %d role checks, want 2", held)
	}
}

// After a sign-in the role keys follow at once: the sign-in's end time moving later over roles that read SIGNED OUT
// reads them again, not at the next 10-minute read. A move over roles that all answered reads nothing.
func TestASignInReadsTheRolesAgain(t *testing.T) {
	var signedIn atomic.Bool
	var reads atomic.Int32
	run := func(ctx context.Context, name string, args ...string) ([]byte, error) {
		reads.Add(1)
		if !signedIn.Load() {
			return []byte("Error loading SSO Token: Token for my-sso does not exist"), errors.New("exit status 255")
		}
		return []byte("111111111111"), nil
	}
	p := New(&config.Config{Browser: "Dia", Tools: config.KnownTools}, run, nil, nil).Only("aws")
	p.awsCLI = func() string { return "/opt/aws" }
	p.awsRoles = func() []string { return []string{"dev", "prod"} }
	var until atomic.Int64
	until.Store(t0.Add(-time.Hour).UnixNano()) // the last sign-in ended an hour ago
	p.SetSignIn(func() time.Time { return time.Unix(0, until.Load()).UTC() })
	var clock atomic.Int64
	clock.Store(t0.UnixNano())
	p.now = func() time.Time { return time.Unix(0, clock.Load()).UTC() }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	p.Poll(ctx)
	idle(t, p, "aws")
	if r := p.State().AWS.Roles; len(r) != 2 || r[0].Err != "SIGNED OUT" || r[1].Err != "SIGNED OUT" {
		t.Fatalf("before the sign-in: %+v", r)
	}
	clock.Add(int64(time.Second))
	p.Poll(ctx) // nothing moved: no read
	idle(t, p, "aws")
	if n := reads.Load(); n != 2 {
		t.Fatalf("%d role checks before the sign-in, want 2", n)
	}

	signedIn.Store(true)
	until.Store(t0.Add(8 * time.Hour).UnixNano()) // the sign-in: the cache now ends 8 hours out
	clock.Add(int64(time.Second))
	p.Poll(ctx)
	idle(t, p, "aws")
	if r := p.State().AWS.Roles; len(r) != 2 || !r[0].OK || !r[1].OK {
		t.Fatalf("a second after the sign-in: %+v", r)
	}

	until.Store(t0.Add(9 * time.Hour).UnixNano()) // renewed again, every role answering: nothing to fix
	clock.Add(int64(time.Second))
	p.Poll(ctx)
	idle(t, p, "aws")
	if n := reads.Load(); n != 4 {
		t.Errorf("%d role checks in all, want 4 (2 before the sign-in, 2 after)", n)
	}
}

// The browser's tab read can wait on macOS's "control Dia?" question for its whole 8 seconds; the call is read on.
func TestASlowBrowserDoesNotHoldUpTheCall(t *testing.T) {
	src := &slowSource{hold: "osascript", release: make(chan struct{})}
	p := New(&config.Config{Browser: "Dia", Tools: config.KnownTools}, src.run, nil, nil).Only("browser", "call")
	var clock atomic.Int64
	clock.Store(t0.UnixNano())
	p.now = func() time.Time { return time.Unix(0, clock.Load()).UTC() }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for i := 0; i < 3; i++ {
		p.Poll(ctx)
		idle(t, p, "call")
		clock.Add(int64(callEvery))
	}
	if held, calls := src.count(); calls != 3 || held != 1 {
		t.Fatalf("while one tab read waited: %d call reads (want 3) and %d tab reads (want 1, never a second at once)", calls, held)
	}
	close(src.release)
	idle(t, p, "browser Dia")
}

// Only runs just the named reads: `deckd frame` must not script the browser or Zoom from a shell.
func TestOnlyRunsTheNamedReads(t *testing.T) {
	f := &fake{rules: []rule{{match: "lsappinfo", out: `"StatusLabel"={ "label"="3" }`}}}
	p := newPoller(f, "Dia").Only("slack")
	p.Poll(context.Background())
	idle(t, p, "slack")
	for _, c := range f.ran {
		if !strings.Contains(c, "lsappinfo") {
			t.Errorf("ran %q, which Only left out", c)
		}
	}
	if s := p.State().Slack; !s.Running || s.Mentions() != 3 {
		t.Fatalf("the read it kept: %+v", s)
	}
}

// A role read that gets no answer (CAN'T CHECK: often no network yet just after the Mac wakes, when the deck reads the
// roles again) is asked again 1, 2, 4 and 8 minutes later, not after 10: one read before the Wi-Fi came back showed
// CAN'T CHECK for 10 minutes. Once the roles answer, they are read every 10 minutes again.
func TestARoleThatCouldNotAnswerIsAskedAgainSoon(t *testing.T) {
	var online atomic.Bool
	var reads atomic.Int32
	run := func(ctx context.Context, name string, args ...string) ([]byte, error) {
		reads.Add(1)
		if !online.Load() {
			return []byte(`Could not connect to the endpoint URL: "https://sts.us-east-1.amazonaws.com/"`), errors.New("exit status 255")
		}
		return []byte("111111111111"), nil
	}
	p := New(&config.Config{Browser: "Dia", Tools: config.KnownTools}, run, nil, nil).Only("aws")
	p.awsCLI = func() string { return "/opt/aws" }
	p.awsRoles = func() []string { return []string{"dev"} }
	var clock atomic.Int64
	clock.Store(t0.UnixNano())
	p.now = func() time.Time { return time.Unix(0, clock.Load()).UTC() }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// readsBy polls every 30 seconds up to and including minute m and returns how many role reads ran in all.
	readsBy := func(m int) int32 {
		for !time.Unix(0, clock.Load()).After(t0.Add(time.Duration(m) * time.Minute)) {
			p.Poll(ctx)
			idle(t, p, "aws")
			clock.Add(int64(30 * time.Second))
		}
		return reads.Load()
	}
	if n := readsBy(15); n != 5 { // minutes 0, 1, 3, 7 and 15
		t.Fatalf("%d reads in 15 minutes offline, want 5", n)
	}
	if r := p.State().AWS.Roles; len(r) != 1 || r[0].Err != "CAN'T CHECK" {
		t.Fatalf("offline: %+v", r)
	}
	online.Store(true)
	if n := readsBy(24); n != 5 { // 10 minutes after the fifth miss
		t.Fatalf("%d reads by minute 24, want 5", n)
	}
	if n := readsBy(25); n != 6 {
		t.Fatalf("%d reads by minute 25, want 6", n)
	}
	if r := p.State().AWS.Roles; len(r) != 1 || !r[0].OK {
		t.Fatalf("online: %+v", r)
	}
	if n := readsBy(34); n != 6 { // answered: every 10 minutes again
		t.Fatalf("%d reads by minute 34, want 6", n)
	}
	if n := readsBy(35); n != 7 {
		t.Fatalf("%d reads by minute 35, want 7", n)
	}
}
