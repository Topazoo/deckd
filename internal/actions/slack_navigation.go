package actions

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/topazoo/deckd/internal/layout"
)

func init() {
	Register("slacknav", Handler{Effect: Go, Run: slackNavigate})
}

// Slack's Mac shortcuts, https://slack.com/help/articles/201374536.
// Only navigation is available. No text, Return, Escape or message actions.
type slackShortcut struct {
	code  int
	chord string
	hint  string
}

var slackNavigation = map[string]slackShortcut{
	"dms":      {40, "shift", "Cmd Shift K"},
	"threads":  {17, "shift", "Cmd Shift T"},
	"activity": {46, "shift", "Cmd Shift M"},
	"unreads":  {0, "shift", "Cmd Shift A"},
	"channels": {37, "shift", "Cmd Shift L"},
	"people":   {14, "shift", "Cmd Shift E"},
	"details":  {34, "shift", "Cmd Shift I"},
	"search":   {40, "cmd", "Cmd K"},
	"find":     {3, "cmd", "Cmd F"},
	"back":     {33, "cmd", "Cmd ["},
	"forward":  {30, "cmd", "Cmd ]"},
}

// Pass only checked key codes, to Slack's pid only. A global keystroke could
// hit a different app if focus moved. The permission check never prompts.
const slackNavigationScript = `
ObjC.import("AppKit")
ObjC.import("ApplicationServices")
ObjC.import("CoreGraphics")
function run(argv) {
    if (!$.AXIsProcessTrusted()) return "ACCESSIBILITY"
    const flags = $.kCGEventFlagMaskCommand | (argv[1] === "shift" ? $.kCGEventFlagMaskShift : 0)
    const code = Number(argv[0])
    const down = $.CGEventCreateKeyboardEvent(null, code, true)
    const up = $.CGEventCreateKeyboardEvent(null, code, false)
    $.CGEventSetFlags(down, flags)
    $.CGEventSetFlags(up, flags)
    for (let i = 0; i < 30; i++) {
        const app = $.NSWorkspace.sharedWorkspace.frontmostApplication
        if (app && ObjC.unwrap(app.bundleIdentifier) === "com.tinyspeck.slackmacgap") {
            const pid = app.processIdentifier
            $.CGEventPostToPid(pid, down)
            $.CGEventPostToPid(pid, up)
            return "POSTED"
        }
        delay(0.05)
    }
    return "NO FOCUS"
}`

func slackNavigate(ctx context.Context, e *Env, a layout.Action) Result {
	shortcut, ok := slackNavigation[a.Text]
	if !ok {
		return Result{Word: "NO VIEW"}
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	result := openSlack(ctx, e, layout.Action{})
	if !result.OK {
		return result
	}
	result.Cmd = append(result.Cmd, "(Slack "+shortcut.hint+")")
	if e.DryRun {
		return result
	}
	out, err := e.Run.Output(ctx, osascript, "-l", "JavaScript", "-e", slackNavigationScript,
		strconv.Itoa(shortcut.code), shortcut.chord)
	if err == nil && strings.TrimSpace(string(out)) == "POSTED" {
		result.Word = "Shortcut"
		return result
	}
	// Slack itself is open. Leave the exact shortcut on the key even if the
	// system won't post the event or the window didn't come forward in time.
	result.OK, result.Word = false, "In Slack"
	result.Lines = []string{"In Slack", shortcut.hint}
	if strings.TrimSpace(string(out)) == "ACCESSIBILITY" {
		result.Lines = append(result.Lines, "Needs access")
	}
	return result
}
