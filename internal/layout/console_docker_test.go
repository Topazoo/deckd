package layout

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/dockerview"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/render"
)

func dockerTestInput(t *testing.T) Input {
	t.Helper()
	in := inp(t, snapOf(), NewMemory())
	in.Cfg.Console = true
	in.View = View{Name: dockerview.Key}
	v := dockerview.Snapshot{At: in.Now}
	for i, name := range []string{"project-pg", "project-pg-new-tab", "project-pg-plan", "project-pg-actors", "project-pg-build", "project-pg-final", "service-events-compose-postgres-db-1"} {
		port := itoa(5400 + i)
		c := dockerview.Container{ID: fmt.Sprintf("%064x", i+1), Name: name, State: "running", Ports: []dockerview.Port{{Host: port, Target: "5432", Protocol: "tcp", Loopback: "127.0.0.1:" + port}}}
		if i == 6 {
			c.Health = "healthy"
		}
		v.Rows = append(v.Rows, c)
	}
	in.Ext = map[string]any{dockerview.Key: v}
	return in
}

func TestDockerContainerPageAndCopyOnlyDetails(t *testing.T) {
	in := dockerTestInput(t)
	if k := dockerOverview(in); k.Face.State != "7 running" || k.Tap.View != "consoledocker" {
		t.Fatalf("overview %+v", k)
	}
	keys := Layout(in)
	for i, k := range keys {
		if k.Face.Kind == face.Blank {
			t.Fatalf("blank %d", i)
		}
		if _, over := render.Draw(k.Face); len(over) > 0 {
			t.Fatalf("%s overflows %+v", k.Ident, over)
		}
	}
	if keys[5].Face.Name != "project pg" || keys[6].Face.Name != "new tab" || keys[6].Face.Badge != "5401" || keys[11].Face.State != "Healthy" || keys[13].Face.State != "1 of 7" {
		t.Fatalf("wrong worktrees: %+v", keys[5:14])
	}
	in.View.ID = keys[6].Tap.ID
	_, _, items := dockerPage(in)
	copies := map[string]string{}
	for _, k := range items {
		if k.Hold != nil {
			t.Fatal("mutating hold")
		}
		if k.Tap == nil {
			continue
		}
		switch k.Tap.Kind {
		case "copy":
			copies[k.Face.Name] = k.Tap.Text
		case "docker-refresh", "docker-desktop":
		default:
			t.Fatal("unexpected action", k.Tap)
		}
	}
	if copies["Copy port"] != "5401" || copies["Copy local"] != "127.0.0.1:5401" || copies["Copy name"] != "project-pg-new-tab" || copies["Copy ID"] != in.View.ID || !strings.HasSuffix(copies["Logs command"], " logs --tail 100 "+in.View.ID) {
		t.Fatal(copies)
	}
}

func TestDockerGoneStaleOrUnavailableDoesNotOfferObsoleteActions(t *testing.T) {
	in := dockerTestInput(t)
	v := in.Ext[dockerview.Key].(dockerview.Snapshot)
	v.Rows[0].Health = "unhealthy"
	in.Ext[dockerview.Key] = v
	if k := dockerOverview(in); k.Face.State != "1 fault" || k.Face.Lane != face.Stall {
		t.Fatalf("fault %+v", k)
	}
	in.View.ID = "gone"
	if _, state, _ := dockerPage(in); state != "Gone" {
		t.Fatal(state)
	}
	in.View.ID = v.Rows[0].ID
	for _, snap := range []dockerview.Snapshot{{}, {At: in.Now.Add(-time.Minute), Rows: v.Rows}, {At: in.Now, Rows: v.Rows, Status: "Unavailable"}} {
		in.Ext[dockerview.Key] = snap
		if k := dockerOverview(in); k.Face.Lane == face.Stall || strings.Contains(k.Face.State, "running") {
			t.Fatalf("stale overview %+v", k)
		}
		_, _, items := dockerPage(in)
		for _, k := range items {
			if k.Tap != nil && k.Tap.Kind == "copy" {
				t.Fatal("stale item", k.Tap)
			}
		}
	}
}
