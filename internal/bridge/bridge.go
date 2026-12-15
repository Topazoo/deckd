// Package bridge is deckd's end of the deckd calls browser extension (integrations/browser-extension). Google Meet
// and Microsoft Teams on the web run in a browser tab, where AppleScript cannot see their buttons; the extension
// reads a call's mic, camera, hand, share and leave buttons, presses them when deckd asks, and talks to deckd over a
// WebSocket on 127.0.0.1.
//
// Only that extension may connect. The server listens on the loopback address only and takes a connection only when
// its Origin is the extension's: a browser sets the Origin of a connection itself, so no web page can claim to be
// the extension. A program that is not a browser can send any Origin, so each connection must also prove it holds
// its browser's key, after deckd has proved it first, and a browser gets a key only by pairing with a hold on the
// deck (pair.go). Every message is checked against fixed values and
// dropped if it is anything else. Each browser
// with the extension holds its own connection; the call the deck shows is the one a browser reports as joined.
// This is one of the three packages allowed to reach the network (package app's boundary test).
package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/pairing"
)

const (
	// Port is the loopback port the extension connects to.
	Port = 47391
	// ExtensionID is the extension's id as deckd writes it to a folder a browser loads unpacked: fixed by the public
	// key in its manifest.
	ExtensionID = "mfmmeepamehpdbhebaonjpgcnfgmabmf"
	// StoreExtensionID is the Chrome Web Store copy's id: the store gives its copy a key of its own.
	StoreExtensionID = "fkkacheaknlijmbenbdadndfkdhdgodn"

	fresh        = 25 * time.Second // a report counts this long; the extension reports on change and every 10 s
	maxMessage   = 4096             // one message from the extension; a report is about 200 bytes
	maxConns     = 4                // one per browser with the extension; more are refused
	maxPerSecond = 20               // messages a connection may send in a second; the extension sends a few
)

// retryEvery is how often Serve tries a port that is in use again.
var retryEvery = 2 * time.Second

// teamsLink is Microsoft Teams on the web: work and school accounts at teams.cloud.microsoft (and the older
// teams.microsoft.com), personal ones at teams.live.com.
var teamsLink = regexp.MustCompile(`^https://teams\.(?:cloud\.microsoft|microsoft\.com|live\.com)/[^\s]*$`)

// report is what the extension says about the call tab it watches in one browser.
type report struct {
	Protocol  int    `json:"protocol,omitempty"`
	ReloadTab bool   `json:"reloadTab,omitempty"`
	Ambiguous bool   `json:"ambiguous,omitempty"`
	Session   string `json:"session,omitempty"`
	Type      string `json:"type"`
	App       string `json:"app"` // "meet" or "teams"
	URL       string `json:"url"` // the meeting page, without its query
	Joined    bool   `json:"joined"`
	Mic       string `json:"mic"`  // "on", "off", or "" when the page did not say
	Cam       string `json:"cam"`  // the same
	Hand      string `json:"hand"` // "up", "down", or ""
	Share     string `json:"share"`
	Focus     bool   `json:"focus"`
	Leave     bool   `json:"leave"`
}

// conn is one browser's connection.
type conn struct {
	target string
	send   chan []byte
	last   report
	at     time.Time
	win    time.Time // the start of the current one-second window
	count  int       // messages in that window
}

// Bridge is deckd's end of the extension's connections.
type Bridge struct {
	sequence  uint64   // assigned per tab session under mu
	ids       []string // the extension ids a connection's Origin may name
	now       func() time.Time
	kick      func()
	pairWait  time.Duration
	pairFor   time.Duration // how long a browser waits for the deck's hold (pairFor; tests shorten it)
	pairQuiet time.Duration // after an unheld pairing, how long the next waits (pairQuiet)

	// Key is the key file older copies of the extension read (pairing.ReadKey), and Pairings the keys made by pairing
	// on the deck, one per browser. With neither, Serve listens for nothing: no extension could pair.
	Key      []byte
	Pairings *pairing.Store

	// Log, when set, gets one line when the first browser connects and one when the last goes: deckd doctor reads
	// them from the deck's log to say whether the extension ever reached the deck.
	Log func(format string, a ...any)

	mu          sync.Mutex
	conns       map[*conn]bool
	open        int       // paired connections not yet closed
	pairing     int       // connections still pairing
	refusedAt   time.Time // the last connection that did not pair
	refusedSaid bool      // the log said so since the last pairing

	waiting        *waiting  // the browser waiting for the deck's hold to pair, if any
	pairQuietUntil time.Time // no new pairing before this: the last one went unheld
}

