// Package version names a deckd build: the release it was made for, the commit it was built from and the first 16 hex
// characters of the binary's SHA-256. Two builds that both say "dev" differ in their bytes, and so does a build from
// another copy of deckd installed under the same plugin id: on 2026-12-08 one replaced the deck five times in a
// morning, and nothing in the log or in `deckd doctor` said so.
package version

import (
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/hex"
	"io"
	"os"
	"runtime/debug"
	"strings"
)

// Release is set at release time with -ldflags "-X github.com/topazoo/deckd/internal/version.Release=v1.2.3".
var Release = ""

// Build is one binary's name.
type Build struct {
	Release  string // a release's version, or ""
	Revision string // the commit, 12 characters, from the stamp `go build` writes inside a git checkout; "" without one
	Modified bool   // built with changes not committed
	SHA256   string // the binary's, first 16 hex characters; "unread" when the file could not be read
}

// Self is the running binary's name.
func Self() Build {
	info, _ := debug.ReadBuildInfo()
	exe, err := os.Executable()
	if err != nil {
		exe = ""
	}
	b := Of(info, exe)
	if Release != "" {
		b.Release = Release
	}
	return b
}

// File is the name of the Go binary at path, as far as it can be read: a file that is not a Go binary has a hash only.
func File(path string) Build {
	info, err := buildinfo.ReadFile(path)
	if err != nil {
		info = nil
	}
	return Of(info, path)
}

// Of names the binary at path from its build information. info may be nil.
func Of(info *debug.BuildInfo, path string) Build {
	b := Build{SHA256: sum(path)}
	if info == nil {
		return b
	}
	for _, s := range info.Settings {
		switch s.Key {
		case "-ldflags":
			b.Release = released(s.Value)
		case "vcs.revision":
			b.Revision = s.Value[:min(len(s.Value), 12)]
		case "vcs.modified":
			b.Modified = s.Value == "true"
		}
	}
	return b
}

// released reads the Release a build's -ldflags set, as `go version -m` shows them: -X <path>.Release=v1.2.3.
func released(ldflags string) string {
	const key = "/internal/version.Release="
	i := strings.Index(ldflags, key)
	if i < 0 {
		return ""
	}
	v, _, _ := strings.Cut(ldflags[i+len(key):], " ")
	v = strings.Trim(v, `"'`)
	if len(v) > 40 {
		return ""
	}
	return v
}

func sum(path string) string {
	if path == "" {
		return "unread"
	}
	f, err := os.Open(path) // #nosec G304 -- a deckd binary: its own, or the one the Stream Deck app runs
	if err != nil {
		return "unread"
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "unread"
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// Same is whether two builds are the same bytes. A hash that could not be read matches nothing.
func (b Build) Same(o Build) bool {
	return b.SHA256 != "" && b.SHA256 != "unread" && b.SHA256 == o.SHA256
}

// String is the build's name for a log line or doctor: "v1.2.3, commit 24990bb39b35, sha256 a31362f60e9c6589".
func (b Build) String() string {
	var parts []string
	if b.Release != "" {
		parts = append(parts, b.Release)
	}
	switch {
	case b.Revision != "" && b.Modified:
		parts = append(parts, "commit "+b.Revision+" with changes not committed")
	case b.Revision != "":
		parts = append(parts, "commit "+b.Revision)
	default:
		parts = append(parts, "no commit stamp")
	}
	sha := b.SHA256
	if sha == "" {
		sha = "unread"
	}
	return strings.Join(append(parts, "sha256 "+sha), ", ")
}
