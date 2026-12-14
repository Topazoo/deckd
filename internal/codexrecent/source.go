package codexrecent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	codex "github.com/topazoo/deckd/internal/codexwait/model"
	"github.com/topazoo/deckd/internal/sources"
)

const cadence = 30 * time.Second

// Both the list and the press use this same predicate. Invalid IDs or future
// observations must not displace a real thread in the six displayed candidates.
const eligible = `source = 'vscode' AND thread_source = 'user' AND archived = 0
 AND attached_thread_parent_id IS NULL
 AND length(id) = 36 AND substr(id,9,1) = '-' AND substr(id,14,1) = '-'
 AND substr(id,19,1) = '-' AND substr(id,24,1) = '-' AND length(replace(id,'-','')) = 32
 AND lower(replace(id,'-','')) NOT GLOB '*[^0-9a-f]*'
 AND typeof(coalesce(nullif(recency_at_ms,0),updated_at_ms)) = 'integer'
 AND coalesce(nullif(recency_at_ms,0),updated_at_ms) BETWEEN 1 AND @now`

// Only the basename leaves SQLite. The label comes from its dedicated name
// field. No title, preview, first message, rollout path or chat log is selected.
const recentSQL = `WITH RECURSIVE recent AS (
 SELECT id, coalesce(nullif(recency_at_ms,0),updated_at_ms) AS at,
 CASE WHEN length(name) BETWEEN 1 AND 52 THEN name ELSE '' END AS label,
 CASE WHEN substr(cwd,1,1)='/' AND length(cwd)<=1024 THEN rtrim(cwd,'/') ELSE '' END AS path
 FROM threads WHERE ` + eligible + ` ORDER BY at DESC, id LIMIT 6
), parts(id, at, label, part) AS (
 SELECT id, at, label, path FROM recent
 UNION ALL SELECT id, at, label, substr(part,instr(part,'/')+1) FROM parts WHERE instr(part,'/')>0
) SELECT id, at, label, part AS project FROM parts WHERE instr(part,'/')=0 ORDER BY at DESC, id;`

const checkSQL = `SELECT 1 FROM threads WHERE id = @id AND ` + eligible + ` LIMIT 1;`

type Source struct {
	mu       sync.RWMutex
	disabled bool
	path     string
	state    Snapshot
}

func New(enabled *bool) *Source {
	dir := os.Getenv("CODEX_HOME")
	if dir == "" {
		if h, err := os.UserHomeDir(); err == nil {
			dir = filepath.Join(h, ".codex")
		}
	}
	s := &Source{disabled: enabled != nil && !*enabled, state: Snapshot{Status: "Checking"}}
	if filepath.IsAbs(dir) {
		s.path = filepath.Join(dir, "state_5.sqlite")
	}
	if s.disabled {
		s.state.Status = "Disabled"
	}
	return s
}

