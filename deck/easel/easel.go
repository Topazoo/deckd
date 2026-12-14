// Package easel publishes display-only drawings to a local deckd. Use the
// client from a worker or a script, never from a per-frame draw callback.
package easel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	model "github.com/topazoo/deckd/internal/easel"
)

// The public types and the renderer share one JSON language. A child is a
// Panel, not an executable action. Source is assigned by the host.
type (
	Board  = model.Board
	Panel  = model.Panel
	Node   = model.Node
	Edge   = model.Edge
	Mark   = model.Mark
	Sample = model.Sample
	Metric = model.Metric
	Patch  = model.Patch
	Result = model.Response
)

// Cell returns a cell coordinate, including an explicit zero.
func Cell(n int) *int { return &n }

// Sketch creates an empty freeform panel on a 100 by 40 canvas.
func Sketch(title string) *Canvas { return &Canvas{Panel: Panel{Title: title, Kind: "sketch"}} }

// Canvas keeps marks in painter's order and navigation separate from ink.
type Canvas struct{ Panel }

// Add appends any supported drawing primitive. Coordinates are validated
// when the completed drawing is checked, rendered or published.
func (c *Canvas) Add(m Mark) *Canvas { c.Ink = append(c.Ink, m); return c }

// Hotspot puts a node at one of the ten physical cells.
func (c *Canvas) Hotspot(x, y int, n Node) *Canvas {
	n.X, n.Y = Cell(x), Cell(y)
	c.Nodes = append(c.Nodes, n)
	return c
}

// Board gives the sketch a stable identity and a presentation purpose.
func (c *Canvas) Board(id, purpose string) Board {
	return Board{ID: id, Purpose: purpose, Title: c.Title, Kind: c.Kind, Ink: c.Ink, Nodes: c.Nodes}
}

// Validate checks a drawing locally, without a running plugin.
func Validate(b Board) error {
	if b.Source != "" {
		return errors.New("the host supplies the drawing source")
	}
	_, err := model.Validate(b)
	return err
}

// Client calls a matching deckd executable. A zero value uses DECKD_BIN
// in a hosted extension, otherwise ~/.deckd/bin/deckd. Set Name for a
// standalone program to avoid sharing IDs with other Local clients.
type Client struct {
	Executable string
	Name       string
}

func (c Client) run(ctx context.Context, op string, v any) ([]byte, error) {
	exe := c.Executable
	if exe == "" {
		exe = os.Getenv("DECKD_BIN")
	}
	if exe == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		exe = filepath.Join(home, ".deckd", "bin", "deckd")
	}
	if !filepath.IsAbs(exe) {
		return nil, errors.New("deckd executable must be an absolute path")
	}
	data, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if len(data) > model.MaxMessage {
		return nil, errors.New("drawing exceeds 32 KiB")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "easel", op) // #nosec G204 G702 -- trusted host path, fixed verbs and no shell. Drawing data travels only via stdin.
	if c.Name != "" {
		cmd.Env = append(os.Environ(), "DECKD_EXTENSION_NAME="+c.Name)
	}
	cmd.Stdin = bytes.NewReader(data)
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil && len(out) == 0 {
		var exit *exec.ExitError
		if errors.As(err, &exit) && len(exit.Stderr) > 0 {
			return nil, fmt.Errorf("deckd easel %s: %s", op, bytes.TrimSpace(exit.Stderr))
		}
	}
	return out, err
}

func (c Client) request(ctx context.Context, q model.Request) (Result, error) {
	var r Result
	data, err := c.run(ctx, "rpc", q)
	if len(data) == 0 && err != nil {
		return r, err
	}
	if e := json.Unmarshal(data, &r); e != nil {
		return r, e
	}
	if r.Error != "" {
		return r, errors.New(r.Error)
	}
	if !r.OK && err == nil {
		return r, errors.New("deckd rejected the request")
	}
	return r, err
}

// Status checks readiness or a particular drawing. Pass "" for the device.
func (c Client) Status(ctx context.Context, id string) (Result, error) {
	return c.request(ctx, model.Request{Op: "status", ID: id})
}

// Draw creates or replaces a board, keeping its identity.
func (c Client) Draw(ctx context.Context, b Board) (Result, error) {
	return c.request(ctx, model.Request{Op: "draw", Board: &b})
}

// Patch changes one branch or route using the latest revision.
func (c Client) Patch(ctx context.Context, id string, p Patch) (Result, error) {
	return c.request(ctx, model.Request{Op: "patch", ID: id, Patch: &p})
}

// Follow waits once for a navigation event. Zero seconds uses the default.
func (c Client) Follow(ctx context.Context, id string, after, seconds int) (Result, error) {
	return c.request(ctx, model.Request{Op: "follow", ID: id, After: after, Seconds: seconds})
}

// Clear removes one drawing in this client's namespace.
func (c Client) Clear(ctx context.Context, id string) (Result, error) {
	return c.request(ctx, model.Request{Op: "clear", ID: id})
}

// Render returns a PNG without contacting the physical device.
func (c Client) Render(ctx context.Context, b Board) ([]byte, error) {
	return c.run(ctx, "render", b)
}
