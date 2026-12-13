// Package scripts runs the config's script tiles: each is a command run on its own cadence that prints one JSON
// object describing its key. It is the way to add a key without writing Go, like a SwiftBar or Waybar module.
//
// What a script prints (every field optional):
//
//	{"head": "DEPLOY", "name": "api prod", "state": "GREEN", "lane": "ok", "right": "3m",
//	 "open": "https://ci.example.com/run/1", "copy": "text for the clipboard", "armed": true}
//
// lane is one of decide, stall, turn, work, ok, quiet. A tap opens "open" or copies "copy". A hold runs the command
// the config gives the script under "hold", only while the script says "armed": true; a script's output can never
// name a command to run.
package scripts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/topazoo/deckd/internal/config"
)

// Output is what a script printed.
type Output struct {
	Head  string `json:"head"`
	Name  string `json:"name"`
	State string `json:"state"`
	Lane  string `json:"lane"`
	Right string `json:"right"`
	Open  string `json:"open"`
	Copy  string `json:"copy"`
	Armed bool   `json:"armed"`
	// Icon and Image draw the key as a button with a picture: one of deckd's icons by name, or a picture (a full path,
	// ~/, an https address or a data:image address). Neither is a command.
	Icon  string `json:"icon"`
	Image string `json:"image"`
}

// Result is a script's last run.
type Result struct {
	Out   Output
	OK    bool      // the last run succeeded and printed valid JSON
	Error string    // why it did not
	At    time.Time // the last run
	Good  time.Time // the last good run
}

// Runner runs every script on its cadence.
type Runner struct {
	cfg  *config.Config
	mu   sync.Mutex
	res  map[string]Result
	kick func()
}

// New makes a runner; kick is called after a result changes.
func New(cfg *config.Config, kick func()) *Runner {
	return &Runner{cfg: cfg, res: map[string]Result{}, kick: kick}
}

// Start runs the scripts until ctx ends.
func (r *Runner) Start(ctx context.Context) {
	for name, s := range r.cfg.Scripts {
		if s.HoldOnly() { // a key whose hold runs a command: nothing to run on a timer
			continue
		}
		go r.loop(ctx, name, s)
	}
}

func (r *Runner) loop(ctx context.Context, name string, s config.Script) {
	every := s.Interval()
	for {
		res := run(ctx, s)
		r.mu.Lock()
		prev := r.res[name]
		if res.OK {
			res.Good = res.At
		} else {
			res.Good = prev.Good
			if res.Out == (Output{}) {
				res.Out = prev.Out // keep the last good face, shown stale
			}
		}
		changed := prev.Out != res.Out || prev.OK != res.OK
		r.res[name] = res
		r.mu.Unlock()
		if changed && r.kick != nil {
			r.kick()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
}

// Results is a copy of every script's last result, keyed "script:<name>" for layout's Ext.
func (r *Runner) Results() map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string]any, len(r.res))
	for k, v := range r.res {
		out["script:"+k] = v
	}
	return out
}

func run(ctx context.Context, s config.Script) Result {
	res := Result{At: time.Now()}
	if len(s.Command) == 0 {
		res.Error = "no command"
		return res
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	argv := config.ExpandArgs(s.Command)
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...) // #nosec G204 -- the person's own command from their private settings file; no shell
	out := &capped{max: maxOutput}
	cmd.Stdout = out // stderr goes nowhere; the output is cut off at the cap while it is read, not after
	if err := cmd.Run(); err != nil {
		if out.over {
			res.Error = "output over 64 KB"
		} else {
			res.Error = firstLine(err.Error())
		}
		return res
	}
	if err := json.Unmarshal(out.buf.Bytes(), &res.Out); err != nil {
		res.Error = "not JSON: " + firstLine(err.Error())
		return res
	}
	res.OK = true
	return res
}

const maxOutput = 64 << 10

var errOver = errors.New("output over the cap")

// capped keeps at most max bytes; one write past it fails, which stops the copy and closes the script's output.
type capped struct {
	buf  bytes.Buffer
	max  int
	over bool
}

func (c *capped) Write(p []byte) (int, error) {
	if c.buf.Len()+len(p) > c.max {
		c.over = true
		return 0, errOver
	}
	return c.buf.Write(p)
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return s
}