func (s *Source) query(ctx context.Context, id string, now time.Time) ([]byte, error) {
	// The CLI cannot create a missing index or follow a substituted symlink.
	// Canonicalize the configured containing directory (macOS /var itself is
	// an alias) while retaining SQLite's no-follow check on the database file.
	if !filepath.IsAbs(s.path) {
		return nil, errors.New("index unavailable")
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(s.path))
	if err != nil {
		return nil, errors.New("index unavailable")
	}
	path := filepath.Join(dir, filepath.Base(s.path))
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() {
		return nil, errors.New("index unavailable")
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !ok || int(sys.Uid) != os.Getuid() {
		return nil, errors.New("index unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	args := []string{"-readonly", "-safe", "-nofollow", "-init", "/dev/null", "-batch", "-cmd", ".parameter set @now " + strconv.FormatInt(now.UnixMilli(), 10)}
	sql := recentSQL
	if id != "" {
		if !codex.ValidID(id) {
			return nil, errors.New("invalid thread")
		}
		args = append(args, "-cmd", ".parameter set @id '"+id+"'")
		sql = checkSQL
	} else {
		args = append(args, "-json")
	}
	args = append(args, path, "PRAGMA query_only=ON; PRAGMA trusted_schema=OFF; "+sql)
	return sources.Run(ctx, "/usr/bin/sqlite3", args...)
}

// Eligible verifies exactly the requested thread, including one outside the
// six-row display. Only a scalar true result crosses this click-time boundary.
func (s *Source) Eligible(ctx context.Context, id string) (bool, error) {
	if s.disabled || !codex.ValidID(id) {
		return false, nil
	}
	out, err := s.query(ctx, id, time.Now())
	return err == nil && string(bytes.TrimSpace(out)) == "1", err
}

// Project labels are one short path component. Fall back when a component has
// routing punctuation, controls, credential-shaped text or a long opaque token.
func projectLabel(s string) string {
	if !displayWords(s) || s[0] == '.' {
		return "Codex"
	}
	return s
}

var opaqueLabel = regexp.MustCompile(`(?i)([a-f0-9]{12,}|[0-9]{8,})`)

func displayWords(s string) bool {
	if strings.TrimSpace(s) != s || s == "" || !utf8.ValidString(s) || utf8.RuneCountInString(s) > 52 || opaqueLabel.MatchString(s) {
		return false
	}
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune(" -_", r) {
			return false
		}
	}
	low := strings.ToLower(s)
	for _, secret := range []string{"token", "password", "secret", "apikey", "api key", "sk-", "ghp_", "github_pat_", "bearer", "akia"} {
		if strings.Contains(low, secret) {
			return false
		}
	}
	for word := range strings.FieldsFuncSeq(s, func(r rune) bool { return r == ' ' || r == '-' || r == '_' }) {
		if utf8.RuneCountInString(word) > 20 {
			return false
		}
	}
	return true
}

// Emit a supplied name only if its words describe a recognizable workspace
// label. Freeform sentences and novel tokens revert to the project basename.
const terms = " agent agents api app apps architecture audit audio auth automation aws backend branch bridge build calendar chat chats checks ci cli client code codex command commands console dashboard data deck deploy deployment design desktop dev docs documentation editor engine explorer fix fixes frontend git github guide home icons inbox input installer integration integrations issues key keys labels layout log logs mac macos menu menus meter metrics migration mobile model monitoring navigation onboarding package packaging parser performance plan plans plugin preview profile profiles project qa queue queues reader reading redesign release renderer rendering reports research review reviews runtime screen screens sdk search security server service settings shortcuts source sources status storage stream switchboard sync telemetry template templates terminal test tests testing tools tracker types ui usage ux visual workflow workflows worktree workspace "

func friendlyName(name, project string) string {
	if !displayWords(name) {
		return project
	}
	words := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool { return r == ' ' || r == '-' || r == '_' })
	pwords := strings.FieldsFunc(strings.ToLower(project), func(r rune) bool { return r == ' ' || r == '-' || r == '_' })
	if len(words) == 0 || len(words) > 6 {
		return project
	}
	for _, w := range words {
		if !strings.Contains(terms, " "+w+" ") && !slices.Contains(pwords, w) {
			return project
		}
	}
	return name
}

func (s *Source) Poll(ctx context.Context) {
	if s.disabled {
		return
	}
	now := time.Now()
	next := Snapshot{Status: "Unavailable"}
	body, err := s.query(ctx, "", now)
	if err == nil {
		var rows []struct {
			ID, Label, Project string
			At                 int64
		}
		if len(bytes.TrimSpace(body)) == 0 || json.Unmarshal(body, &rows) == nil && len(rows) <= 6 {
			next = Snapshot{Status: "Ready", At: now}
			for _, r := range rows {
				at := time.UnixMilli(r.At)
				if !codex.ValidID(r.ID) || r.At <= 0 || at.After(now) {
					continue
				}
				p := projectLabel(r.Project)
				next.Rows = append(next.Rows, Thread{r.ID, p, friendlyName(r.Label, p), at})
			}
		}
	}
	s.mu.Lock()
	s.state = next
	s.mu.Unlock()
}

func (s *Source) Add(ext map[string]any) {
	s.mu.RLock()
	v := s.state
	s.mu.RUnlock()
	v.Rows = slices.Clone(v.Rows)
	ext[ExtKey] = v
}

func (s *Source) Run(ctx context.Context, kick func()) {
	if s.disabled {
		return
	}
	t := time.NewTicker(cadence)
	defer t.Stop()
	for {
		s.Poll(ctx)
		if ctx.Err() != nil {
			return
		}
		if kick != nil {
			kick()
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
