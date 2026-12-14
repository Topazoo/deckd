package app

import (
	"context"
	"github.com/topazoo/deckd/internal/actions"
	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/codexrecent"
	"github.com/topazoo/deckd/internal/codexusage"
	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/dockerview"
	"github.com/topazoo/deckd/internal/layout"
	"github.com/topazoo/deckd/internal/logissues"
	"github.com/topazoo/deckd/internal/prinbox"
	"github.com/topazoo/deckd/internal/render"
	"maps"
)

// Keep the additional local observations off both the device and the animation loops.
func startConsole(ctx context.Context, cfg *config.Config, env *actions.Env, quiet func() bool, kick func()) func() map[string]any {
	if !cfg.Console {
		return func() map[string]any { return nil }
	}
	render.LoadBrowserIcons(append(apps.TabBrowsers(cfg.TabBrowsers()), "Docker"))
	docker := dockerview.Start(ctx, quiet, kick)
	if env != nil {
		env.DockerRefresh = docker.Refresh
	}
	inbox := prinbox.Start(ctx, quiet, kick)
	logs := logissues.New(layout.ReceiptsPath)
	recent := codexrecent.New(cfg.CodexRecent)
	usage := codexusage.New(cfg.CodexUsage)
	go logs.Run(ctx, kick)
	go recent.Run(ctx, kick)
	go usage.Run(ctx, kick)
	inputs := func() map[string]any {
		ext := inbox.Values()
		maps.Copy(ext, docker.Values())
		if env != nil {
			ext[layout.MacroStateKey] = env.MacroState()
		}
		return ext
	}
	if env != nil {
		env.MacroInputs = inputs
	}
	return func() map[string]any {
		ext := logs.Add(inputs())
		recent.Add(ext)
		return usage.Add(ext)
	}
}
