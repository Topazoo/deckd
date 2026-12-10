package actions

import (
	"context"
	"time"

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

// focusTab brings a browser tab forward in its own browser. a.ID is the tab's apps.Tab.Ref: browser, window, tab.
func focusTab(ctx context.Context, e *Env, a layout.Action) Result {
	app, w, t, ok := apps.ParseRef(a.ID)
	if !ok {
		return Result{Word: "NO TAB"}
	}
	cmd := []string{osascript, "(focus " + app + " tab " + w + "/" + t + ")"}
	if e.DryRun {
		return Result{OK: true, Word: "DRY RUN", Cmd: cmd}
	}
	if err := apps.FocusTab(ctx, e.Run.Output, app, w, t); err != nil {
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
// callReadBack is how long a call press waits for the call to report the state it was for. The Meet extension reports
// about 300 ms after its click, and Zoom's menu is read again right after the click.
const callReadBack = 2 * time.Second

// callControl presses a call's mic, camera, hand or screen sharing and says what came of it. The key names the state
// the press is for (a.Want; none: the other one). A press finds it already there and says ALREADY, pressing nothing; or
// it presses, waits for the call to report that state and says DONE, while the key turns over to it ("DONE" over
// "MUTED"). A press the call ignores says NO CHANGE. It used to answer OK at once with no word, so the key showed
// nothing, and a second quick tap undid the first (note 58).
func callControl(ctx context.Context, e *Env, a layout.Action) Result {
	ctl := apps.Control(a.Text)
	if ctl != apps.Mic && ctl != apps.Cam && ctl != apps.Hand && ctl != apps.Share {
		return Result{Word: "NO CONTROL"}
	}
	cmd := []string{"(call " + string(ctl) + " " + a.Want + ")"}
	if e.Apps == nil {
		return Result{Word: "NO CALL", Cmd: cmd}
	}
	now, want := callState(e.Apps.State().Call, ctl), a.Want
	switch {
	case now == "":
		return Result{Word: "CAN'T TELL", Cmd: cmd} // never flip what the deck cannot read (layout's cantTell)
	case want == "":
		want = otherState(ctl, now)
	case want == now:
		return Result{OK: true, Word: "ALREADY", Cmd: cmd, Out: "already " + string(ctl) + " " + want}
	}
	if e.DryRun {
		return Result{OK: true, Word: "DRY RUN", Cmd: cmd}
	}
	if err := e.Apps.Press(ctx, ctl); err != nil {
		return Result{Word: err.Error(), Lines: refusedLines(err.Error()), Cmd: cmd, Out: err.Error()}
	}
	if ctl == apps.Share && want == "on" {
		// Zoom opens its picker of what to show; sharing starts when you pick, on the Mac, so there is no state to
		// wait for here.
		return Result{OK: true, Word: "PICK IN ZOOM", Cmd: cmd, Out: "opened zoom's share picker"}
	}
	deadline, nudged := time.Now().Add(callReadBack), time.Now()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		c := e.Apps.State().Call
		switch {
		case c.App == "":
			return Result{Word: "CALL ENDED", Cmd: cmd}
		case callState(c, ctl) == want:
			return Result{OK: true, Word: "DONE", Cmd: cmd, Out: string(ctl) + " " + want}
		case !time.Now().Before(deadline):
			return Result{Word: "NO CHANGE", Cmd: cmd, Out: "the call still reads " + string(ctl) + " " + callState(c, ctl)}
		}
		if time.Since(nudged) >= 400*time.Millisecond {
			e.Apps.Refresh("call") // Zoom's menu can lag its click; the Meet extension's report asks for a read itself
			nudged = time.Now()
		}
		select {
		case <-ctx.Done():
			return Result{Word: "NO CHANGE", Cmd: cmd, Out: ctx.Err().Error()}
		case <-tick.C:
		}
	}
}

// callState is a call control's state as last read: "on" or "off" (mic, camera), "up" or "down" (hand), "" unread.
func callState(c apps.Call, ctl apps.Control) string {
	switch ctl {
	case apps.Mic:
		return c.Mic
	case apps.Cam:
		return c.Cam
	case apps.Hand:
		return c.Hand
	case apps.Share:
		return c.Share
	}
	return ""
}

func otherState(ctl apps.Control, s string) string {
	switch {
	case ctl == apps.Hand && s == "up":
		return "down"
	case ctl == apps.Hand:
		return "up"
	case s == "on":
		return "off"
	}
	return "on"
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
		return focusTab(ctx, e, layout.Action{ID: t.Ref()})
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

// openTab focuses a browser tab that already shows u, in any browser the deck reads, so a link opens where it is
// open instead of in a second tab. It reports whether it did.
func openTab(ctx context.Context, e *Env, u string) (Result, bool) {
	if e.Apps == nil || !e.Cfg.OpensInBrowser(u) {
		return Result{}, false
	}
	t, ok := apps.TabFor(e.Apps.State().Browser, u)
	if !ok {
		return Result{}, false
	}
	r := focusTab(ctx, e, layout.Action{ID: t.Ref()})
	return r, r.OK
}
