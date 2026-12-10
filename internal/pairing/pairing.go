// Package pairing is the key the deckd calls browser extension and deckd share, and the proofs each makes with it
// (package bridge runs the exchange). It reaches no network, so deckd install can make a key.
package pairing

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
)

// KeyFile is the pairing key's file in the extension's folder: {"key": "<32 bytes, unpadded base64url>"}, readable
// by its owner only. The extension reads it as one of its own files; deckd reads the same file.
const KeyFile = "pairing.json"

const (
	// KeyLen is a key's length in bytes.
	KeyLen = 32
	// ServerSays and ExtensionSays begin each side's proof, so one side's proof never serves as the other's.
	ServerSays    = "deckd server|"
	ExtensionSays = "deckd extension|"
)

// NewKey makes a pairing key file's contents.
func NewKey() ([]byte, error) {
	k := make([]byte, KeyLen)
	if _, err := rand.Read(k); err != nil {
		return nil, err
	}
	return json.Marshal(map[string]string{"key": base64.RawURLEncoding.EncodeToString(k)})
}

// ReadKey reads a pairing key file: a plain file only its owner can read or write, holding a 32-byte key.
func ReadKey(path string) ([]byte, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a plain file", path)
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("%s can be read by others (mode %o): chmod 600 it", path, fi.Mode().Perm())
	}
	f, err := os.Open(path) // #nosec G304 -- the key file in deckd's own state folder, checked above
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 1024))
	if err != nil {
		return nil, err
	}
	var v struct {
		Key string `json:"key"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	k, err := base64.RawURLEncoding.DecodeString(v.Key)
	if err != nil || len(k) != KeyLen {
		return nil, errors.New(path + " holds no 32-byte key")
	}
	return k, nil
}

// Prove is one side's proof: HMAC-SHA256 of its words and the two nonces, in unpadded base64url.
func Prove(key []byte, says, a, b string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(says + a + "|" + b))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// Same compares two proofs in constant time.
func Same(a, b string) bool { return hmac.Equal([]byte(a), []byte(b)) }
