package live

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/topazoo/deckd/internal/engine/gates"
	"github.com/topazoo/deckd/internal/engine/github"
	"github.com/topazoo/deckd/internal/engine/model"
)

var sourceNames = []string{"sessions", "transcripts", "procs", "focus", "agents", "github", "sso", "usage"}

// Focus is what is in front: the app, and for Terminal the tty of the selected tab.
type Focus struct {
	App   string    `json:"app"`
	Tty   string    `json:"tty"`
	At    time.Time `json:"-"`
	TabAt time.Time `json:"-"` // when the tab was last read
}

// Desk is the state around the sessions.
type Desk struct {
	SSOExpires time.Time `json:"-"`
	SSOUnsure  bool      `json:"-"` // the cached token ended and AWS could not be asked (offline, say)
	ssoAt      time.Time // when AWS last said the sign-in works
	Signing    []Signing `json:"signing"`
}

// Usage is the opt-in statusLine feed (~/.deckd/statusline.json): weekly and five-hour percentages.
type Usage struct {
	Pct          int       `json:"pct"`
	ResetsAt     time.Time `json:"-"`
	NoWeek       bool      `json:"-"` // no weekly figure: a Claude apps gateway's spend limit alone
	Five         *int      `json:"five"`
	FiveResetsAt time.Time `json:"-"`
	Spend        *Spend    `json:"spend,omitempty"`
	// Extra is extra usage turned on for the Claude account (hasExtraUsageEnabled in ~/.claude.json): a used-up limit
	// then costs money rather than stopping Claude.
	Extra bool      `json:"extra,omitempty"`
	At    time.Time `json:"-"`
}

// Spend is a spend limit a Claude apps gateway sets: the share used, and the dollars spent and the limit when Claude
// Code has them (they come every few minutes, after the share), and when its period resets.
type Spend struct {
	Pct               int
	UsedUSD, LimitUSD *float64
	Period            string
	ResetsAt          time.Time
}

