package version

import (
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"
)

func info(settings ...string) *debug.BuildInfo {
	bi := &debug.BuildInfo{GoVersion: "go1.27.4"}
	for i := 0; i+1 < len(settings); i += 2 {
		bi.Settings = append(bi.Settings, debug.BuildSetting{Key: settings[i], Value: settings[i+1]})
	}
	return bi
}

// A build names its commit and its own bytes, so two builds that both say "dev" can be told apart, and so can a
// build from another copy of deckd installed under the same plugin id (audit 2026-12-08).
func TestABuildNamesItsCommitAndItsBytes(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "deckd")
	if err := os.WriteFile(bin, []byte("a binary"), 0o600); err != nil {
		t.Fatal(err)
	}
	const sum = "a31362f60e9c6589" // sha256("a binary"), first 16
	for _, c := range []struct {
		name string
		info *debug.BuildInfo
		want string
	}{
		{"committed", info("vcs.revision", "24990bb39b35e326b837122395e880bb1d1339b1", "vcs.modified", "false"), "commit 24990bb39b35, sha256 " + sum},
		{"changes", info("vcs.revision", "24990bb39b35e326b837122395e880bb1d1339b1", "vcs.modified", "true"), "commit 24990bb39b35 with changes not committed, sha256 " + sum},
		{"no stamp", info(), "no commit stamp, sha256 " + sum},
		{"no info", nil, "no commit stamp, sha256 " + sum},
	} {
		if got := Of(c.info, bin).String(); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if got := Of(nil, filepath.Join(t.TempDir(), "gone")).String(); got != "no commit stamp, sha256 unread" {
		t.Errorf("unreadable binary: %q", got)
	}
}

// A release names its version first: its own from the variable, another binary's from the flags it was built with.
func TestAReleaseNamesItsVersion(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "deckd")
	if err := os.WriteFile(bin, []byte("a binary"), 0o600); err != nil {
		t.Fatal(err)
	}
	other := info("-ldflags", "-s -X github.com/topazoo/deckd/internal/version.Release=v1.2.3", "vcs.revision", "24990bb39b35e326b837122395e880bb1d1339b1")
	if got := Of(other, bin).String(); !strings.HasPrefix(got, "v1.2.3, commit 24990bb39b35, sha256 ") {
		t.Errorf("another binary's release: %q", got)
	}
	if got := Of(info("-ldflags", "-s -w"), bin).Release; got != "" {
		t.Errorf("no release in the flags, yet %q", got)
	}
	old := Release
	t.Cleanup(func() { Release = old })
	Release = "v2.0.0"
	if got := Self().String(); !strings.HasPrefix(got, "v2.0.0, ") {
		t.Errorf("own release: %q", got)
	}
	if got := Of(info(), bin).Release; got != "" {
		t.Errorf("another binary took this one's release: %q", got)
	}
}

// Same says whether two builds are the same bytes; an unread hash is never the same as anything.
func TestSameComparesTheBytes(t *testing.T) {
	a, b := Build{SHA256: "1c3b2e4ee2b0a0d8"}, Build{SHA256: "1c3b2e4ee2b0a0d8"}
	if !a.Same(b) || a.Same(Build{SHA256: "ffff"}) || (Build{}).Same(Build{}) {
		t.Error("Same")
	}
}

// File reads another binary: this test's own binary has a Go stamp, a file that is no Go binary has none.
func TestFileReadsAnotherBinary(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Skip(err)
	}
	b := File(self)
	if b.SHA256 == "" || b.SHA256 == "unread" {
		t.Errorf("own test binary: %+v", b)
	}
	junk := filepath.Join(t.TempDir(), "deckd")
	if err := os.WriteFile(junk, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if j := File(junk); j.Revision != "" || j.SHA256 == "" || j.SHA256 == "unread" {
		t.Errorf("a script: %+v", j)
	}
}
