package actions

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/topazoo/deckd/internal/layout"
)

// The taps that reach outside the deck open a window or set the clipboard, and nothing else: each runs exactly the
// one program it names, with the folder, chat id or command checked first, and writes its receipt before it runs.
func TestTapsOnlyOpenWindows(t *testing.T) {
	ctx := context.Background()
	t.Run("newchat", func(t *testing.T) {
		env, calls := testEnv(t)
		dir := t.TempDir()
		out := env.Perform(ctx, layout.Action{Kind: "newchat", Path: dir}, false)
		if !out.OK || len(*calls) != 1 || (*calls)[0].name != osascript {
			t.Fatalf("newchat: %+v, calls %+v", out, *calls)
		}
		script := strings.Join((*calls)[0].args, " ")
		if !strings.Contains(script, "do script \"cd '"+dir+"' && claude\"") {
			t.Fatalf("newchat typed something else: %s", script)
		}
		if rs := receipts(t, env); len(rs) != 2 || rs[0].Phase != "start" {
			t.Fatalf("receipts: %+v", rs)
		}
	})
	t.Run("newchat refuses odd folders", func(t *testing.T) {
		env, calls := testEnv(t)
		dir := t.TempDir()
		file := filepath.Join(dir, "f")
		os.WriteFile(file, []byte("x"), 0o600)
		for _, p := range []string{"", "relative/dir", filepath.Join(dir, "missing"), file, dir + "\n; rm -rf ~"} {
			if out := env.Perform(ctx, layout.Action{Kind: "newchat", Path: p}, false); out.OK {
				t.Errorf("newchat ran in %q: %+v", p, out)
			}
		}
		if len(*calls) != 0 {
			t.Fatalf("calls: %+v", *calls)
		}
	})
	t.Run("resume", func(t *testing.T) {
		env, calls := testEnv(t)
		dir := t.TempDir()
		if out := env.Perform(ctx, layout.Action{Kind: "resume", ID: "0b8e5d9e-1c2f-4a7b-9e1d-3f5a6b7c8d9e", Path: dir}, false); !out.OK {
			t.Fatalf("resume: %+v", out)
		}
		if script := strings.Join((*calls)[0].args, " "); !strings.Contains(script, "&& claude --resume '0b8e5d9e-1c2f-4a7b-9e1d-3f5a6b7c8d9e'") {
			t.Fatalf("resume typed something else: %s", script)
		}
		for _, id := range []string{"", "../x", "a b", "a'b", "x;y"} {
			if out := env.Perform(ctx, layout.Action{Kind: "resume", ID: id, Path: dir}, false); out.OK {
				t.Errorf("resume took id %q", id)
			}
		}
		if len(*calls) != 1 {
			t.Fatalf("calls: %+v", *calls)
		}
	})
	t.Run("handoff copies, raises, runs nothing", func(t *testing.T) {
		env, calls := testEnv(t)
		out := env.Perform(ctx, layout.Action{Kind: "handoff", Text: "! gh workflow run deploy.yml -f env=dev", Tty: "ttys004"}, false)
		if !out.OK || len(*calls) != 2 {
			t.Fatalf("handoff: %+v, calls %+v", out, *calls)
		}
		if c := (*calls)[0]; c.name != "/usr/bin/pbcopy" || c.in != "! gh workflow run deploy.yml -f env=dev" {
			t.Fatalf("first call should copy the line: %+v", c)
		}
		if c := (*calls)[1]; c.name != osascript || !strings.Contains(strings.Join(c.args, " "), `"/dev/ttys004"`) {
			t.Fatalf("second call should raise the chat's tab: %+v", c)
		}
		if strings.Join(out.Lines, " ") != "COPIED. PASTE IT IN THE CHAT AND PRESS RETURN" {
			t.Fatalf("lines: %q", out.Lines)
		}
		for _, text := range []string{"gh workflow run x", "! a\nb", "! a\rb", "", "! cat <<'EOF'\nhi\nEOF\nrm -rf x",
			"! cat <<'EOF'\nhi", "! cat <<'EOF'\r\nhi\r\nEOF"} {
			if out := env.Perform(ctx, layout.Action{Kind: "handoff", Text: text, Tty: "ttys004"}, false); out.OK {
				t.Errorf("handoff took %q", text)
			}
		}
		if len(*calls) != 2 {
			t.Fatalf("calls: %+v", *calls)
		}
		// A command with its heredoc is one command: the whole of it is copied, so it runs as the chat wrote it.
		put := "! gh api -X PUT repos/acme/widgets/branches/main/protection --input - <<'JSON'\n{\n  \"enforce_admins\": true\n}\nJSON"
		if out := env.Perform(ctx, layout.Action{Kind: "handoff", Text: put, Tty: "ttys004"}, false); !out.OK {
			t.Fatalf("handoff refused a command with its heredoc: %+v", out)
		}
		if c := (*calls)[2]; c.name != "/usr/bin/pbcopy" || c.in != put {
			t.Fatalf("the copy should be the whole command: %+v", c)
		}
	})
	t.Run("start takes only a launcher's link", func(t *testing.T) {
		env, calls := testEnv(t)
		if out := env.Perform(ctx, layout.Action{Kind: "start", URL: "https://cases.example.com/c/12"}, false); !out.OK {
			t.Fatalf("start: %+v", out)
		}
		for _, u := range []string{"https://cases.example.com/c/12'; rm -rf ~", "https://evil.example.com/c/1", ""} {
			if out := env.Perform(ctx, layout.Action{Kind: "start", URL: u}, false); out.OK {
				t.Errorf("start took %q", u)
			}
		}
		if len(*calls) != 1 {
			t.Fatalf("calls: %+v", *calls)
		}
	})
	t.Run("url is https only", func(t *testing.T) {
		env, calls := testEnv(t)
		for _, u := range []string{"http://example.com/", "javascript:alert(1)", "file:///etc/passwd", "https://a.example.com/x y", "https://a.example.com/\"x"} {
			if out := env.Perform(ctx, layout.Action{Kind: "url", URL: u}, false); out.OK {
				t.Errorf("url opened %q", u)
			}
		}
		if out := env.Perform(ctx, layout.Action{Kind: "url", URL: "https://docs.example.com/docs/card-enrollment"}, false); !out.OK {
			t.Fatalf("https link refused: %+v", out)
		}
		if len(*calls) != 1 {
			t.Fatalf("calls: %+v", *calls)
		}
	})
}
