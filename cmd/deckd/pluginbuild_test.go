package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/topazoo/deckd/internal/version"
)

// deckd doctor names the build the Stream Deck app runs and says when it is not this one: on 2026-12-08 another copy of
// deckd, installed under the same plugin id, replaced the deck five times in a morning without a word.
func TestDoctorNamesTheBuildTheAppRuns(t *testing.T) {
	tmp := t.TempDir()
	selfBin := filepath.Join(tmp, "self")
	if err := os.WriteFile(selfBin, []byte("this build"), 0o700); err != nil {
		t.Fatal(err)
	}
	self := version.File(selfBin)
	plugin := func(bin, manifest string) string {
		d := filepath.Join(t.TempDir(), "com.topazoo.deckd.sdPlugin")
		if err := os.MkdirAll(filepath.Join(d, "bin"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "bin", "deckd"), []byte(bin), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "manifest.json"), []byte(manifest), 0o600); err != nil {
			t.Fatal(err)
		}
		return d
	}
	ours := plugin("this build", `{"Name":"deckd","Version":"0.2.0.0"}`)
	codex := plugin("another build", `{"Name":"deckd","Version":"0.3.3.0"}`)
	logOf := func(lines string) string {
		p := filepath.Join(t.TempDir(), "deckd.log")
		if err := os.WriteFile(p, []byte(lines), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	started := "2026-12-08 10:00:00.000 start, pid 11, " + self.String() + "\n"
	for _, c := range []struct {
		name, dir, log string
		ok             bool
		want           []string
	}{
		{"this build, running", ours, logOf(started), true, []string{"the app runs this build", "plugin 0.2.0.0", "since 2026-12-08 10:00:00"}},
		{"not installed", filepath.Join(tmp, "none.sdPlugin"), logOf(started), false, []string{"not installed", "deckd install -yes"}},
		{"another build", codex, logOf(started), false, []string{"another build", "plugin 0.3.3.0", "no commit stamp", "this deckd is " + self.String()}},
		{"this build, an older one running", ours, logOf("2026-12-08 09:21:00.000 start, pid 10\n"), false, []string{"installed", "started at 2026-12-08 09:21:00", "names no build", "quit and reopen"}},
		{"this build, another one running", ours, logOf("2026-12-08 09:21:00.000 start, pid 10, commit abcdefabcdef, sha256 0000000000000000\n"), false, []string{"started at 2026-12-08 09:21:00 as commit abcdefabcdef", "quit and reopen"}},
		{"this build, not started yet", ours, filepath.Join(tmp, "no.log"), true, []string{"installed", "no start in the deck's log yet"}},
	} {
		ok, got := pluginBuild(c.dir, self, c.log)
		if ok != c.ok {
			t.Errorf("%s: ok %v, want %v (%s)", c.name, ok, c.ok, got)
		}
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: %q lacks %q", c.name, got, w)
			}
		}
	}
}

// The start line names the build after the pid; readers of "start, pid " still find it.
func TestTheStartLineNamesTheBuild(t *testing.T) {
	at, build := lastStart("2026-12-08 09:00:00.000 start, pid 9\n2026-12-08 09:21:00.000 start, pid 10, commit 24990bb39b35, sha256 a31362f60e9c6589\n2026-12-08 09:22:00.000 keys: shown\n")
	if at != "2026-12-08 09:21:00" || build != "commit 24990bb39b35, sha256 a31362f60e9c6589" {
		t.Errorf("%q %q", at, build)
	}
	if line := startLine(10, version.Build{Revision: "24990bb39b35", SHA256: "a31362f60e9c6589"}); line != "start, pid 10, commit 24990bb39b35, sha256 a31362f60e9c6589" {
		t.Errorf("%q", line)
	}
	if at, build := lastStart("2026-12-08 09:00:00.000 start, pid 9\n"); at != "2026-12-08 09:00:00" || build != "" {
		t.Errorf("an old start line: %q %q", at, build)
	}
}
