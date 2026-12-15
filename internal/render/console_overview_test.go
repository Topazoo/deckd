package render

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"testing"

	"github.com/topazoo/deckd/internal/face"
)

func TestConsoleEmptyIconFallback(t *testing.T) {
	im := image.NewRGBA(image.Rect(0, 0, 92, 92))
	if visibleAppIcon(im) {
		t.Fatal("accepted transparent icon")
	}
	draw.Draw(im, im.Bounds(), image.Black, image.Point{}, draw.Src)
	if visibleAppIcon(im) {
		t.Fatal("accepted black mask")
	}
	draw.Draw(im, image.Rect(20, 20, 48, 48), image.NewUniform(color.RGBA{0, 170, 255, 255}), image.Point{}, draw.Src)
	if !visibleAppIcon(im) {
		t.Fatal("rejected visible foreground")
	}
}

func TestConsoleOverviewKeepsSignalsDistinct(t *testing.T) {
	changed := func(k face.Key, update func(*face.Key)) {
		t.Helper()
		k.Console, k.Overview = true, true
		before, _ := DrawAt(k, DevicePixels)
		update(&k)
		after, of := DrawAt(k, DevicePixels)
		if len(of) > 0 || bytes.Equal(before, after) {
			t.Errorf("lost visible state change on %s", k.Icon)
		}
	}
	changed(face.Key{Kind: face.Tile, Icon: "github-logo", Name: "GitHub", Badge: "106", State: "30 failing CI"}, func(f *face.Key) { f.Badge = "107" })
	changed(face.Key{Kind: face.Tile, Icon: "github-logo", Name: "GitHub", Badge: "106", State: "30 failing CI"}, func(f *face.Key) { f.State = "31 failing CI" })
	changed(face.Key{Kind: face.Tile, Icon: "sliders", Name: "Tools", State: "Logs clear"}, func(f *face.Key) { f.State = "Logs unread" })
	changed(face.Key{Kind: face.Tile, Icon: "gear", Name: "Setup", State: "Apps + access"}, func(f *face.Key) { f.State = "Reload tab" })
	changed(face.Key{Kind: face.Meter, Icon: "gauge", Name: "Week used", Bars: []face.Bar{{Label: "Claude", Reading: "100%"}, {Label: "Codex", Reading: "—"}}}, func(f *face.Key) { f.Bars[1].Reading = "0%" })
	changed(face.Key{Kind: face.Tile, Icon: "mac-input-muted", Name: "Muted", State: "Mac input"}, func(f *face.Key) { f.State = "Read only" })
	for _, in := range []string{"Design Stream Deck interface", "ledger-export-review", "AReallyLongWordThatDoesNotFit"} {
		short := overviewTopic(in, "Codex")
		if short == "" || Advance(short, 24, 700) > 130 {
			t.Errorf("no legible target for %s", in)
		}
	}
}