// ExtensionIDs are the copies of the extension deckd takes a connection from: the one loaded from deckd's folder and
// the Chrome Web Store's. Each browser still pairs on the deck.
var ExtensionIDs = []string{ExtensionID, StoreExtensionID}

// New makes a bridge that accepts the extension with one of the given ids; kick runs when the call the deck sees
// changes.
func New(ids []string, kick func()) *Bridge {
	return &Bridge{ids: append([]string(nil), ids...), now: time.Now, kick: kick, pairWait: pairWait,
		pairFor: pairFor, pairQuiet: pairQuiet, conns: map[*conn]bool{}}
}

// Serve listens on 127.0.0.1:port until ctx ends. With no key file and no pairing store it does not listen.
func (b *Bridge) Serve(ctx context.Context, port int) error {
	if len(b.Key) != pairing.KeyLen && b.Pairings == nil {
		if b.Log != nil {
			b.Log("calls bridge: no pairing key (deckd install -yes writes it with the browser extension): Meet and " +
				"Teams on the web stay off the deck")
		}
		return nil
	}
	// A port in use (the last run still stopping, or a preview) is tried again until it is free: the bridge gave up
	// for the whole run, 1 of 18 starts in a day (audit 2026-12-08). The first failure is logged once.
	var ln net.Listener
	for tried := false; ; tried = true {
		var err error
		if ln, err = net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port))); err == nil {
			if tried && b.Log != nil {
				b.Log("calls bridge: listening on port %d", port)
			}
			break
		}
		if !tried && b.Log != nil {
			b.Log("calls bridge: %v; trying again every %v", err, retryEvery)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(retryEvery):
		}
	}
	srv := &http.Server{Handler: b, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		_ = srv.Close()
	}()
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// ServeHTTP accepts the extension's WebSocket at /meet and nothing else.
func (b *Bridge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/meet" || !b.fromExtension(r.Header.Get("Origin")) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	b.mu.Lock()
	if len(b.conns) >= maxConns || b.pairing >= maxConns {
		b.mu.Unlock()
		http.Error(w, "busy", http.StatusServiceUnavailable)
		return
	}
	b.pairing++
	b.mu.Unlock()
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: b.ids})
	if err == nil {
		defer c.CloseNow()
		c.SetReadLimit(maxMessage)
	}
	res := notPaired
	if err == nil {
		res = b.pair(r.Context(), c)
	}
	b.mu.Lock()
	b.pairing--
	b.mu.Unlock()
	if err != nil {
		return
	}
	switch res {
	case settled:
		_ = c.Close(websocket.StatusNormalClosure, "")
		return
	case notPaired:
		b.refused()
		_ = c.Close(websocket.StatusPolicyViolation, "not paired")
		return
	}

	cn := &conn{send: make(chan []byte, 4)}
	b.mu.Lock()
	if len(b.conns) >= maxConns {
		b.mu.Unlock()
		_ = c.Close(websocket.StatusTryAgainLater, "busy")
		return
	}
	b.conns[cn] = true
	b.refusedSaid = false
	b.mu.Unlock()
	defer b.drop(cn)
	b.opened(1)
	defer b.opened(-1)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case m := <-cn.send:
				wctx, wcancel := context.WithTimeout(ctx, 5*time.Second)
				err := c.Write(wctx, websocket.MessageText, m)
				wcancel()
				if err != nil {
					cancel()
					return
				}
			}
		}
	}()
	for {
		_, data, err := c.Read(ctx)
		if err != nil {
			return
		}
		b.receive(cn, data)
	}
}

