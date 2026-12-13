package layout

import (
	"fmt"

	"github.com/topazoo/deckd/internal/face"
)

// A Levels key (vertical bars: an equalizer, a tall volume bar) or a Picture key (a picture or an animation) can stand
// across a block of keys: its name repeated over a rectangle of a page's layout, or the tile it is the only key of
// given a rectangle of places on home's grid. Any other key repeated keeps its first place, as before.

// spanBlock says whether cells, places on the deck, fill a rectangle of keys whole, and which: its left column and
// top row, and its width and height in keys.
func spanBlock(cells []int) (col, row, wide, tall int, ok bool) {
	if len(cells) < 2 {
		return 0, 0, 0, 0, false
	}
	minC, minR, maxC, maxR := Cols, Rows, -1, -1
	seen := map[int]bool{}
	for _, i := range cells {
		if i < 0 || i >= N || seen[i] {
			return 0, 0, 0, 0, false
		}
		seen[i] = true
		c, r := i%Cols, i/Cols
		minC, maxC, minR, maxR = min(minC, c), max(maxC, c), min(minR, r), max(maxR, r)
	}
	wide, tall = maxC-minC+1, maxR-minR+1
	return minC, minR, wide, tall, wide*tall == len(cells)
}

// spread is a Levels or Picture key across the block cells fill: each place gets the key with its own part of the
// block (Wide, Tall, Col, Row) and an ident of its own, so that each place keeps its own state on the deck. ok is false
// for another kind of key, or cells that are not a whole rectangle.
func spread(k Key, cells []int) (map[int]Key, bool) {
	if k.Face.Kind != face.Levels && k.Face.Kind != face.Picture {
		return nil, false
	}
	c0, r0, wide, tall, ok := spanBlock(cells)
	if !ok {
		return nil, false
	}
	out := make(map[int]Key, len(cells))
	for _, i := range cells {
		part := k
		part.Face.Wide, part.Face.Tall = wide, tall
		part.Face.Col, part.Face.Row = i%Cols-c0, i/Cols-r0
		if part.Face.Col != 0 || part.Face.Row != 0 || k.Ident == "" { // no id: every part gets one of its own
			part.Ident = fmt.Sprintf("%s@%d.%d", k.Ident, part.Face.Col, part.Face.Row)
		}
		out[i] = part
	}
	return out, true
}
