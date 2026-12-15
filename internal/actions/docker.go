package actions

import (
	"context"

	"github.com/topazoo/deckd/internal/layout"
)

func init() {
	Register("docker-desktop", Handler{Effect: Go, Run: openDocker})
	Register("docker-refresh", Handler{Effect: Look, Run: refreshDocker})
}

func openDocker(ctx context.Context, e *Env, _ layout.Action) Result {
	cmd := []string{open, "-b", "com.docker.docker"}
	if e.DryRun {
		return Result{OK: true, Word: "DRY RUN", Cmd: cmd}
	}
	if _, err := e.Run.Output(ctx, cmd[0], cmd[1:]...); err != nil {
		return Result{Word: "NO APP", Cmd: cmd}
	}
	return Result{OK: true, Word: "REQUEST SENT", Cmd: cmd}
}

func refreshDocker(_ context.Context, e *Env, _ layout.Action) Result {
	if e.DockerRefresh == nil {
		return Result{Word: "NO READER"}
	}
	e.DockerRefresh()
	return Result{OK: true, Word: "REFRESHING"}
}
