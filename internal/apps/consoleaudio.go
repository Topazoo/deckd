package apps

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
)

// InputGainKey names a saved level by the device UID digest. Core Audio's
// transient object ID can change across boots, but is still checked on every
// press. Other token formats are hashed before they can reach a file name.
func InputGainKey(token string) string {
	if id, digest, ok := strings.Cut(token, "-"); ok && len(digest) == sha256.Size*2 {
		if n, err := strconv.ParseUint(id, 10, 32); err == nil && n > 0 {
			if _, err := hex.DecodeString(digest); err == nil {
				return strings.ToLower(digest)
			}
		}
	}
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// A switch press carries the gain expected to stay unchanged (-1 when the
// input has no gain reading). A gain write carries the requested new level.
func validAudioRequest(token, op string, level int) bool {
	if op == "" {
		return token == "" && level == 0
	}
	if token == "" || len(token) >= 96 || strings.ContainsRune(token, 0) || level > 100 {
		return false
	}
	switch op {
	case "mute", "unmute":
		return level == -1 || level > 0
	case "off":
		return level == 0
	case "on", "restore":
		return level > 0
	}
	return false
}
