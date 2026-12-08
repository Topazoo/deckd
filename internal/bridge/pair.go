package bridge

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"regexp"
	"time"

	"github.com/coder/websocket"

	"github.com/topazoo/deckd/internal/pairing"
)

// Pairing. Only a browser sets a connection's Origin honestly: any other program on this Mac can claim the
// extension's, and any program that takes the port first hears the call's address and can press its buttons. So the
// extension and deckd share a key, written by deckd install beside the extension's files (pairing.KeyFile), and each proves
// it holds the key before the other says anything:
//
//	extension -> deckd   {"type":"hello","nonce":Ne}
//	deckd -> extension   {"type":"hello","nonce":Nd,"proof":HMAC(key, "deckd server|"+Ne+"|"+Nd)}
//	extension -> deckd   {"type":"auth","proof":HMAC(key, "deckd extension|"+Nd+"|"+Ne)}
//
// deckd proves first, so the extension reports nothing to, and takes no press from, a program without the key. Each
// side's fresh nonce makes an old proof useless, and the fixed words keep one side's proof from serving as the
// other's. HMAC is SHA-256; nonces are 16 random bytes and proofs 32, both in unpadded base64url. The key never
// crosses the connection.

const (
	refusedFor = 30 * time.Second // an extension retries every 10 s while a call tab is open
	pairWait   = 5 * time.Second  // how long a connection has to pair before it is closed
)

var nonceRx = regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`)

func nonce() (string, error) {
	n := make([]byte, 16)
	if _, err := rand.Read(n); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(n), nil
}

// pair runs deckd's side of the pairing on a new connection, within b.pairWait. It reports whether the other end
// proved it holds the key.
func (b *Bridge) pair(ctx context.Context, c *websocket.Conn) bool {
	if len(b.Key) != pairing.KeyLen {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, b.pairWait)
	defer cancel()
	var hello struct {
		Type  string `json:"type"`
		Nonce string `json:"nonce"`
	}
	if _, data, err := c.Read(ctx); err != nil || json.Unmarshal(data, &hello) != nil || hello.Type != "hello" || !nonceRx.MatchString(hello.Nonce) {
		return false
	}
	mine, err := nonce()
	if err != nil {
		return false
	}
	msg, _ := json.Marshal(map[string]string{"type": "hello", "nonce": mine, "proof": pairing.Prove(b.Key, pairing.ServerSays, hello.Nonce, mine)})
	if c.Write(ctx, websocket.MessageText, msg) != nil {
		return false
	}
	var auth struct {
		Type  string `json:"type"`
		Proof string `json:"proof"`
	}
	if _, data, err := c.Read(ctx); err != nil || json.Unmarshal(data, &auth) != nil || auth.Type != "auth" {
		return false
	}
	return pairing.Same(auth.Proof, pairing.Prove(b.Key, pairing.ExtensionSays, mine, hello.Nonce))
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
			"program): deckd install -yes writes the extension with its key; load or reload it from there")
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
