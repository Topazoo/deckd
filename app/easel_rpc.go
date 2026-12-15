package app

import (
	"encoding/json"
	"errors"
	"io"
	"os"

	"github.com/topazoo/deckd/internal/easel"
)

// The host supplies the extension name. On a single account this prevents
// accidental collisions, not access by other programs running as that user.
func scriptSource(name string) string {
	if name == "" {
		return "Local"
	}
	return "ext-" + name
}

func parseScriptRequest(r io.Reader, source string) (easel.Request, error) {
	var q easel.Request
	bad := errors.New("invalid easel request")
	data, err := io.ReadAll(io.LimitReader(r, easel.MaxMessage+1))
	if err != nil || len(data) > easel.MaxMessage || easel.Decode(data, &q) != nil || q.Source != "" || !easel.SourceOK(source) {
		return q, bad
	}
	q.Source = source
	if q.ID != "" && !easel.ValidID(q.ID) {
		return q, bad
	}
	if q.Op != "follow" && (q.Seconds != 0 || q.After != 0) {
		return q, bad
	}
	if (q.Op == "draw") != (q.Board != nil) || (q.Op == "patch") != (q.Patch != nil) {
		return q, bad
	}
	switch q.Op {
	case "status":
	case "draw":
		if q.ID != "" || q.Board.Source != "" {
			return q, bad
		}
	case "patch", "clear":
		if q.ID == "" {
			return q, bad
		}
	case "follow":
		if q.ID == "" || q.After < 0 || q.Seconds < 0 || q.Seconds > 15 {
			return q, bad
		}
	default:
		return q, bad
	}
	return q, nil
}

func scriptRPC(path string, in io.Reader, out io.Writer) int {
	q, err := parseScriptRequest(in, scriptSource(os.Getenv("DECKD_EXTENSION_NAME")))
	var reply easel.Response
	if err != nil {
		reply.Error = err.Error()
	} else {
		reply = easelClient(path, q)
	}
	if err := json.NewEncoder(out).Encode(reply); err != nil || !reply.OK {
		return 1
	}
	return 0
}
