package deck

import (
	"context"

	"github.com/topazoo/deckd/internal/wire"
)

// Press runs what a press on k does, the way deckd runs a press, for your tests: a short tap, or a completed hold
// when held is true. deckd's rules apply: OnHold is refused on a tap (Word HOLD IT), and a receipt is written first, to
// the file receipts names (give it one in t.TempDir()). Opens, Link and Copy answer OK without running: what they do
// is in the key.
func Press(k Key, held bool, receipts string) Outcome {
	ws := own("press", []Key{k}, []string{"press"})
	o := wire.Press(context.Background(), ws[0], held, wire.Env{}, receipts)
	return Outcome{OK: o.OK, Word: o.Word}
}
