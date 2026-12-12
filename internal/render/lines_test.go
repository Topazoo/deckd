package render

import (
	"testing"

	"github.com/topazoo/deckd/internal/face"
)

// A key holds at most two lines its caller broke: a third is left out of the picture, so the render says so (an
// overflow), as it does for any words that do not fit, and a test or a picture check fails rather than shipping a key
// with words missing.
func TestALineLeftOutIsAnOverflow(t *testing.T) {
	for _, k := range []face.Key{
		{Kind: face.Flat, Lines: []string{"NOW", "UPDATING", "THE CLIENTS"}},
		{Kind: face.Flat, Lines: []string{"NOW", "UPDATING", "THE CLIENTS"}, Icon: "check-circle"},
		{Kind: face.Tile, Lines: []string{"HOLD", "1 SECOND", "TO MERGE"}, Icon: "git-merge"},
		{Kind: face.Count, Name: "3", Lines: []string{"OF 5", "STEPS", "DONE"}},
	} {
		if _, over := Draw(k); len(over) == 0 {
			t.Errorf("%v %q: a third line was left out with no overflow", k.Kind, k.Lines)
		}
		two := k
		two.Lines = k.Lines[:2]
		if _, over := Draw(two); len(over) > 0 {
			t.Errorf("%v %q: two lines that fit reported %+v", k.Kind, two.Lines, over)
		}
	}
}
