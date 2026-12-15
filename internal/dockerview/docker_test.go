package dockerview

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func listing(hex, name, state, status, ports string) string {
	return fmt.Sprintf(`{"id":%q,"name":%q,"state":%q,"status":%q,"ports":%q}`, strings.Repeat(hex, 64), name, state, status, ports) + "\n"
}

func TestOnlyLocalPSAndRequiredFields(t *testing.T) {
	t.Setenv("DOCKER_HOST", "tcp://remote.invalid")
	t.Setenv("DOCKER_CONTEXT", "remote")
	t.Setenv("DOCKER_CONFIG", "/private/config")
	cmd := listCommand(context.Background(), "/home/user/.docker/run/docker.sock")
	want := []string{cli, "--host", "unix:///home/user/.docker/run/docker.sock", "ps", "-a", "--no-trunc", "--format", format}
	if !slices.Equal(cmd.Args, want) || !slices.Equal(cmd.Env, []string{"HOME=/var/empty", "DOCKER_CONFIG=/var/empty", "PATH=/usr/bin:/bin"}) {
		t.Fatalf("unexpected command: %s %v", cmd, cmd.Env)
	}
	if strings.Contains(format, "json .}}") || strings.Contains(format, ".Command") || strings.Contains(format, ".Labels") {
		t.Fatal("excess fields")
	}
}

func TestStatesAndPortMappings(t *testing.T) {
	v := parse([]byte(listing("a", "db-a", "running", "Up 3 hours", "127.0.0.1:5451->5432/tcp, 8080/tcp") +
		listing("b", "db-b", "running", "Up 1 day (healthy)", "0.0.0.0:5432->5432/tcp, [::]:5432->5432/tcp") +
		listing("c", "db-c", "running", "Up 10 minutes (unhealthy)", "[::1]:123->77/udp") +
		listing("d", "db-d", "exited", "Exited (0) 2 minutes ago", "") +
		listing("e", "db-e", "exited", "Exited (137) 3 seconds ago", "") +
		listing("f", "db-f", "running", "Up 1 second (health: starting)", "")))
	if v.Status != "" || len(v.Rows) != 6 {
		t.Fatalf("listing %+v", v)
	}
	c, e, a, b, d, f := v.Rows[0], v.Rows[1], v.Rows[2], v.Rows[3], v.Rows[4], v.Rows[5]
	if c.Health != "unhealthy" || !c.Fault() || !e.Fault() || e.ExitCode != "137" || d.Fault() || a.Health != "" || b.Health != "healthy" || f.Health != "starting" {
		t.Fatal("health or fault handling", v)
	}
	if len(a.Ports) != 1 || a.Ports[0] != (Port{"5451", "5432", "tcp", "127.0.0.1:5451"}) || len(b.Ports) != 1 || b.Ports[0].Loopback != "127.0.0.1:5432" || c.Ports[0].Loopback != "[::1]:123" {
		t.Fatal("port bindings", v)
	}
	if got := ports("0.0.0.0:99999->5432/tcp, 127.0.0.1:0->5432/tcp, 5432/tcp"); len(got) != 0 {
		t.Fatal(got)
	}
	if cmd := a.LogsCommand(); !strings.HasSuffix(cmd, "logs --tail 100 "+a.ID) || !strings.Contains(cmd, "unix://$HOME/.docker/run/docker.sock") {
		t.Fatal(cmd)
	}
}

func TestBadOrMissingDataCannotReportHealthy(t *testing.T) {
	valid := listing("a", "db", "running", "Up 9 hours", "")
	for _, s := range []string{valid + "oops", valid + valid, listing("g", "bad-id", "running", "", ""), listing("a", "unsafe; x", "running", "", ""), listing("a", "one", "unknown", "", "")} {
		if v := parse([]byte(s)); v.Status == "" || len(v.Rows) > 0 {
			t.Fatalf("accepted %+v", v)
		}
	}
	if cmd := (Container{ID: "x; data"}).LogsCommand(); cmd != "" {
		t.Fatal(cmd)
	}
	now := time.Now()
	for _, v := range []Snapshot{{}, {At: now.Add(-time.Minute)}, {At: now.Add(time.Second)}, {At: now, Status: "Unavailable"}} {
		if v.Current(now) {
			t.Fatalf("false current %+v", v)
		}
	}
	if v := parse(nil); len(v.Rows) != 0 || v.Status != "" {
		t.Fatal("empty engine should be valid")
	}
}

func TestRefreshAndSnapshotOwnership(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := &Source{wake: make(chan struct{}, 1)}
	kick := make(chan struct{}, 2)
	go s.run(ctx, nil, func() { kick <- struct{}{} }, func(context.Context) Snapshot {
		return parse([]byte(listing("a", "db", "running", "Up 3 hours", "127.0.0.1:5451->5432/tcp")))
	})
	for i := range 2 {
		if i == 1 {
			s.Refresh()
		}
		select {
		case <-kick:
		case <-time.After(time.Second):
			t.Fatal("no update")
		}
		v := s.Values()[Key].(Snapshot)
		v.Rows[0].Ports[0].Host = "changed"
		if s.Values()[Key].(Snapshot).Rows[0].Ports[0].Host != "5451" {
			t.Fatal("borrowed mutable ports")
		}
	}
}

// A real read never reports private names or IDs in the test output.
func TestDockerDesktopLiveReadOnly(t *testing.T) {
	if os.Getenv("DECKD_DOCKER_LIVE") != "1" {
		t.Skip("opt in to read the Docker Desktop Unix socket")
	}
	v := read(context.Background())
	if v.Status != "" {
		t.Fatal(v.Status)
	}
	running, healthy, published := 0, 0, 0
	for _, c := range v.Rows {
		if c.State == "running" {
			running++
		}
		if c.Health == "healthy" {
			healthy++
		}
		if len(c.Ports) > 0 {
			published++
		}
	}
	t.Logf("%d total, %d running, %d healthy, %d publishing", len(v.Rows), running, healthy, published)
}
