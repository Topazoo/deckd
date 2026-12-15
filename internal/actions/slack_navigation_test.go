package actions

import (
	"context"
	"strings"
	"testing"

	"github.com/topazoo/deckd/internal/layout"
)

func TestSlackViewsAreFixedShortcutsForSlackOnly(t *testing.T) {
	for view, code := range map[string]string{"dms": "40", "threads": "17", "activity": "46", "unreads": "0"} {
		e, calls := testEnv(t)
		e.Cfg.Slack.Team = "T0123456"
		output := e.Run.Output
		e.Run.Output = func(ctx context.Context, name string, args ...string) ([]byte, error) {
			_, err := output(ctx, name, args...)
			return []byte("POSTED"), err
		}
		result := e.Perform(context.Background(), layout.Action{Kind: "slacknav", Text: view, ID: "ignored", URL: "https://example.invalid"}, false)
		if !result.OK || len(*calls) != 2 || (*calls)[0].name != open || (*calls)[0].args[0] != "slack://open?team=T0123456" {
			t.Fatalf("%s did not open configured workspace: %+v, %v", view, result, *calls)
		}
		cmd := (*calls)[1]
		if cmd.name != osascript || len(cmd.args) != 6 || cmd.args[3] != slackNavigationScript || cmd.args[4] != code || cmd.args[5] != "shift" {
			t.Errorf("%s wrong route: %v", view, cmd)
		}
	}
}

func TestSlackNavigationDryRunAndUnknownKeyNeverRun(t *testing.T) {
	e, calls := testEnv(t)
	if got := slackNavigate(context.Background(), e, layout.Action{Text: "dms; Return"}); got.OK || got.Word != "NO VIEW" {
		t.Fatalf("untrusted route: %+v", got)
	}
	e.DryRun = true
	if got := slackNavigate(context.Background(), e, layout.Action{Text: "dms"}); !got.OK || got.Word != "DRY RUN" {
		t.Fatalf("dry run: %+v", got)
	}
	if len(*calls) != 0 {
		t.Fatalf("unexpected commands %v", *calls)
	}
}

func TestSlackShortcutFallbackShowsWhatToPress(t *testing.T) {
	e, _ := testEnv(t)
	e.Run.Output = func(context.Context, string, ...string) ([]byte, error) { return []byte("ACCESSIBILITY"), nil }
	got := slackNavigate(context.Background(), e, layout.Action{Text: "threads"})
	if got.OK || !strings.Contains(strings.Join(got.Lines, " "), "Cmd Shift T") {
		t.Fatalf("should show the manual shortcut: %+v", got)
	}
}
