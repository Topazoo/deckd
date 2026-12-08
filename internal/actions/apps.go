package actions

import (
	"context"
	"strings"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/layout"
)

// The desktop apps' actions. A call control flips something you can see and flip back with the same press (mute,
// camera, hand), so it is a Go like bringing a window forward; leaving a call ends something, so it is a Do and
// needs a hold.
func init() {
	Register("tab", Handler{Effect: Go, Run: focusTab})
	Register("slack", Handler{Effect: Go, Run: openSlack})
	Register("call", Handler{Effect: Go, Run: callControl})
	Register("callfront", Handler{Effect: Go, Run: callFront})
	Register("leave", Handler{Effect: Do, Run: leaveCall})
	Register("settings", Handler{Effect: Go, Run: openSettings})
}

// refusedLines says what to turn on when macOS or the app refused, in words for the key.
func refusedLines(word string) []string {
	switch word {
	case "ALLOW":
		return []string{"MACOS SAID NO.", "ALLOW STREAM DECK", "IN AUTOMATION"}
	case "ACCESSIBILITY":
		return []string{"NEEDS ACCESS.", "ADD STREAM DECK", "TO ACCESSIBILITY"}
	}
	return nil
}

// focusTab brings a browser tab forward. a.ID is "<window id>/<tab id>".
func focusTab(ctx context.Context, e *Env, a layout.Action) Result {
	w, t, ok := strings.Cut(a.ID, "/")
	if !ok || !apps.ValidTabID(w) || !apps.ValidTabID(t) {
		return Result{Word: "NO TAB"}
	}
	cmd := []string{osascript, "(focus " + e.Cfg.Browser + " tab " + a.ID + ")"}
	if e.DryRun {
		return Result{OK: true, Word: "DRY RUN", Cmd: cmd}
	}
	if err := apps.FocusTab(ctx, e.Run.Output, e.Cfg.Browser, w, t); err != nil {
		return Result{Word: "NO TAB", Lines: refusedLines(err.Error()), Cmd: cmd, Out: err.Error()}
	}
	if e.Apps != nil {
		e.Apps.Refresh("browser")
	}
	return Result{OK: true, Cmd: cmd}
}

// openSlack opens a channel in the Slack app. a.ID is the channel id; the workspace comes from the settings. With no
// channel (the Slack page's OPEN SLACK key) it opens the workspace.
func openSlack(ctx context.Context, e *Env, a layout.Action) Result {
	u := config.SlackChannelURL(e.Cfg.Slack.Team, a.ID)
	if a.ID == "" {
		u = config.SlackOpenURL(e.Cfg.Slack.Team)
	}
	if u == "" {
		return Result{Word: "NO CHANNEL"}
	}
	cmd := []string{open, u}
	if e.DryRun {
		return Result{OK: true, Word: "DRY RUN", Cmd: cmd}
	}
	if out, err := e.Run.Output(ctx, open, u); err != nil {
		return Result{Word: "FAILED", Cmd: cmd, Out: string(out)}
	}
	return Result{OK: true, Cmd: cmd}
}

// callControl flips a call's mic, camera or hand. a.Text names it.
func callControl(ctx context.Context, e *Env, a layout.Action) Result {
	ctl := apps.Control(a.Text)
	if ctl != apps.Mic && ctl != apps.Cam && ctl != apps.Hand {
		return Result{Word: "NO CONTROL"}
	}
	return pressCall(ctx, e, ctl)
}

func leaveCall(ctx context.Context, e *Env, a layout.Action) Result {
	return pressCall(ctx, e, apps.Leave)
}

func pressCall(ctx context.Context, e *Env, ctl apps.Control) Result {
	cmd := []string{"(call " + string(ctl) + ")"}
	if e.Apps == nil {
		return Result{Word: "NO CALL", Cmd: cmd}
	}
	if e.DryRun {
		return Result{OK: true, Word: "DRY RUN", Cmd: cmd}
	}
	if err := e.Apps.Press(ctx, ctl); err != nil {
		return Result{Word: err.Error(), Lines: refusedLines(err.Error()), Cmd: cmd, Out: err.Error()}
	}
	return Result{OK: true, Cmd: cmd}
}

// callFront brings the call forward: the meeting's browser tab, or Zoom.
func callFront(ctx context.Context, e *Env, a layout.Action) Result {
	if e.Apps == nil {
		return Result{Word: "NO CALL"}
	}
	c := e.Apps.State().Call
	switch c.App {
	case "meet", "teams":
		t, ok := e.Apps.CallTab()
		if !ok {
			return Result{Word: "NO TAB"}
		}
		return focusTab(ctx, e, layout.Action{ID: t.Window + "/" + t.ID})
	case "zoom":
		cmd := []string{open, "-a", "zoom.us"}
		if e.DryRun {
			return Result{OK: true, Word: "DRY RUN", Cmd: cmd}
		}
		if out, err := e.Run.Output(ctx, open, "-a", "zoom.us"); err != nil {
			return Result{Word: "FAILED", Cmd: cmd, Out: string(out)}
		}
		return Result{OK: true, Cmd: cmd}
	}
	return Result{Word: "NO CALL"}
}

// settingsPanes are the System Settings panes a key may open, by name: the ones the deck asks you to allow it in.
var settingsPanes = map[string]string{
	"accessibility": "x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility",
	"automation":    "x-apple.systempreferences:com.apple.preference.security?Privacy_Automation",
}

func openSettings(ctx context.Context, e *Env, a layout.Action) Result {
	u, ok := settingsPanes[a.Text]
	if !ok {
		return Result{Word: "NO PANE"}
	}
	cmd := []string{open, u}
	if e.DryRun {
		return Result{OK: true, Word: "DRY RUN", Cmd: cmd}
	}
	if out, err := e.Run.Output(ctx, open, u); err != nil {
		return Result{Word: "FAILED", Cmd: cmd, Out: string(out)}
	}
	return Result{OK: true, Cmd: cmd}
}

// openTab focuses a browser tab that already shows u, so a link opens where it is open instead of in a second tab.
// It reports whether it did.
func openTab(ctx context.Context, e *Env, u string) (Result, bool) {
	if e.Apps == nil || !apps.Supported(e.Cfg.Browser) || !e.Cfg.OpensInBrowser(u) {
		return Result{}, false
	}
	t, ok := apps.TabFor(e.Apps.State().Browser, u)
	if !ok {
		return Result{}, false
	}
	r := focusTab(ctx, e, layout.Action{ID: t.Window + "/" + t.ID})
	return r, r.OK
}
