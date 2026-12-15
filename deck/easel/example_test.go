package easel_test

import (
	"fmt"
	"github.com/topazoo/deckd/deck/easel"
)

// The same canvas can be used as a top-level board or a child Panel.
func ExampleSketch() {
	canvas := easel.Sketch("Job backlog")
	canvas.Add(easel.Mark{Op: "polygon", Color: "#163951", Points: []int{2, 36, 12, 33, 30, 5, 50, 24, 76, 36}}).
		Add(easel.Mark{Op: "curve", Color: "cyan", Width: 2, Points: []int{30, 5, 42, 16, 48, 32, 76, 36}}).
		Add(easel.Mark{Op: "value", Text: "jobs", Points: []int{90, 10}}).
		Hotspot(4, 0, easel.Node{ID: "jobs", Label: "Jobs", Value: "64", Detail: "The workers are draining the queue."})
	board := canvas.Board("queue", "How many jobs are left?")
	// Use Client.Draw to publish or Client.Render for an offline PNG.
	fmt.Println(easel.Validate(board))
	// Output: <nil>
}
