package actions

import (
	"context"
	"strings"
	"testing"

	"github.com/topazoo/deckd/internal/layout"
)

func TestDockerDesktopLauncherAndRefreshAreFixed(t *testing.T) {
	e, calls := testEnv(t)
	ctx := context.Background()
	a := layout.Action{Kind: "docker-desktop", Text: "rm -f", ID: "other", URL: "https://example.test"}
	e.DryRun = true
	if r := e.Perform(ctx, a, false); !r.OK || len(*calls) > 0 {
		t.Fatal(r)
	}
	e.DryRun = false
	if r := e.Perform(ctx, a, false); !r.OK || r.Word != "REQUEST SENT" || len(*calls) != 1 || (*calls)[0].name != open || strings.Join((*calls)[0].args, " ") != "-b com.docker.docker" {
		t.Fatal(r, *calls)
	}
	a.Kind = "docker-refresh"
	if r := e.Perform(ctx, a, false); r.OK {
		t.Fatal("missing Docker reader", r)
	}
	n := 0
	e.DockerRefresh = func() { n++ }
	if r := e.Perform(ctx, a, false); !r.OK || n != 1 || len(*calls) != 1 || EffectOf(a.Kind) != Look {
		t.Fatal(r, n, *calls)
	}
}
