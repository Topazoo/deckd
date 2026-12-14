package actions

import (
	"context"

	"github.com/topazoo/deckd/internal/codexrecent"

	"github.com/topazoo/deckd/internal/layout"
)

func init() { Register("codex-recent", Handler{Effect: Go, Run: openRecentCodexThread}) }

func openRecentCodexThread(ctx context.Context, e *Env, a layout.Action) Result {
	ok, err := codexrecent.New(e.Cfg.CodexRecent).Eligible(ctx, a.ID)
	if err != nil {
		return Result{Word: "INDEX UNAVAILABLE"}
	}
	if !ok {
		return Result{Word: "NO CHAT"}
	}
	return openCodexURI(ctx, e, a.ID)
}

func openCodexURI(ctx context.Context, e *Env, id string) Result {
	// Bind the bundle as well as the scheme; a configured browser never receives these IDs.
	cmd := []string{open, "-b", "com.openai.codex", "codex://threads/" + id}
	if e.DryRun {
		return Result{OK: true, Word: "DRY RUN", Cmd: cmd}
	}
	if _, err := e.Run.Output(ctx, cmd[0], cmd[1:]...); err != nil {
		return Result{Word: "NO APP", Cmd: cmd}
	}
	return Result{OK: true, Word: "REQUEST SENT", Cmd: cmd}
}
