package deck

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/render"
	"github.com/topazoo/deckd/internal/sources"
)

// programDirs are where Program looks: Homebrew on Apple silicon and on Intel, then the system's own.
var programDirs = []string{"/opt/homebrew/bin", "/usr/local/bin", "/usr/bin", "/bin"}

// Program is the full path of a program by its name ("gh"): the Stream Deck app starts deckd with a short PATH, so a
// program is named by where it is. It is the first of /opt/homebrew/bin, /usr/local/bin, /usr/bin and /bin that has
// it, or name as it is when none does or name already has a slash.
func Program(name string) string {
	if strings.Contains(name, "/") {
		return name
	}
	for _, dir := range programDirs {
		p := filepath.Join(dir, name)
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
			return p
		}
	}
	return name
}

// RunProgram runs a program without a shell and returns what it printed; what it printed on standard error goes
// into the error. A source runs its programs with it. An action uses its Env's Run instead, which a dry run keeps
// from running.
func RunProgram(ctx context.Context, name string, args ...string) ([]byte, error) {
	return sources.Run(ctx, name, args...)
}

// Icons returns the names a Face's Icon may take, in name order.
func Icons() []string {
	names := render.Icons()
	slices.Sort(names)
	return names
}

// Problems says what in a key would not draw: words too long for it, an icon deckd does not have. It is empty when
// the key draws whole. Call it from your tests, for every key and for the words its actions leave on it.
func Problems(k Key) []string {
	_, over := render.Draw(toFace(k.Face))
	var out []string
	for _, o := range over {
		out = append(out, o.Where+": "+o.Text)
	}
	if _, ok := kindNames[k.Face.Kind]; !ok {
		out = append(out, fmt.Sprintf("kind: %d is not a kind, and draws as a tile", int(k.Face.Kind)))
	}
	if k.Face.Lane != "" && !lanes[k.Face.Lane] {
		out = append(out, "lane: "+strconv.Quote(string(k.Face.Lane))+" is not a lane, and draws as quiet")
	}
	if k.Face.Mark != NoMark && k.Face.Mark != MarkPage && k.Face.Mark != MarkOut {
		out = append(out, "mark: "+strconv.Quote(string(k.Face.Mark))+" is not a mark, and draws as none")
	}
	for _, p := range []struct {
		what string
		a    *Action
	}{{"tap", k.Tap}, {"hold", k.Hold}} {
		if p.a != nil && p.a.Kind == kindOpen && !config.WebURL(p.a.Link) {
			out = append(out, p.what+": "+strconv.Quote(p.a.Link)+" is not an https link")
		}
	}
	return out
}
