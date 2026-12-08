package live

import (
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestProcsSeesThisProcessAndItsTty(t *testing.T) {
	ps, err := Procs()
	if err != nil {
		t.Fatal(err)
	}
	me, ok := ps[os.Getpid()]
	if !ok || me.Comm == "" || me.Started.IsZero() || time.Since(me.Started) > time.Hour {
		t.Fatalf("this process: %+v (ok=%v), %d procs", me, ok, len(ps))
	}
	if me.PPid != os.Getppid() {
		t.Fatalf("ppid %d, want %d", me.PPid, os.Getppid())
	}
}

func TestSigningIsMatchedByNameAndWalkedToItsSession(t *testing.T) {
	ps := map[int]Proc{
		100: {Pid: 100, PPid: 1, Comm: "claude"},
		200: {Pid: 200, PPid: 100, Comm: "zsh"},
		300: {Pid: 300, PPid: 200, Comm: "git"},
		400: {Pid: 400, PPid: 300, Comm: "op-ssh-sign", Started: time.Unix(1000, 0)},
		500: {Pid: 500, PPid: 1, Comm: "grep"}, // a command line naming op-ssh-sign is not a prompt
	}
	got := FindSigning(ps, map[int]string{100: "sess-1"})
	if len(got) != 1 || got[0].Pid != 400 || got[0].Session != "sess-1" {
		t.Fatalf("%+v", got)
	}
}

func TestProcWatchReportsAnExit(t *testing.T) {
	w, err := NewProcWatch()
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	cmd := exec.Command("/bin/sh", "-c", "read x")
	stdin, _ := cmd.StdinPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	w.Add(pid)
	start := time.Now()
	stdin.Close() // the shell reads end of input and exits
	go cmd.Wait()
	select {
	case got := <-w.Exits:
		if got != pid {
			t.Fatalf("exit of %d, want %d", got, pid)
		}
		t.Logf("exit reported %v after the process ended", time.Since(start))
	case <-time.After(5 * time.Second):
		t.Fatal("no exit reported")
	}
	w.Add(999999) // no such process: reported as exited at once
	select {
	case got := <-w.Exits:
		if got != 999999 {
			t.Fatalf("got %d", got)
		}
	case <-time.After(time.Second):
		t.Fatal("a missing pid was not reported")
	}
}
