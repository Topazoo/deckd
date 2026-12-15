package layout

import (
	"github.com/topazoo/deckd/internal/easel"
	"github.com/topazoo/deckd/internal/render"
	"slices"
	"strings"
)

// easelArt is a transient canvas. Only the source facts are stored.
// Each placed node retains its semantic ID, tap target and child panel.
type easelArt struct {
	nodes []easel.Node
	ink   []easel.Mark
	trace []string
}

func (a *easelArt) add(op, c string, p ...int) {
	a.ink = append(a.ink, easel.Mark{Op: op, Color: c, Points: p})
}
func (a *easelArt) path(c string, p ...int)        { a.add("path", c, p...) }
func (a *easelArt) line(c string, x, y, u, v int)  { a.add("line", c, x, y, u, v) }
func (a *easelArt) arrow(c string, x, y, u, v int) { a.add("arrow", c, x, y, u, v) }
func (a *easelArt) box(c string, x, y, u, v int)   { a.add("box", c, x, y, u, v) }
func (a *easelArt) rect(c string, x, y, u, v int)  { a.add("rect", c, x, y, u, v) }
func (a *easelArt) dot(c string, x, y, r int)      { a.add("dot", c, x, y, r) }
func (a *easelArt) ring(c string, x, y, r int)     { a.add("circle", c, x, y, r) }
func (a *easelArt) text(c string, x, y int, s string) {
	if s != "" {
		a.ink = append(a.ink, easel.Mark{Op: "text", Color: c, Points: []int{x, y}, Text: s})
	}
}
func (a *easelArt) place(i, x, y int) { a.nodes[i].X = &x; a.nodes[i].Y = &y }
func (a *easelArt) fit(s string) bool { return render.Advance(render.Drawable(s), 23, 700) <= 132 }
func (a *easelArt) caption(i int) string {
	n := a.nodes[i]
	if n.Value != "" {
		return n.Value
	}
	switch n.State {
	case "done":
		return "Done"
	case "active":
		return "Active"
	case "warning":
		return "Warning"
	case "blocked":
		return "Blocked"
	}
	if n.Child != nil {
		return "Explore"
	}
	return ""
}
func (a *easelArt) tone(i int, c string) string {
	n := a.nodes[i]
	if len(a.trace) > 0 && !slices.Contains(a.trace, n.ID) {
		return "slate"
	}
	switch n.State {
	case "done":
		return "mint"
	case "active":
		return "cyan"
	case "warning":
		return "amber"
	case "blocked":
		return "red"
	}
	return c
}
func (a *easelArt) lit(i, j int) bool {
	if len(a.trace) == 0 {
		return true
	}
	for k := 1; k < len(a.trace); k++ {
		if a.trace[k-1] == a.nodes[i].ID && a.trace[k] == a.nodes[j].ID {
			return true
		}
	}
	return false
}

// Small line icons live in the same coordinate system as the illustration.
// Explicit icon choices always win. These defaults only affect the pictogram.
func inferredIcon(n easel.Node) string {
	if n.Icon != "" {
		return n.Icon
	}
	switch strings.ToLower(n.Label) {
	case "mail", "email", "inbox":
		return "mail"
	case "alerts", "alert", "error", "errors", "incident":
		return "alert"
	case "login", "auth", "sso", "access":
		return "lock"
	case "worker", "bot", "claude", "codex", "agent":
		return "agent"
	case "database", "db", "sql", "cache", "redis":
		return "db"
	case "web", "browser", "site":
		return "web"
	case "aws", "cloud":
		return "cloud"
	case "api", "gateway", "host":
		return "api"
	case "queue", "backlog", "jobs", "stack":
		return "queue"
	case "ship", "deploy", "release":
		return "deploy"
	case "review", "merge", "branch":
		return "branch"
	}
	if n.State == "blocked" || n.State == "warning" {
		return "alert"
	}
	if n.State == "done" {
		return "check"
	}
	return "node"
}
func (a *easelArt) glyph(i, x, y int, c string) {
	a.symbol(inferredIcon(a.nodes[i]), x, y, c)
}
func (a *easelArt) symbol(icon string, x, y int, c string) {
	path := func(p ...int) {
		for j := 0; j < len(p); j += 2 {
			p[j] += x
			p[j+1] += y
		}
		a.path(c, p...)
	}
	switch icon {
	case "mail":
		a.rect(c, x-5, y-3, x+5, y+4)
		path(-5, -3, 0, 1, 5, -3)
	case "alert":
		path(0, -5, 5, 4, -5, 4, 0, -5)
		a.line(c, x, y-1, x, y+1)
		a.dot(c, x, y+3, 1)
	case "agent":
		a.rect(c, x-5, y-3, x+5, y+4)
		path(0, -3, 0, -5)
		a.dot(c, x-2, y, 1)
		a.dot(c, x+2, y, 1)
	case "lock":
		a.rect(c, x-4, y-1, x+4, y+5)
		path(-2, -1, -2, -4, -1, -5, 1, -5, 2, -4, 2, -1)
		a.line(c, x, y+1, x, y+3)
	case "db":
		path(-4, -3, 0, -5, 4, -3, 4, 3, 0, 5, -4, 3, -4, -3, 0, -1, 4, -3)
		path(-4, 0, 0, 2, 4, 0)
	case "api", "server":
		for _, v := range []int{-4, 1} {
			a.rect(c, x-5, y+v, x+5, y+v+3)
			a.line(c, x-3, y+v+1, x-2, y+v+1)
		}
	case "web":
		a.ring(c, x, y, 5)
		path(-5, 0, 5, 0)
		path(0, -5, 2, 0, 0, 5, -2, 0, 0, -5)
	case "queue":
		path(-5, -2, 0, -5, 5, -2, 0, 1, -5, -2)
		path(-5, 1, 0, 3, 5, 1)
		path(-5, 3, 0, 5, 5, 3)
	case "cloud":
		path(-4, 3, -5, 2, -5, 0, -3, -1, -2, -4, 1, -4, 3, -2, 3, -1, 5, 0, 5, 2, 4, 3, -4, 3)
	case "check":
		a.ring(c, x, y, 5)
		path(-3, 0, -1, 2, 3, -2)
	case "code":
		path(-2, -3, -5, 0, -2, 3)
		path(2, -3, 5, 0, 2, 3)
		path(1, -5, -1, 5)
	case "branch":
		path(-3, 4, -3, -4)
		path(-3, 1, 3, -2, 3, -4)
		a.dot(c, x-3, y+4, 1)
		a.dot(c, x+3, y-4, 1)
	case "deploy":
		path(-4, 0, 0, -4, 4, 0)
		path(0, -4, 0, 3)
		path(-4, 3, -4, 5, 4, 5, 4, 3)
	case "file":
		path(-4, -5, 1, -5, 4, -2, 4, 5, -4, 5, -4, -5)
		path(1, -5, 1, -2, 4, -2)
		path(-2, 1, 2, 1)
	case "user":
		a.ring(c, x, y-2, 3)
		path(-5, 5, -4, 3, -2, 2, 2, 2, 4, 3, 5, 5)
	case "test":
		path(-2, -5, 2, -5, 2, -1, 5, 4, 4, 5, -4, 5, -5, 4, -2, -1, -2, -5)
		path(-3, 1, 3, 1)
	default:
		a.ring(c, x, y, 4)
		a.dot(c, x, y, 2)
	}
}