// Agent is one entry of claude agents --json. Only background jobs need it: interactive sessions are in the registry.
type Agent struct {
	ID        string `json:"id"`
	SessionID string `json:"sessionId"`
	Pid       *int   `json:"pid"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Cwd       string `json:"cwd"`
	Status    string `json:"status"`
	State     string `json:"state"`
	StartedAt int64  `json:"startedAt"`
}

// Cadences of the reads that have no event to listen to.
const (
	procsEvery      = time.Second      // signing prompts and ttys, in-process
	focusEvery      = time.Second      // lsappinfo: the front app
	tabSafetyEvery  = 5 * time.Second  // the Terminal tab, while Terminal is in front and nothing else said it moved
	agentsEvery     = time.Minute      // background jobs
	githubEvery     = time.Minute      // PRs the sessions mention
	githubGateEvery = 15 * time.Second // while a gate is on the deck
)

func (h *Hub) startPollers(ctx context.Context) <-chan func(*Hub) {
	out := make(chan func(*Hub), 16)
	if h.cfg.NoPoll {
		return out
	}
	send := func(f func(*Hub)) {
		select {
		case out <- f:
		case <-ctx.Done():
		}
	}
	kicks := map[string]chan struct{}{"focus": make(chan struct{}, 1), "github": make(chan struct{}, 1), "agents": make(chan struct{}, 1)}
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case n := <-h.kick:
				if c, ok := kicks[n]; ok {
					select {
					case c <- struct{}{}:
					default:
					}
				}
			}
		}
	}()
	go h.procsLoop(ctx, send)
	go h.focusLoop(ctx, send, kicks["focus"])
	go h.agentsLoop(ctx, send, kicks["agents"])
	go h.githubLoop(ctx, send, kicks["github"])
	go h.closedLoop(ctx, send)
	go h.ssoLoop(ctx, send)
	return out
}

// ssoLoop keeps the AWS key honest. The cached access token lasts an hour and is renewed only when an AWS command
// runs, so a quiet hour makes a good sign-in look expired (observed 2026-12-07: the deck said EXPIRED while
// sts get-caller-identity worked, and that call rewrote the cache with a new hour). When the cached token is about
// to end, the hub asks AWS, at most every SSOCheckEvery: a working sign-in renews the cache, which the watcher reads;
// a session that really ended stays expired; no answer (offline) makes the key say it cannot check.
func (h *Hub) ssoLoop(ctx context.Context, send func(func(*Hub))) {
	if h.cfg.SSOCheck == nil || h.cfg.NoPoll {
		return
	}
	var last time.Time
	every(ctx, time.Minute, nil, func(bool) {
		now := h.cfg.Now()
		h.mu.Lock()
		exp := h.desk.SSOExpires
		h.mu.Unlock()
		if !ssoDue(exp, last, now) {
			return
		}
		last = now
		cctx, cancel := context.WithTimeout(ctx, 2*time.Minute) // the check may ask several profiles in turn
		ok, err := h.cfg.SSOCheck(cctx)
		cancel()
		send(func(h *Hub) { h.ssoChecked(now, ok, err) })
	})
}

// ssoDue says whether to ask AWS now: a sign-in exists, its cached token ends within two minutes, and the last
// question was at least SSOCheckEvery ago.
func ssoDue(exp, last, now time.Time) bool {
	return !exp.IsZero() && !exp.After(now.Add(2*time.Minute)) && (last.IsZero() || now.Sub(last) >= SSOCheckEvery)
}

// ssoChecked records what AWS said: the cache is read again (the check renews it), and a sign-in AWS confirmed
// counts as good until the next check even if the cache did not move.
func (h *Hub) ssoChecked(now time.Time, ok bool, err error) {
	h.readSSO()
	h.desk.SSOUnsure = false
	switch {
	case err != nil:
		h.desk.SSOUnsure = !h.desk.SSOExpires.After(now)
		h.cfg.Log("sso check: could not tell: %v", err)
	case ok:
		h.desk.ssoAt = now
		if !h.desk.SSOExpires.After(now) {
			h.desk.SSOExpires = now.Add(SSOCheckEvery + time.Minute)
		}
		h.cfg.Log("sso check: signed in; token now ends %s", h.desk.SSOExpires.Local().Format("15:04:05"))
	default:
		h.cfg.Log("sso check: the session ended")
	}
}

// every runs f now, then every d and whenever kicked; f learns whether a kick started it.
func every(ctx context.Context, d time.Duration, kick <-chan struct{}, f func(kicked bool)) {
	t := time.NewTicker(d)
	defer t.Stop()
	f(true)
	for {
		kicked := false
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-kick:
			kicked = true
		}
		f(kicked)
	}
}

func (h *Hub) procsLoop(ctx context.Context, send func(func(*Hub))) {
	every(ctx, procsEvery, nil, func(bool) {
		ps, err := Procs()
		h.mu.Lock()
		sessionOfPid := map[int]string{}
		for id, pid := range h.pidOf {
			sessionOfPid[pid] = id
		}
		h.mu.Unlock()
		send(func(h *Hub) {
			if err != nil {
				h.mark("procs", false, err)
				return
			}
			h.desk.Signing = FindSigning(ps, sessionOfPid)
			for id, pid := range h.pidOf {
				if s := h.sessions[id]; s != nil {
					s.Tty = ps[pid].Tty
				}
			}
			h.mark("procs", true, nil)
		})
	})
}

// FrontApp reads the front app's name with one lsappinfo call (the first entry of the visible list, front to back).
func FrontApp(ctx context.Context, run github.Runner) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, err := run(ctx, "/usr/bin/lsappinfo", "visibleProcessList")
	if err != nil {
		return "", err
	}
	s := string(out)
	i := strings.Index(s, `"`)
	if i < 0 {
		return "", errors.New("no front app")
	}
	j := strings.Index(s[i+1:], `"`)
	if j < 0 {
		return "", errors.New("no front app")
	}
	return s[i+1 : i+1+j], nil
}

const tabScript = `tell application "Terminal" to get tty of selected tab of front window`

func selectedTab(ctx context.Context, run github.Runner) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	out, err := run(ctx, "/usr/bin/osascript", "-e", tabScript)
	if err != nil {
		return "", err
	}
	return strings.TrimPrefix(strings.TrimSpace(string(out)), "/dev/"), nil
}

