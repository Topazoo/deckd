package actions

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/topazoo/deckd/internal/layout"
)

func TestRecentCodexPressVerifiesStillOpenBeforeInvokingBundle(t *testing.T) {
	if _, err := os.Stat("/usr/bin/sqlite3"); err != nil {
		t.Skip("macOS sqlite3 not installed")
	}
	root := t.TempDir()
	t.Setenv("CODEX_HOME", root)
	file := filepath.Join(root, "state_5.sqlite")
	const id = "12345678-1234-4234-a234-123456789abc"
	change := func(statement string) {
		t.Helper()
		if out, err := exec.Command("/usr/bin/sqlite3", "-init", "/dev/null", file, statement).CombinedOutput(); err != nil {
			t.Fatalf("synthetic index: %v %s", err, out)
		}
	}
	change(`CREATE TABLE threads(id, source, thread_source, archived INTEGER, attached_thread_parent_id, recency_at_ms INTEGER, updated_at_ms INTEGER);
INSERT INTO threads VALUES('` + id + `','vscode','user',0,NULL,1,NULL);`)
	env, calls := testEnv(t)
	off := false

	fire := func() layout.Outcome {
		return env.Perform(t.Context(), layout.Action{Kind: "codex-recent", ID: id}, false)
	}
	if result := fire(); !result.OK || len(*calls) != 1 || (*calls)[0].name != "/usr/bin/open" || !slices.Equal((*calls)[0].args, []string{"-b", "com.openai.codex", "codex://threads/" + id}) {
		t.Fatal("the exact checked thread did not reach the known bundle", result, *calls)
	}
	env.DryRun = true
	if r := fire(); !r.OK || r.Word != "DRY RUN" || len(*calls) != 1 {
		t.Fatal("dry button opened Codex")
	}
	env.DryRun = false
	change("UPDATE threads SET archived=1;")
	if r := fire(); r.OK || r.Word != "NO CHAT" || len(*calls) != 1 {
		t.Fatal("an archived chat reached the OS")
	}
	change("UPDATE threads SET archived=0;")
	env.Cfg.CodexRecent = &off
	if r := fire(); r.OK || len(*calls) != 1 {
		t.Fatal("opt-out allowed a stale button press")
	}
	env.Cfg.CodexRecent = nil
	change("DROP TABLE threads;")
	if r := fire(); r.OK || r.Word != "INDEX UNAVAILABLE" || len(*calls) != 1 {
		t.Fatal("failed read was reported as an eligible chat")
	}
}
