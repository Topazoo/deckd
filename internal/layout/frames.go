package layout

import (
	"fmt"

	"github.com/topazoo/deckd/internal/face"
)

// frameTestRates are the frame rates the FRAME RATE page shows side by side.
var frameTestRates = []int{10, 20, 30, 60, 120}

// framesPage is five keys turning at 10, 20, 30, 60 and 120 frames a second, with the settings' frameRate in its title,
// to see on your own device which rate looks smooth before you choose frameRate (settings "frameTest"). The deck
// logs how many of their pictures went to the app and how many it dropped while the app was behind.
func framesPage(in Input) [N]Key {
	items := make([]Key, 0, len(frameTestRates))
	for _, fps := range frameTestRates {
		items = append(items, Key{Face: face.Key{Kind: face.Tile, Icon: "circle-notch", Name: fmt.Sprintf("%d A SECOND", fps),
			Lane: face.Quiet, Anim: face.AnimSpin, Fps: fps}, Ident: fmt.Sprintf("frames:%d", fps)})
	}
	if in.Cfg != nil && in.Cfg.Console {
		for i := range items {
			items[i].Face.Name = itoa(frameTestRates[i]) + " fps"
		}
		return listPage(in, "Motion", itoa(in.Cfg.Frames())+" fps set", items, nil)
	}
	return listPage(in, "FRAME RATE", fmt.Sprintf("YOURS: %d A SECOND", in.Cfg.Frames()), items, nil)
}

// framesKey opens the FRAME RATE page, on MORE while the settings ask for it.
func framesKey(in Input) (Key, bool) {
	if in.Cfg == nil || !in.Cfg.FrameTest {
		return Key{}, false
	}
	return Key{Face: face.Key{Kind: face.Tile, Icon: "circle-notch", Name: "FRAME RATE", State: "TEST", Lane: face.Quiet, Mark: face.MarkPage},
		Tap: &Action{Kind: "view", View: "frames", Label: "frame rate test"}, Ident: "more:frames"}, true
}