// typedTty is the session tty read most recently: input from the keyboard updates a terminal's access time, so
// typing in a tab shows here without asking Terminal.
func typedTty(ttys []string) string {
	best, bestAt := "", int64(0)
	for _, t := range ttys {
		var st syscall.Stat_t
		if syscall.Stat("/dev/"+t, &st) != nil {
			continue
		}
		if at := st.Atimespec.Nano(); at > bestAt {
			best, bestAt = t, at
		}
	}
	return best
}

func (h *Hub) focusLoop(ctx context.Context, send func(func(*Hub)), kick <-chan struct{}) {
	var lastApp, lastTyped string
	var tabAt, readAt time.Time
	every(ctx, focusEvery, kick, func(kicked bool) {
		if !kicked && h.quiet() && time.Since(readAt) < QuietEvery {
			return // nobody can see the deck: once a minute, or when asked
		}
		readAt = time.Now()
		app, err := FrontApp(ctx, h.cfg.Run)
		if err != nil {
			send(func(h *Hub) { h.mark("focus", false, err) })
			return
		}
		h.mu.Lock()
		var ttys []string
		for _, s := range h.sessions {
			if s.Tty != "" {
				ttys = append(ttys, s.Tty)
			}
		}
		h.mu.Unlock()
		typed := typedTty(ttys)
		tty := ""
		now := time.Now()
		if app == "Terminal" {
			if kicked || app != lastApp || typed != lastTyped || now.Sub(tabAt) >= tabSafetyEvery {
				if t, err := selectedTab(ctx, h.cfg.Run); err == nil {
					tty, tabAt = t, now
				}
			} else {
				tty = "" // unchanged; keep the last read below
			}
		}
		lastApp, lastTyped = app, typed
		send(func(h *Hub) {
			h.focus.App, h.focus.At = app, h.cfg.Now()
			if app != "Terminal" {
				h.focus.Tty = ""
			} else if tty != "" {
				h.focus.Tty, h.focus.TabAt = tty, h.cfg.Now()
			}
			h.mark("focus", true, nil)
		})
	})
}

