package layout

import (
	"fmt"
	"github.com/topazoo/deckd/internal/face"
	"math/bits"
)

// Nine keys, nine bits. A move toggles its key and its orthogonal neighbours.
// State travels only in View.Page so Back and re-entry never run a command.
func flipCircuit(board, cell int) int {
	if cell < 0 || cell > 8 {
		return board
	}
	for i := range 9 {
		if i == cell || i/3 == cell/3 && (i == cell-1 || i == cell+1) || i == cell+3 || i == cell-3 {
			board ^= 1 << i
		}
	}
	return board
}
func startCircuit(stage int) int {
	seeds := [...]int{0x12, 0x54, 0x145, 0x131, 0x0ee, 0x1e5, 0x0fd, 0x1bf}
	mask := seeds[stage%len(seeds)]
	b := 0
	for i := range 9 {
		if mask&(1<<i) != 0 {
			b = flipCircuit(b, i)
		}
	}
	return b
}
func funEntrance(in Input) Key {
	k := hubKey("consolefun", "circuit", "Fun", "Lights out", face.Quiet)
	if in.Cfg.GalleryOn() {
		k.Face.State = fmt.Sprintf("%d loops", len(in.Cfg.Gallery.Items))
	}
	return k
}
func puzzlePage(in Input) [N]Key {
	var k [N]Key
	v := max(in.View.Page, 0)
	stage := (v >> 9) & 7
	board := v & 511
	moves := v >> 12
	if v == 0 {
		board = startCircuit(0)
	}
	action := func(b, s, m int) *Action {
		return &Action{Kind: "page", Page: b | (s&7)<<9 | min(m, 9999)<<12, Label: "lights out"}
	}
	k[0] = backKey()
	k[1] = titleKey("Lights out", fmt.Sprintf("Stage %d · %d taps", stage+1, moves))
	k[5] = Key{Face: face.Key{Kind: face.Tile, Icon: "clock-counter-clockwise", Name: "Reset", State: "This stage"}, Tap: action(startCircuit(stage), stage, 0), Ident: "game:reset"}
	k[6] = Key{Face: face.Key{Kind: face.Tile, Icon: "caret-double-right", Name: "Next stage", State: fmt.Sprintf("%d/8", stage+1)}, Tap: action(startCircuit(stage+1), stage+1, 0), Ident: "game:next"}
	k[10] = hubKey("frames", "gauge", "Motion lab", "Compare fps", face.Quiet)
	if gallery, ok := galleryKey(in); ok {
		k[10] = gallery
		k[10].Face.Name = "Gallery"
	}
	k[11] = Key{Face: face.Key{Kind: face.Tile, Icon: "question-bubble", Name: "How to play", State: fmt.Sprintf("%d lights on", bits.OnesCount(uint(board)))}, Tap: &Action{Kind: "say", Lines: []string{"TAP FLIPS +", "NEIGHBORS", "ALL DARK WINS"}}, Ident: "game:rules"}
	for cell := range 9 {
		lit := board&(1<<cell) != 0
		f := face.Key{Kind: face.Tile, Icon: "circuit-cell", Name: "Off", N: cell, Lane: face.Quiet}
		if lit {
			f.Name = "On"
			f.Lane = face.Work
		}
		a := action(flipCircuit(board, cell), stage, moves+1)
		if board == 0 {
			f.Name = "Solved"
			f.Lane = face.OK
			if !in.Cfg.ConsoleStill {
				f.Anim = face.AnimPlay
				f.Fps = 12
			}
			a = k[6].Tap
		}
		k[(cell/3)*Cols+2+cell%3] = Key{Face: f, Tap: a, Ident: fmt.Sprintf("lights:%d", cell)}
	}
	return k
}
