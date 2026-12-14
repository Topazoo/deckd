// Package dockerview lists local Docker Desktop containers. No connection to
// a selected or remote Docker context, and no inspect, logs or write commands.
package dockerview

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	Key      = "consoledocker"
	cli      = "/Applications/Docker.app/Contents/Resources/bin/docker"
	format   = `{"id":{{json .ID}},"name":{{json .Names}},"state":{{json .State}},"status":{{json .Status}},"ports":{{json .Ports}}}`
	interval = 15 * time.Second
)

type Port struct {
	Host, Target, Protocol string
	Loopback               string // a locally usable address for a wildcard or loopback bind
}

type Container struct {
	ID, Name, State, Health string
	ExitCode                string
	Ports                   []Port
}

func (c Container) Fault() bool {
	return c.State == "dead" || c.State == "restarting" || c.Health == "unhealthy" ||
		c.State == "exited" && c.ExitCode != "" && c.ExitCode != "0"
}

// LogsCommand is text for the clipboard only. Bind to the same socket and
// immutable ID even if the container name is reused or a remote context is set.
func (c Container) LogsCommand() string {
	if !validID.MatchString(c.ID) {
		return ""
	}
	return cli + ` --host "unix://$HOME/.docker/run/docker.sock" logs --tail 100 ` + c.ID
}

type Snapshot struct {
	At     time.Time
	Rows   []Container
	Status string
}

func (v Snapshot) Current(now time.Time) bool {
	return v.Status == "" && !v.At.IsZero() && !v.At.After(now) && now.Sub(v.At) <= 3*interval
}

var (
	validID   = regexp.MustCompile(`^[0-9a-f]{64}$`)
	validName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,254}$`)
	exitCode  = regexp.MustCompile(`^Exited \(([0-9]+)\)`)
	published = regexp.MustCompile(`^([0-9.]+|\[[0-9a-fA-F:]+\]):([0-9]{1,5})->([0-9]{1,5})/(tcp|udp|sctp)$`)
)

func ports(raw string) []Port {
	var out []Port
	for _, part := range strings.Split(raw, ",") {
		m := published.FindStringSubmatch(strings.TrimSpace(part))
		if m == nil {
			continue
		} // exposed only, or not a single published port
		host, _ := strconv.Atoi(m[2])
		target, _ := strconv.Atoi(m[3])
		if host == 0 || host > 65535 || target == 0 || target > 65535 {
			continue
		}
		p := Port{Host: m[2], Target: m[3], Protocol: m[4]}
		switch m[1] {
		case "127.0.0.1", "0.0.0.0":
			p.Loopback = "127.0.0.1:" + p.Host
		case "[::]", "[::1]":
			p.Loopback = "[::1]:" + p.Host
		}
		// Docker prints one binding per address family. A dual-stack
		// publication is a single choice on the deck.
		i := slices.IndexFunc(out, func(x Port) bool { return p.Host == x.Host && p.Target == x.Target && p.Protocol == x.Protocol })
		if i < 0 {
			out = append(out, p)
		} else if out[i].Loopback == "" || m[1] == "0.0.0.0" || m[1] == "127.0.0.1" {
			out[i] = p
		}
	}
	return out
}

func parse(data []byte) Snapshot {
	var v Snapshot
	seen := map[string]bool{}
	for line := range bytes.Lines(data) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var raw struct{ ID, Name, State, Status, Ports string }
		if json.Unmarshal(line, &raw) != nil || !validID.MatchString(raw.ID) || !validName.MatchString(raw.Name) || seen[raw.ID] {
			return Snapshot{Status: "Bad listing"}
		}
		seen[raw.ID] = true
		c := Container{ID: raw.ID, Name: raw.Name, State: raw.State, Ports: ports(raw.Ports)}
		switch c.State {
		case "running":
			switch {
			case strings.HasSuffix(raw.Status, "(healthy)"):
				c.Health = "healthy"
			case strings.HasSuffix(raw.Status, "(unhealthy)"):
				c.Health = "unhealthy"
			case strings.HasSuffix(raw.Status, "(health: starting)"):
				c.Health = "starting"
			}
		case "exited":
			if m := exitCode.FindStringSubmatch(raw.Status); m != nil {
				c.ExitCode = m[1]
			}
		case "created", "restarting", "removing", "paused", "dead":
		default:
			return Snapshot{Status: "Bad listing"}
		}
		v.Rows = append(v.Rows, c)
	}
	slices.SortFunc(v.Rows, func(a, b Container) int {
		if a.Fault() != b.Fault() {
			if a.Fault() {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	return v
}

func listCommand(ctx context.Context, socket string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, cli, "--host", "unix://"+socket, "ps", "-a", "--no-trunc", "--format", format) // #nosec G204 -- fixed local CLI, socket and format
	// Ignore DOCKER_CONTEXT, DOCKER_HOST, credentials and user CLI plugins.
	cmd.Env = []string{"HOME=/var/empty", "DOCKER_CONFIG=/var/empty", "PATH=/usr/bin:/bin"}
	return cmd
}

func read(ctx context.Context) Snapshot {
	if _, err := os.Stat(cli); err != nil {
		return Snapshot{Status: "No Desktop"}
	}
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		return Snapshot{Status: "No socket"}
	}
	socket := filepath.Join(home, ".docker", "run", "docker.sock")
	if st, err := os.Lstat(socket); err != nil || st.Mode()&os.ModeSocket == 0 {
		return Snapshot{Status: "No socket"}
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	data, err := listCommand(ctx, socket).Output()
	if err != nil {
		return Snapshot{Status: "Unavailable"}
	}
	return parse(data)
}

type Source struct {
	mu   sync.RWMutex
	snap Snapshot
	wake chan struct{}
}

func Start(ctx context.Context, quiet func() bool, kick func()) *Source {
	s := &Source{wake: make(chan struct{}, 1)}
	go s.run(ctx, quiet, kick, read)
	return s
}

func (s *Source) run(ctx context.Context, quiet func() bool, kick func(), get func(context.Context) Snapshot) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	var next time.Time
	for ctx.Err() == nil {
		now := time.Now().Round(0)
		if quiet != nil && quiet() {
			next = time.Time{}
		} else if !now.Before(next) {
			v := get(ctx)
			if ctx.Err() != nil {
				return
			}
			v.At = time.Now().Round(0)
			next = v.At.Add(interval)
			s.mu.Lock()
			s.snap = v
			s.mu.Unlock()
			if kick != nil {
				kick()
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.wake:
			next = time.Time{}
		}
	}
}

func (s *Source) Refresh() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Source) Values() map[string]any {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	v := s.snap
	s.mu.RUnlock()
	v.Rows = slices.Clone(v.Rows)
	for i := range v.Rows {
		v.Rows[i].Ports = slices.Clone(v.Rows[i].Ports)
	}
	return map[string]any{Key: v}
}
