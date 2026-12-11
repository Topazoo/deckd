package bridge

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/coder/websocket"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/pairing"
)

// Pairing. Only a browser sets a connection's Origin honestly: any other program on this Mac can claim the
// extension's, and any program that takes the port first hears the call's address and can press its buttons. So each
// browser and deckd share a key, and each side proves it holds the key before the other says anything:
//
//	extension -> deckd   {"type":"hello","nonce":Ne,"id":I}
//	deckd -> extension   {"type":"hello","nonce":Nd,"proof":HMAC(key, "deckd server|"+Ne+"|"+Nd)}
//	extension -> deckd   {"type":"auth","proof":HMAC(key, "deckd extension|"+Nd+"|"+Ne)}
//
// deckd proves first, so the extension reports nothing to, and takes no press from, a program without the key. Each
// side's fresh nonce makes an old proof useless, and the fixed words keep one side's proof from serving as the
// other's. HMAC is SHA-256; nonces are 16 random bytes and proofs 32, both in unpadded base64url. The key never
// crosses the connection.
//
// The key comes from pairing on the deck. A browser without one sends {"type":"pair","nonce":Ne,"pub":P,"browser":B}
// with its P-256 public key; deckd answers {"type":"pair","nonce":Nd,"pub":Q} and shows the six digits both sides
// work out (package pairing) on a key, which the extension's page shows too. A hold on that key, within pairFor,
// keeps the key and answers {"type":"paired","id":I,"proof":HMAC(key, "deckd paired|"+I+"|"+Ne+"|"+Nd)}; the browser
// keeps I and its key and connects again with hello. An id deckd does not keep gets {"type":"unpaired"}, so the browser
// pairs again. A hello with no id is an older copy of the extension, which reads the key file deckd install wrote
// beside it (pairing.KeyFile); deckd still takes it while that file is there.

const (
	refusedFor = 30 * time.Second // an extension retries every 10 s while a call tab is open
	pairWait   = 5 * time.Second  // how long a connection has to pair before it is closed
	pairFor    = 2 * time.Minute  // how long a browser waits for the deck's hold
	pairQuiet  = 10 * time.Second // after a pairing nobody held, how long the next has to wait: no prompt after prompt
)

