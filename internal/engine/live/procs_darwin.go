package live

import (
	"fmt"
	"time"

	"golang.org/x/sys/unix"
)

// Proc is one process from the kernel's process table.
type Proc struct {
	Pid, PPid int
	Comm      string
	Tty       string // "ttys003", or "" when it has no terminal
	Started   time.Time
}

// ttyMajor is the device major number of macOS pseudo terminals (/dev/ttys000 is 0x10000000).
const ttyMajor = 16

// Procs reads the process table in-process (sysctl kern.proc.all): no ps or pgrep to start, about a millisecond.
func Procs() (map[int]Proc, error) {
	kps, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil, err
	}
	out := make(map[int]Proc, len(kps))
	for i := range kps {
		k := &kps[i]
		p := Proc{Pid: int(k.Proc.P_pid), PPid: int(k.Eproc.Ppid), Comm: cstr(k.Proc.P_comm[:]),
			Started: time.Unix(int64(k.Proc.P_starttime.Sec), int64(k.Proc.P_starttime.Usec)*1000)}
		if d := uint32(k.Eproc.Tdev); k.Eproc.Tdev != -1 && d>>24 == ttyMajor { // #nosec G115 -- a dev_t read as unsigned to take its major number; -1 is checked
			p.Tty = fmt.Sprintf("ttys%03d", d&0xffffff)
		}
		out[p.Pid] = p
	}
	return out, nil
}

func cstr(b []byte) string {
	for i, c := range b {
		if c == 0 {
			return string(b[:i])
		}
	}
	return string(b)
}

// Signing is a 1Password signing prompt that is open: op-ssh-sign runs while git waits on it, and the prompt gives up
// after about 60 seconds. Session is the Claude Code session whose process tree started it, when one did.
type Signing struct {
	Pid       int       `json:"pid"`
	Started   time.Time `json:"-"`
	StartedMs int64     `json:"startedAt"`
	Session   string    `json:"session,omitempty"`
}

// FindSigning returns the open signing prompts, matched by exact process name (the JavaScript engine's
// "pgrep -f op-ssh-sign" also matched any command line that mentioned the name). sessionOfPid maps a Claude Code pid
// to its session id.
func FindSigning(ps map[int]Proc, sessionOfPid map[int]string) []Signing {
	var out []Signing
	for _, p := range ps {
		if p.Comm != "op-ssh-sign" {
			continue
		}
		s := Signing{Pid: p.Pid, Started: p.Started, StartedMs: p.Started.UnixMilli()}
		// Walk up the parents to a Claude Code session, at most 32 steps.
		for cur, i := p.PPid, 0; cur > 1 && i < 32; i++ {
			if id, ok := sessionOfPid[cur]; ok {
				s.Session = id
				break
			}
			cur = ps[cur].PPid
		}
		out = append(out, s)
	}
	return out
}
