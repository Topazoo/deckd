// Package live keeps the deck's picture of your Claude Code sessions current from events: Claude Code's session
// registry (~/.claude/sessions/<pid>.json) and each live session's transcript are watched with kqueue through
// fsnotify, and each session's process exit arrives from kqueue directly. Nothing here polls while nothing changes,
// except three cheap reads that have no event to listen to: the front app (lsappinfo, once a second), background
// jobs (claude agents, once a minute) and GitHub (only while PRs are in play).
package live

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Registry is one session's entry in Claude Code's session registry. The folder also holds key files; the deck
// opens only <pid>.json.
type Registry struct {
	Pid             int    `json:"pid"`
	SessionID       string `json:"sessionId"`
	Cwd             string `json:"cwd"`
	StartedAt       int64  `json:"startedAt"`
	Kind            string `json:"kind"`
	Entrypoint      string `json:"entrypoint"`
	Name            string `json:"name"`
	NameSource      string `json:"nameSource"`
	Status          string `json:"status"` // busy, idle, shell (observed 2026-12-07)
	StatusUpdatedAt int64  `json:"statusUpdatedAt"`
	UpdatedAt       int64  `json:"updatedAt"`
	Version         string `json:"version"`
}

// headless is a run no one is at the prompt of: `claude -p` and the Agent SDK (entrypoint sdk-*), which a voice tool
// or a script may start all day, each for a minute or two. They are not chats and are not listed. A background job
// (kind background) is, as its work is yours.
func headless(r Registry) bool {
	return strings.HasPrefix(r.Entrypoint, "sdk") && r.Kind != "background"
}

var registryName = regexp.MustCompile(`^(\d{1,9})\.json$`)

// RegistryPid returns the pid a registry file is named for, or 0 when the file is not a registry entry.
func RegistryPid(path string) int {
	m := registryName.FindStringSubmatch(filepath.Base(path))
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

var errNotRegistry = errors.New("not a registry entry")

var sessionIDRx = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// ValidSessionID reports whether id can be a session id. Claude Code's are UUIDs; anything with a dot or a slash
// could make a transcript path point outside ~/.claude/projects, so it is refused wherever an id comes in.
func ValidSessionID(id string) bool { return sessionIDRx.MatchString(id) }

// ReadRegistry reads one registry entry. It refuses any file not named <pid>.json.
func ReadRegistry(path string) (Registry, error) {
	pid := RegistryPid(path)
	if pid == 0 {
		return Registry{}, errNotRegistry
	}
	b, err := os.ReadFile(path) // #nosec G304 -- a file named <pid>.json in ~/.claude/sessions
	if err != nil {
		return Registry{}, err
	}
	var r Registry
	if err := json.Unmarshal(b, &r); err != nil {
		return Registry{}, err
	}
	if r.Pid == 0 {
		r.Pid = pid
	}
	if r.Pid != pid || !ValidSessionID(r.SessionID) {
		return Registry{}, errNotRegistry
	}
	return r, nil
}

// ProjectSlug is the folder name Claude Code gives a working directory under ~/.claude/projects: every character
// that is not a letter or digit becomes "-".
func ProjectSlug(cwd string) string {
	var b strings.Builder
	for _, c := range cwd {
		if c < 128 && (c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			b.WriteRune(c)
		} else {
			b.WriteByte('-')
		}
	}
	return b.String()
}

// FindTranscript returns the transcript of a session: first under the folder of its working directory, then in any
// project folder (a session keeps the folder it started in when it changes directory).
func FindTranscript(projects, cwd, sessionID string) string {
	if !ValidSessionID(sessionID) {
		return "" // an id that could name a path outside the projects folder
	}
	name := sessionID + ".jsonl"
	if cwd != "" {
		p := filepath.Join(projects, ProjectSlug(cwd), name)
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	dirs, err := os.ReadDir(projects)
	if err != nil {
		return ""
	}
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		p := filepath.Join(projects, d.Name(), name)
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}