// opened counts the open connections. When the first opens or the last closes it logs that and kicks the deck, so a
// Meet tab's key can say whether the extension is there at all.
func (b *Bridge) opened(d int) {
	b.mu.Lock()
	b.open += d
	n := b.open
	b.mu.Unlock()
	if (d > 0 && n == 1) || (d < 0 && n == 0) {
		if b.Log != nil {
			b.Log("calls extension: %s", map[bool]string{true: "connected", false: "disconnected"}[n > 0])
		}
		if b.kick != nil {
			b.kick()
		}
	}
}

// Connected says whether any browser's extension is connected, with or without a call (apps.CallSource).
func (b *Bridge) Connected() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.open > 0
}

// fromExtension says whether an Origin is one of the extension's copies: chrome-extension:// and one of its ids.
func (b *Bridge) fromExtension(origin string) bool {
	id := ExtensionIDOf(origin)
	return id != origin && slices.Contains(b.ids, id)
}

// ExtensionIDOf is the host part of a chrome-extension:// origin.
func ExtensionIDOf(origin string) string {
	const scheme = "chrome-extension://"
	if len(origin) > len(scheme) && origin[:len(scheme)] == scheme {
		return origin[len(scheme):]
	}
	return origin
}

// drop forgets a connection that closed.
func (b *Bridge) drop(cn *conn) {
	b.mu.Lock()
	before := b.seen()
	delete(b.conns, cn)
	changed := b.seen() != before
	b.mu.Unlock()
	if changed && b.kick != nil {
		b.kick()
	}
}

// receive takes one message from a connection. Anything that is not a well-formed report is dropped, and so is a
// connection's 21st message in one second.
func (b *Bridge) receive(cn *conn, data []byte) {
	now := b.now()
	var m report
	if json.Unmarshal(data, &m) != nil || m.Type != "state" {
		return
	}
	switch {
	case m.Ambiguous:
		m = report{Type: "state", Ambiguous: true}
	case m.Session != "" && !apps.ValidTabID(m.Session):
		return
	case m.URL == "":
		m = report{Type: "state", Protocol: m.Protocol, ReloadTab: m.ReloadTab}
	case m.App == "meet" && apps.MeetLink.MatchString(m.URL):
	case m.App == "teams" && teamsLink.MatchString(m.URL):
	default:
		return
	}
	if !oneOf(m.Mic, "", "on", "off") || !oneOf(m.Cam, "", "on", "off") || !oneOf(m.Hand, "", "up", "down") ||
		!oneOf(m.Share, "", "on", "off") || m.Share != "" && !m.Joined {
		return
	}
	b.mu.Lock()
	if now.Sub(cn.win) >= time.Second {
		cn.win, cn.count = now, 0
	}
	cn.count++
	if cn.count > maxPerSecond || !b.conns[cn] {
		b.mu.Unlock()
		return
	}
	before := b.seen()
	previous := cn.last
	if cn.target == "" || now.Sub(cn.at) > fresh || m.Session != previous.Session || m.ReloadTab != previous.ReloadTab || m.App != previous.App || m.Joined != previous.Joined || m.URL != previous.URL || m.Ambiguous != previous.Ambiguous {
		b.sequence++
		cn.target = "bridge:" + strconv.FormatUint(b.sequence, 10)
	}
	cn.last, cn.at = m, now
	changed := b.seen() != before
	b.mu.Unlock()
	if changed && b.kick != nil {
		b.kick()
	}
}

// pick returns at most one joined connection. A browser with multiple
// joined tabs blocks all controls, including those on other connections.
// Recency breaks ties between unjoined navigation pages only. Hold b.mu.
func (b *Bridge) pick() (*conn, bool) {
	now := b.now()
	var best *conn
	for cn := range b.conns {
		if now.Before(cn.at) || now.Sub(cn.at) > fresh {
			continue
		}
		if cn.last.Ambiguous {
			return nil, true
		}
		if cn.last.URL == "" {
			continue
		}
		if cn.last.Joined && best != nil && best.last.Joined {
			return nil, true
		}
		if best == nil || cn.last.Joined || !best.last.Joined && cn.at.After(best.at) {
			best = cn
		}
	}
	return best, false
}