// claudeBin finds the claude CLI: the Stream Deck app starts plugins with a short PATH.
func claudeBin(home string) string {
	for _, p := range []string{filepath.Join(home, ".local/bin/claude"), "/opt/homebrew/bin/claude", "/usr/local/bin/claude"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return "claude"
}

func (h *Hub) agentsLoop(ctx context.Context, send func(func(*Hub)), kick <-chan struct{}) {
	bin := claudeBin(h.cfg.Home)
	every(ctx, agentsEvery, kick, func(bool) {
		cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		out, err := h.cfg.Run(cctx, bin, "agents", "--json")
		cancel()
		var as []Agent
		if err == nil {
			err = json.Unmarshal(out, &as)
		}
		send(func(h *Hub) {
			if err != nil {
				h.mark("agents", false, err)
				return
			}
			h.applyAgents(as)
			h.mark("agents", true, nil)
		})
	})
}

// backgroundMaxAge: a background job takes part only while it is younger than this (the critic's August ghost rule).
const backgroundMaxAge = 24 * time.Hour

func (h *Hub) applyAgents(as []Agent) {
	live := map[string]bool{}
	for i := range as {
		a := as[i]
		if !ValidSessionID(a.SessionID) {
			continue
		}
		live[a.SessionID] = true
		if s := h.sessions[a.SessionID]; s != nil {
			s.Agent = &a
			continue
		}
		if a.Kind != "background" || h.cfg.Now().Sub(time.UnixMilli(a.StartedAt)) > backgroundMaxAge {
			continue // interactive sessions come from the registry; old background jobs are ghosts
		}
		s := &Session{Agent: &a, Model: model.New(a.SessionID), FirstSeen: h.cfg.Now()}
		s.Reg.Cwd, s.Reg.Name, s.Reg.Kind = a.Cwd, a.Name, a.Kind
		h.sessions[a.SessionID] = s
		h.attach(s)
	}
	for id, s := range h.sessions {
		if s.Reg.Pid == 0 && s.Agent != nil && !live[id] {
			h.drop(id)
		}
	}
}

// prKeys are the PRs worth reading: the newest twelve each session mentions, and every PR an offered gate names.
func (h *Hub) prKeys() (keys, gateKeys []string) {
	seen := map[string]bool{}
	add := func(k string) {
		if k != "" && !seen[k] {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	for _, id := range h.ids() {
		s := h.sessions[id]
		for _, g := range gatesOf(s) {
			for _, k := range g.Keys() {
				if k != "" && !slices.Contains(gateKeys, k) {
					gateKeys = append(gateKeys, k)
				}
				add(k)
			}
		}
		type pr struct {
			k  string
			at time.Time
		}
		var prs []pr
		for k, v := range s.Model.PRs {
			prs = append(prs, pr{k, v.At})
		}
		sort.Slice(prs, func(i, j int) bool { return prs[i].at.After(prs[j].at) })
		for i := 0; i < len(prs) && i < 12; i++ {
			add(prs[i].k)
		}
	}
	return keys, gateKeys
}

// prKeep is how long a PR no chat names any more stays in the hub after its last read: long enough for an apply the
// deck still settles (device.ApplyMax, 10 minutes) to see it.
const prKeep = 15 * time.Minute

// dropOldPRs lets go of the PRs no chat or gate names now and none read within prKeep. The hub kept every PR the run
// ever read, copied every frame and sent whole to every extension, and an extension went on seeing a merged PR as open
// (growth review of 2026-12-12, S1).
func (h *Hub) dropOldPRs(now time.Time) {
	keys, gateKeys := h.prKeys()
	named := make(map[string]bool, len(keys)+len(gateKeys))
	for _, k := range append(keys, gateKeys...) {
		named[k] = true
	}
	for k, v := range h.prs {
		if !named[k] && now.Sub(v.ReadAt) > prKeep {
			delete(h.prs, k)
			github.Forget(k)
		}
	}
}

// runKeys are the runs that offered deploy gates name (keys), and among them those GitHub last said wait for your
// approval (waiting), which are read as often as an offered gate's PR.
func (h *Hub) runKeys() (keys, waiting []string) {
	seen := map[string]bool{}
	for _, id := range h.ids() {
		for _, g := range gatesOf(h.sessions[id]) {
			k := g.RunKey()
			if k == "" || seen[k] {
				continue
			}
			seen[k] = true
			keys = append(keys, k)
			if r, ok := h.runs[k]; ok && len(r.Yours()) > 0 {
				waiting = append(waiting, k)
			}
		}
	}
	return keys, waiting
}

// githubPlan decides which PRs the GitHub loop reads: a PR a chat just named at once, the PRs of offered gates every
// githubGateEvery, and the rest every githubEvery, except merged PRs, which cannot change. Reading every PR every 15 s
// while any command was offered cost about 400 MB an hour at 60 PRs (audit 2026-12-08), and a chat's whole transcript
// names many more.
type githubPlan struct {
	lastAll, lastGate time.Time
	asked             map[string]bool // the keys read, or tried, among the last ones named
	quiet             bool            // nobody can see the deck: gates' PRs wait for the read of all, each minute
}

// kick makes the next pass read every PR.
func (p *githubPlan) kick() { p.lastAll = time.Time{} }

// next is the PRs to read now: keys are all the PRs named, gateKeys those of offered gates, merged says which were
// merged when last read.
func (p *githubPlan) next(now time.Time, keys, gateKeys []string, merged func(string) bool) []string {
	var want []string
	in := map[string]bool{}
	add := func(k string) {
		if !in[k] {
			in[k] = true
			want = append(want, k)
		}
	}
	switch {
	case now.Sub(p.lastAll) >= githubEvery:
		for _, k := range keys {
			if !merged(k) {
				add(k)
			}
		}
		p.lastAll, p.lastGate = now, now
	case len(gateKeys) > 0 && !p.quiet && now.Sub(p.lastGate) >= githubGateEvery:
		for _, k := range gateKeys {
			add(k)
		}
		p.lastGate = now
	}
	asked := make(map[string]bool, len(keys))
	for _, k := range keys {
		if !p.asked[k] {
			add(k)
		}
		asked[k] = true
	}
	p.asked = asked
	return want
}

func (h *Hub) githubLoop(ctx context.Context, send func(func(*Hub)), kick <-chan struct{}) {
	var plan, runPlan githubPlan // runPlan reads the runs chats linked to, as plan does PRs: a completed run is done
	lastErr, lastRunErr := "", ""
	t := time.NewTicker(time.Second) // checks whether a read is due; a read itself is rare
	defer t.Stop()
	for {
		h.mu.Lock()
		keys, gateKeys := h.prKeys()
		merged := map[string]bool{}
		for _, k := range keys {
			if p, ok := h.prs[k]; ok && p.State == "MERGED" {
				merged[k] = true
			}
		}
		runKeys, waiting := h.runKeys()
		completed := map[string]bool{}
		for _, k := range runKeys {
			if r, ok := h.runs[k]; ok && r.Status == "completed" {
				completed[k] = true
			}
		}
		h.mu.Unlock()
		plan.quiet = h.quiet()
		runPlan.quiet = plan.quiet
		if want := runPlan.next(time.Now(), runKeys, waiting, func(k string) bool { return completed[k] }); len(want) > 0 {
			runs, err := github.FetchRuns(ctx, h.cfg.Run, want, h.cfg.Now())
			if msg := errText(err); msg != lastRunErr {
				if msg != "" {
					h.cfg.Log("github: %s", msg)
				}
				lastRunErr = msg
			}
			send(func(h *Hub) {
				maps.Copy(h.runs, runs)
				keep, _ := h.runKeys()
				for k := range h.runs {
					if !slices.Contains(keep, k) { // no chat offers it any more
						delete(h.runs, k)
					}
				}
			})
		}
		if want := plan.next(time.Now(), keys, gateKeys, func(k string) bool { return merged[k] }); len(want) > 0 {
			prs, err := github.Fetch(ctx, h.cfg.Run, want, h.cfg.Now())
			if msg := errText(err); msg != lastErr {
				if msg != "" {
					h.cfg.Log("github: %s", msg)
				}
				lastErr = msg
			}
			send(func(h *Hub) {
				for k, v := range prs {
					v.Ready = gates.Ready(&v)
					h.prs[k] = v
				}
				h.dropOldPRs(h.cfg.Now())
				// Some PRs read is a good read: each PR keeps its own read time, which the gates check.
				h.mark("github", err == nil || len(prs) > 0, err)
			})
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-kick:
			plan.kick()
			runPlan.kick()
		}
	}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// watchDesk watches the SSO token cache and the usage feed: both change rarely, and both are files.
func (h *Hub) watchDesk() {
	for _, d := range []string{filepath.Join(h.cfg.Home, ".aws", "sso", "cache"), filepath.Join(h.cfg.Home, ".deckd")} {
		if _, err := os.Stat(d); err == nil && h.w != nil {
			_ = h.w.Add(d)
		}
	}
	h.mu.Lock()
	h.readSSO()
	h.readUsage()
	h.mu.Unlock()
}

func (h *Hub) deskEvent(ev fsnotify.Event) bool {
	switch filepath.Dir(ev.Name) {
	case filepath.Join(h.cfg.Home, ".aws", "sso", "cache"):
		before := h.desk.SSOExpires
		h.readSSO()
		return !before.Equal(h.desk.SSOExpires)
	case filepath.Join(h.cfg.Home, ".deckd"):
		if filepath.Base(ev.Name) == "statusline.json" {
			h.readUsage()
			return true
		}
	}
	return false
}

// readSSO keeps the latest expiry among the SSO token files.
func (h *Hub) readSSO() {
	latest, err := SSOTokenEnds(h.cfg.Home)
	if err != nil {
		h.mark("sso", false, err)
		return
	}
	h.desk.SSOExpires = latest
	h.mark("sso", true, nil)
}

// SSOTokenEnds is the latest expiry among the AWS SSO token files under home. Only expiresAt is read out; the token
// is never kept or printed. It touches no hub state, so the sign-in check may call it from its own goroutine.
func SSOTokenEnds(home string) (time.Time, error) {
	dir := filepath.Join(home, ".aws", "sso", "cache")
	ents, err := os.ReadDir(dir)
	if err != nil {
		return time.Time{}, err
	}
	var latest time.Time
	for _, e := range ents {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name())) // #nosec G304 -- a file listed in ~/.aws/sso/cache; only expiresAt is kept
		if err != nil {
			continue
		}
		var m map[string]json.RawMessage
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		_, isToken := m["accessToken"]
		clear(b)
		var exp string
		if isToken && json.Unmarshal(m["expiresAt"], &exp) == nil {
			if t, err := time.Parse(time.RFC3339, exp); err == nil && t.After(latest) {
				latest = t
			}
		}
		clear(m)
	}
	return latest, nil
}

// toTime reads a reset time given as epoch seconds, epoch milliseconds or an ISO string.
func toTime(raw json.RawMessage) time.Time {
	var f float64
	if json.Unmarshal(raw, &f) == nil {
		if f < 1e12 {
			return time.UnixMilli(int64(f * 1000))
		}
		return time.UnixMilli(int64(f))
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		t, _ := time.Parse(time.RFC3339, s)
		return t
	}
	return time.Time{}
}

// extraUsage says whether extra usage is on for the Claude account: oauthAccount.hasExtraUsageEnabled in
// ~/.claude.json, the one field deckd reads from that file. Claude Code does not pass it to status lines. The file is
// some 400 KB, so it is read again only when it changes. Called with mu held.
func (h *Hub) extraUsage() bool {
	p := filepath.Join(h.cfg.Home, ".claude.json")
	fi, err := os.Stat(p)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > 16<<20 {
		h.extra = extraRead{}
		return false
	}
	if fi.ModTime().Equal(h.extra.mod) && fi.Size() == h.extra.size {
		return h.extra.on
	}
	h.extra = extraRead{mod: fi.ModTime(), size: fi.Size()}
	f, err := os.Open(p) // #nosec G304 -- Claude Code's own settings file in your home folder; one field is kept
	if err != nil {
		return false
	}
	defer f.Close()
	var j struct {
		Account struct {
			Extra bool `json:"hasExtraUsageEnabled"`
		} `json:"oauthAccount"`
	}
	if json.NewDecoder(f).Decode(&j) == nil {
		h.extra.on = j.Account.Extra
	}
	return h.extra.on
}

// extraRead is the last read of ~/.claude.json's extra usage field, and the file it came from.
type extraRead struct {
	mod  time.Time
	size int64
	on   bool
}

func (h *Hub) readUsage() {
	p := filepath.Join(h.cfg.Home, ".deckd", "statusline.json")
	b, err := os.ReadFile(p) // #nosec G304 -- the deck's own usage feed in ~/.deckd
	if err != nil {
		h.usage = nil
		h.mark("usage", false, errors.New("no feed"))
		return
	}
	fi, _ := os.Stat(p)
	var j struct {
		RateLimits struct {
			SevenDay *struct {
				Used     float64         `json:"used_percentage"`
				ResetsAt json.RawMessage `json:"resets_at"`
			} `json:"seven_day"`
			FiveHour *struct {
				Used     float64         `json:"used_percentage"`
				ResetsAt json.RawMessage `json:"resets_at"`
			} `json:"five_hour"`
			SpendLimit *struct {
				Used     float64         `json:"used_percentage"`
				ResetsAt json.RawMessage `json:"resets_at"`
				UsedUSD  *float64        `json:"used_usd"`
				LimitUSD *float64        `json:"limit_usd"`
				Period   string          `json:"period"`
			} `json:"spend_limit"`
		} `json:"rate_limits"`
	}
	if json.Unmarshal(b, &j) != nil || j.RateLimits.SevenDay == nil && j.RateLimits.SpendLimit == nil {
		h.usage = nil
		h.mark("usage", false, errors.New("no weekly figure or spend limit"))
		return
	}
	u := &Usage{NoWeek: true, Extra: h.extraUsage()}
	if w := j.RateLimits.SevenDay; w != nil {
		u.Pct, u.ResetsAt, u.NoWeek = int(w.Used+0.5), toTime(w.ResetsAt), false
	}
	if s := j.RateLimits.SpendLimit; s != nil {
		u.Spend = &Spend{Pct: int(s.Used + 0.5), UsedUSD: s.UsedUSD, LimitUSD: s.LimitUSD, Period: s.Period, ResetsAt: toTime(s.ResetsAt)}
	}
	if fi != nil {
		u.At = fi.ModTime()
	}
	if f := j.RateLimits.FiveHour; f != nil {
		v := int(f.Used + 0.5)
		u.Five, u.FiveResetsAt = &v, toTime(f.ResetsAt)
	}
	h.usage = u
	h.sources["usage"].At, h.sources["usage"].OK = u.At, true
}
