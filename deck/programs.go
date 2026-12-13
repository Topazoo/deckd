package deck

import (
	"context"
	"fmt"
	"time"

	"github.com/topazoo/deckd/internal/wire"
)

// Program is the full path of a program by its name ("gh"): the Stream Deck app starts deckd with a short PATH, so a
// program is named by where it is. It is the first of /opt/homebrew/bin, /usr/local/bin, /usr/bin and /bin that has
// it, or name as it is when none does or name already has a slash.
func Program(name string) string { return wire.Program(name) }

// RunProgram runs a program without a shell and returns what it printed; what it printed on standard error goes
// into the error.
func RunProgram(ctx context.Context, name string, args ...string) ([]byte, error) {
	return wire.RunProgram(ctx, name, args...)
}

// Icons returns the names a Key's Icon may take, in name order.
func Icons() []string { return wire.Icons() }

// Problems says what in a key would not work or not draw: a tap that does more than one thing, a style or status
// deckd does not have, a hold too long, words too long for the key, an icon deckd does not have, a picture it cannot
// read. It is empty when the key is whole. Call it from your tests, for every key your code can draw.
func Problems(k Key) []string {
	var out []string
	taps := 0
	for _, on := range []bool{k.Opens.page != "", k.Link != "", k.Copy != "", k.Chat != "", k.OnPress != nil} {
		if on {
			taps++
		}
	}
	if taps > 1 {
		out = append(out, "a tap does one thing: Opens, Link, Copy, Chat or OnPress")
	}
	if _, ok := kinds[k.Style]; !ok {
		out = append(out, fmt.Sprintf("style %q is not Button, Number, Note, Picture, Meter, Dial or Levels", k.Style))
	}
	for i, b := range k.Bars {
		if _, ok := lanes[b.Status]; !ok {
			out = append(out, fmt.Sprintf("row %d's status %q is not one deckd has", i+1, b.Status))
		}
	}
	if _, ok := lanes[k.Status]; !ok {
		out = append(out, fmt.Sprintf("status %q is not one deckd has", k.Status))
	}
	if k.HoldFor < 0 || k.HoldFor > 5*time.Second {
		out = append(out, fmt.Sprintf("a hold of %s: 0 to 5 seconds", k.HoldFor))
	}
	w := toWire(k, "problems", "problems")
	return append(out, wire.Problems(w)...)
}