// Include the route identity when comparing snapshots, even on the same URL.
func (b *Bridge) seen() report {
	cn, multiple := b.pick()
	if multiple {
		return report{Ambiguous: true}
	}
	if cn == nil {
		return report{}
	}
	m := cn.last
	m.Session = cn.target
	return m
}

func oneOf(s string, ok ...string) bool {
	for _, o := range ok {
		if s == o {
			return true
		}
	}
	return false
}

// Call is the call a browser reports, if a report is fresh and on a call page (apps.CallSource).
func (b *Bridge) Call() (apps.Call, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	cn, multiple := b.pick()
	if multiple {
		return apps.MultipleCalls(), true
	}
	if cn == nil {
		return apps.Call{}, false
	}
	return cn.call(), true
}

// A 0.4.1 worker ignores URL and state constraints. A 0.5 worker can also
// still have an older content script connected in a tab opened before reload.
// Keep either in the joined count, but expose no controls.
func (m report) reload() string {
	if m.Ambiguous {
		return ""
	}
	if m.ReloadTab {
		return apps.ReloadTab
	}
	if m.Session == "" && (m.URL != "" || m.Protocol != 5) {
		return apps.ReloadExtension
	}
	return ""
}

// ReloadNeeded distinguishes a paired legacy worker on a landing page
// from a current worker with no active call. No page is opened or reloaded.
func (b *Bridge) ReloadNeeded() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.now()
	var reason string
	for cn := range b.conns {
		if cn.at.IsZero() || now.Before(cn.at) || now.Sub(cn.at) > fresh {
			continue
		}
		switch cn.last.reload() {
		case apps.ReloadExtension:
			return apps.ReloadExtension
		case apps.ReloadTab:
			reason = apps.ReloadTab
		}
	}
	return reason
}

func (cn *conn) call() apps.Call {
	m := cn.last
	if reason := m.reload(); reason != "" {
		return apps.Call{Target: cn.target, App: m.App, Joined: m.Joined, Err: reason}
	}
	return apps.Call{Target: cn.target, App: m.App, URL: m.URL, Joined: m.Joined, Mic: m.Mic, Cam: m.Cam, Hand: m.Hand,
		Share: m.Share, Focus: m.Focus, Leave: m.Leave}
}

// Press asks the browser with the call to press one of its buttons (apps.CallSource).
func (b *Bridge) Press(ctl apps.Control) error {
	return b.press(nil, ctl)
}

// PressFor checks what the deck showed against the latest report and sends the
// same constraints to the browser, where the tab may have changed again.
func (b *Bridge) PressFor(c apps.Call, ctl apps.Control) error {
	return b.press(&c, ctl)
}

func (b *Bridge) press(expected *apps.Call, ctl apps.Control) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	cn, multiple := b.pick()
	if multiple {
		return apps.ErrMultipleCalls
	}
	if cn == nil {
		return errors.New("NO CALL")
	}
	c := cn.call()
	if c.NeedsReload() {
		return errors.New(c.Err)
	}
	if !c.Joined && ctl != apps.Focus {
		return errors.New("NO CALL")
	}
	m := map[string]string{"type": "press", "control": string(ctl), "session": cn.last.Session}

	if expected != nil && (c.Target != expected.Target || c.App != expected.App || c.URL != expected.URL || c.Joined != expected.Joined ||
		c.StateOf(ctl) != expected.StateOf(ctl)) {
		return errors.New("CALL CHANGED")
	}
	switch ctl {
	case apps.Leave:
		if !c.Leave {
			return errors.New("NOT THERE")
		}
	case apps.Focus:
		if !c.Focus {
			return errors.New("NO TAB")
		}
	default:
		if c.StateOf(ctl) == "" {
			return errors.New("NOT THERE")
		}
		m["from"] = c.StateOf(ctl)
	}
	m["url"] = c.URL
	msg, _ := json.Marshal(m)
	select {
	case cn.send <- msg:
		return nil
	default:
		return errors.New("BUSY")
	}
}
