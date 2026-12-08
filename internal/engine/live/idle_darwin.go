package live

import (
	"context"
	"os/exec"
	"regexp"
	"strconv"
	"time"
)

var hidIdle = regexp.MustCompile(`"HIDIdleTime" = (\d+)`)
var locked = regexp.MustCompile(`"CGSSessionScreenIsLocked"=Yes|"kCGSSessionOnConsoleKey"=No`)

// Idle reports how long the keyboard and mouse have been idle, and whether the screen is locked (or the session is
// not on the console). Two ioreg reads, about 0.02 s each (observed 2026-12-07). An error reads as not idle and not
// locked, so a failed read never wakes or blanks the deck on its own.
func Idle(ctx context.Context) (time.Duration, bool) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var idle time.Duration
	if out, err := exec.CommandContext(ctx, "/usr/sbin/ioreg", "-c", "IOHIDSystem", "-r", "-k", "HIDIdleTime", "-d", "1").Output(); err == nil {
		if m := hidIdle.FindSubmatch(out); m != nil {
			if ns, err := strconv.ParseInt(string(m[1]), 10, 64); err == nil {
				idle = time.Duration(ns)
			}
		}
	}
	isLocked := false
	if out, err := exec.CommandContext(ctx, "/usr/sbin/ioreg", "-n", "Root", "-d1").Output(); err == nil {
		isLocked = locked.Match(out)
	}
	return idle, isLocked
}
