package actions

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/layout"
)

// fakeProcs is the process table the keep-awake tests see: which pids live and what program each one is.
type fakeProcs struct {
	next    int
	comm    map[int]string
	signals []string
}

func (f *fakeProcs) runner() Runner {
	return Runner{
		Output: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			if name != "/bin/ps" || len(args) != 4 || args[0] != "-p" || args[2] != "-o" || args[3] != "comm=" {
				return nil, errors.New("unexpected command " + name)
			}
			pid, _ := strconv.Atoi(args[1])
			if c, ok := f.comm[pid]; ok {
				return []byte(c + "\n"), nil
			}
			return nil, errors.New("no such process")
		},
		Start: func(name string, args ...string) (int, error) {
			f.next++
			f.comm[f.next] = name
			return f.next, nil
		},
		Signal: func(pid int, sig syscall.Signal) error {
			if _, ok := f.comm[pid]; !ok {
				return syscall.ESRCH
			}
			if sig != 0 {
				f.signals = append(f.signals, strconv.Itoa(pid)+":"+strconv.Itoa(int(sig)))
				delete(f.comm, pid)
			}
			return nil
		},
	}
}

func TestKeepAwakeCanBeSeenAndStopped(t *testing.T) {
	now := time.Date(2026, 12, 8, 16, 0, 0, 0, time.Local)
	procs := &fakeProcs{next: 900, comm: map[int]string{}}
	path := filepath.Join(t.TempDir(), "awake.json")
	env := func() *Env {
		return &Env{Receipts: NewReceipts(filepath.Join(filepath.Dir(path), "receipts.jsonl")), Run: procs.runner(),
			Now: func() time.Time { return now }, AwakePath: path}
	}
	e := env()
	if !e.AwakeUntil(now).IsZero() {
		t.Fatal("awake before anything started")
	}
	if out := e.Perform(context.Background(), layout.Action{Kind: "awake", Hours: 8}, true); !out.OK || out.Word != "AWAKE 8H" {
		t.Fatalf("start: %+v", out)
	}
	if got := e.AwakeUntil(now); !got.Equal(now.Add(8 * time.Hour)) {
		t.Fatalf("awake until %v, want 8 hours on", got)
	}
	// A second hold replaces the timer: one caffeinate at a time.
	if out := e.Perform(context.Background(), layout.Action{Kind: "awake", Hours: 4}, true); !out.OK {
		t.Fatalf("restart: %+v", out)
	}
	if len(procs.signals) != 1 || procs.signals[0] != "901:15" || len(procs.comm) != 1 {
		t.Fatalf("the first caffeinate was not replaced: signals %v, running %v", procs.signals, procs.comm)
	}
	// A restarted deck reads the file and still knows, and can stop it.
	e2 := env()
	if got := e2.AwakeUntil(now); !got.Equal(now.Add(4 * time.Hour)) {
		t.Fatalf("a restarted deck lost the timer: %v", got)
	}
	if out := e2.Perform(context.Background(), layout.Action{Kind: "awakeStop"}, true); !out.OK || out.Word != "AWAKE OFF" {
		t.Fatalf("stop: %+v", out)
	}
	if !e2.AwakeUntil(now).IsZero() || len(procs.comm) != 0 {
		t.Fatalf("still awake after the stop: %v", procs.comm)
	}
	if out := e2.Perform(context.Background(), layout.Action{Kind: "awakeStop"}, true); !out.OK || out.Word != "ALREADY OFF" {
		t.Fatalf("second stop: %+v", out)
	}
}

// A process id is reused once its process ends: the deck never adopts or stops a process that is not caffeinate.
func TestKeepAwakeNeverStopsAnotherProgram(t *testing.T) {
	now := time.Date(2026, 12, 8, 16, 0, 0, 0, time.Local)
	procs := &fakeProcs{next: 900, comm: map[int]string{}}
	path := filepath.Join(t.TempDir(), "awake.json")
	e := &Env{Receipts: NewReceipts(filepath.Join(filepath.Dir(path), "receipts.jsonl")), Run: procs.runner(),
		Now: func() time.Time { return now }, AwakePath: path}
	e.Perform(context.Background(), layout.Action{Kind: "awake", Hours: 8}, true)
	procs.comm[901] = "/Applications/Safari.app/Contents/MacOS/Safari" // caffeinate ended; its pid went to another program
	e2 := &Env{Receipts: e.Receipts, Run: procs.runner(), Now: func() time.Time { return now }, AwakePath: path}
	if !e2.AwakeUntil(now).IsZero() {
		t.Fatal("adopted a process that is not caffeinate")
	}
	if out := e2.Perform(context.Background(), layout.Action{Kind: "awakeStop"}, true); out.Word != "ALREADY OFF" || len(procs.signals) != 0 {
		t.Fatalf("signalled another program: %+v, %v", out, procs.signals)
	}
}

// The AWS CLI's answers: an ended session against one it could not reach (words as the CLI prints them).
func TestSSOEndedReadsTheCLI(t *testing.T) {
	ended := []string{
		"Error when retrieving token from sso: Token has expired and refresh failed",
		"The SSO session associated with this profile has expired or is otherwise invalid. To refresh this SSO session run aws sso login with the corresponding profile.",
	}
	unknown := []string{
		"Could not connect to the endpoint URL: \"https://sts.eu-west-1.amazonaws.com/\"",
		"Connect timeout on endpoint URL",
	}
	for _, s := range ended {
		if !ssoEnded(s) {
			t.Errorf("read as could-not-tell: %q", s)
		}
	}
	for _, s := range unknown {
		if ssoEnded(s) {
			t.Errorf("read as an ended session: %q", s)
		}
	}
}