var nonceRx = regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`)

func nonce() (string, error) {
	n := make([]byte, 16)
	if _, err := rand.Read(n); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(n), nil
}

// first is a connection's first message.
type first struct {
	Type    string `json:"type"`
	Nonce   string `json:"nonce"`
	ID      string `json:"id"`      // hello, once paired on the deck
	Pub     string `json:"pub"`     // pair: the extension's P-256 public key, uncompressed, unpadded base64url
	Browser string `json:"browser"` // pair: what the extension runs in, as it says
}

// result is how a connection's first exchange ended.
type result int

const (
	notPaired result = iota // nothing proved: an older copy, or another program
	paired                  // proved: the connection carries the call
	settled                 // a pairing on the deck ended, or deckd sent the browser to pair again: close, refusing nothing
)

// waiting is a browser waiting for the deck's hold: the code it shows, what it says it runs in, and the hold.
type waiting struct {
	code, browser string
	held          chan struct{} // closed by Accept
}

// pair runs deckd's side of a new connection's first exchange.
func (b *Bridge) pair(ctx context.Context, c *websocket.Conn) result {
	hctx, cancel := context.WithTimeout(ctx, b.pairWait)
	defer cancel()
	var m first
	if _, data, err := c.Read(hctx); err != nil || json.Unmarshal(data, &m) != nil || !nonceRx.MatchString(m.Nonce) {
		return notPaired
	}
	switch m.Type {
	case "pair":
		return b.pairOnDeck(ctx, c, m)
	case "hello":
	default:
		return notPaired
	}
	key := b.Key
	if m.ID != "" {
		var ok bool
		if b.Pairings != nil {
			key, ok = b.Pairings.Key(m.ID)
		}
		if !ok {
			_ = send(hctx, c, map[string]string{"type": "unpaired"})
			return settled
		}
	}
	if len(key) != pairing.KeyLen {
		return notPaired
	}
	mine, err := nonce()
	if err != nil {
		return notPaired
	}
	if send(hctx, c, map[string]string{"type": "hello", "nonce": mine, "proof": pairing.Prove(key, pairing.ServerSays, m.Nonce, mine)}) != nil {
		return notPaired
	}
	var auth struct {
		Type  string `json:"type"`
		Proof string `json:"proof"`
	}
	if _, data, err := c.Read(hctx); err != nil || json.Unmarshal(data, &auth) != nil || auth.Type != "auth" ||
		!pairing.Same(auth.Proof, pairing.Prove(key, pairing.ExtensionSays, mine, m.Nonce)) {
		return notPaired
	}
	return paired
}

// pairOnDeck is a browser asking to pair: the deck shows its code until a hold, the browser leaving, or pairFor.
func (b *Bridge) pairOnDeck(ctx context.Context, c *websocket.Conn, m first) result {
	raw, err := base64.RawURLEncoding.DecodeString(m.Pub)
	if err != nil || b.Pairings == nil {
		return notPaired
	}
	theirs, err := ecdh.P256().NewPublicKey(raw)
	if err != nil {
		return notPaired
	}
	b.mu.Lock()
	if b.waiting != nil || b.now().Before(b.pairQuietUntil) {
		b.mu.Unlock()
		_ = send(ctx, c, map[string]string{"type": "busy"}) // another is waiting, or one just went unheld
		return settled
	}
	ours, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		b.mu.Unlock()
		return notPaired
	}
	z, err := ours.ECDH(theirs)
	mine, nerr := nonce()
	if err != nil || nerr != nil {
		b.mu.Unlock()
		return notPaired
	}
	pub := base64.RawURLEncoding.EncodeToString(ours.PublicKey().Bytes())
	t := pairing.Transcript(m.Pub, pub, m.Nonce, mine)
	w := &waiting{code: pairing.Code(z, t), browser: browserName(m.Browser), held: make(chan struct{})}
	b.waiting = w
	b.mu.Unlock()
	accepted := false
	defer func() {
		b.mu.Lock()
		if b.waiting == w {
			b.waiting = nil
		}
		if !accepted {
			b.pairQuietUntil = b.now().Add(b.pairQuiet)
		}
		b.mu.Unlock()
		if b.kick != nil {
			b.kick()
		}
	}()
	if b.kick != nil {
		b.kick()
	}
	if send(ctx, c, map[string]string{"type": "pair", "nonce": mine, "pub": pub}) != nil {
		return settled
	}
	gone := make(chan struct{}) // the browser closed its page or its connection; it says nothing while it waits
	go func() {
		_, _, _ = c.Read(ctx)
		close(gone)
	}()
	timer := time.NewTimer(b.pairFor)
	defer timer.Stop()
	select {
	case <-w.held:
	case <-gone:
		return settled
	case <-ctx.Done():
		return settled
	case <-timer.C:
		_ = send(ctx, c, map[string]string{"type": "refused"})
		return settled
	}
	key := pairing.Derive(z, t)
	p, err := b.Pairings.Add(key, w.browser, b.now())
	if err != nil {
		if b.Log != nil {
			b.Log("calls extension: could not keep a pairing: %v", err)
		}
		_ = send(ctx, c, map[string]string{"type": "refused"})
		return settled
	}
	accepted = true
	if b.Log != nil {
		b.Log("calls extension: paired %s on the deck", w.browser)
	}
	_ = send(ctx, c, map[string]string{"type": "paired", "id": p.ID, "proof": pairing.Prove(key, pairing.PairedSays, p.ID, m.Nonce+"|"+mine)})
	return settled
}

// Waiting is the browser waiting for the deck's hold to pair: the code both show, and what it says it runs in
// (apps.CallSource).
func (b *Bridge) Waiting() (code, browser string, ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.waiting == nil {
		return "", "", false
	}
	return b.waiting.code, b.waiting.browser, true
}

// Accept is the deck's hold on the pairing key: it pairs the waiting browser if that browser still shows code.
func (b *Bridge) Accept(code string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch w := b.waiting; {
	case w == nil:
		return apps.ErrNoPairing
	case w.code != code:
		return apps.ErrOtherCode
	default:
		select {
		case <-w.held:
		default:
			close(w.held)
		}
		return nil
	}
}

// browserName is what an extension says it runs in, kept to letters, digits and a few marks, 32 at most: it is shown
// on a key and in deckd doctor. An empty or unusable one is "a browser".
func browserName(s string) string {
	var out []rune
	for _, r := range strings.TrimSpace(s) {
		ok := r == ' ' || r == '.' || r == '-' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
		if ok && len(out) < 32 {
			out = append(out, r)
		}
	}
	if n := strings.TrimSpace(string(out)); n != "" {
		return n
	}
	return "a browser"
}

// send writes one JSON message.
func send(ctx context.Context, c *websocket.Conn, v any) error {
	msg, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return c.Write(ctx, websocket.MessageText, msg)
}

// refused notes a connection that did not pair: the deck says so for refusedFor, and the log says so once until an
// extension pairs again.
func (b *Bridge) refused() {
	b.mu.Lock()
	was := b.refusedNow()
	b.refusedAt = b.now()
	say := !b.refusedSaid
	b.refusedSaid = true
	b.mu.Unlock()
	if say && b.Log != nil {
		b.Log("calls extension: refused a connection that did not pair (an older copy of the extension, or another " +
			"program): deckd install -yes writes the extension; load or reload it from there, and pair it on the deck")
	}
	if !was && b.kick != nil {
		b.kick()
	}
}

// Refused says whether a connection failed to pair in the last 30 seconds while no paired one is open: most often
// an extension loaded before deckd's pairing, which needs loading again (apps.CallSource).
func (b *Bridge) Refused() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.refusedNow()
}

// refusedNow is Refused with b.mu held.
func (b *Bridge) refusedNow() bool {
	return b.open == 0 && !b.refusedAt.IsZero() && b.now().Sub(b.refusedAt) < refusedFor
}
