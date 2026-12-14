package layout

import (
	"bytes"
	"image"
	"image/color"
	"image/color/palette"
	"image/draw"
	"image/gif"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/preview"
)

// One native render per fixture. Compare every pixel except the provider glyph.
func TestConsoleProviderComparison(t *testing.T) {
	var original *image.RGBA
	var motion gif.GIF
	dir := os.Getenv("DECKD_REVIEW_DIR")
	for _, name := range []string{"meet", "teams", "zoom"} {
		in := meetingsInput(t)
		in.Apps.MacMic.InputMute = "off"
		in.Apps.MacMic.OutputKnown = true
		in.Apps.MacMic.OutputVolume = 63
		in.Apps.Call = apps.Call{App: name, Joined: true, Mic: "on", Cam: "off", Hand: "down", Share: "off", Leave: true, Since: in.Now.Add(-9*time.Minute - 24*time.Second)}
		in.Apps.Granola = apps.Granola{Installed: true, Known: true, Recording: true, Since: in.Now.Add(-8*time.Minute - 12*time.Second), Observed: in.Now}
		for i, kind := range []string{"Decision", "Action", "Action"} {
			if !in.Mem.MarkMeeting(in.Apps, in.Apps.Call.ID(), kind, in.Now.Add(-time.Duration(3-i)*time.Minute), in.Now) {
				t.Fatal("invalid sample meeting")
			}
		}
		var fs []face.Key
		for _, k := range Layout(in) {
			fs = append(fs, k.Face)
		}
		im, of := preview.Grid(fs, 5)
		if len(of) > 0 {
			t.Fatal(of)
		}
		if original == nil {
			original = im
		} else {
			changed := false
			provider := image.Rect(preview.Margin+preview.Key+preview.Gap+40, preview.Margin+6, preview.Margin+preview.Key+preview.Gap+104, preview.Margin+70)
			for y := 0; y < im.Bounds().Dy(); y++ {
				for x := 0; x < im.Bounds().Dx(); x++ {
					if im.RGBAAt(x, y) != original.RGBAAt(x, y) {
						if !image.Pt(x, y).In(provider) {
							t.Fatalf("%s affects controls outside logo at %d,%d", name, x, y)
						}
						changed = true
					}
				}
			}
			if !changed {
				t.Fatal("missing logo")
			}
		}
		if dir != "" {
			pal := color.Palette{color.RGBA{28, 29, 32, 255}, color.RGBA{255, 247, 230, 255}, color.RGBA{68, 237, 255, 255}, color.RGBA{172, 197, 216, 255}, color.RGBA{117, 236, 176, 255}, color.RGBA{255, 223, 56, 255}}
			// A shared indexed palette keeps the static keys identical in every frame.
			if len(motion.Image) > 0 {
				pal = motion.Image[0].Palette
			} else {
				for _, rgb := range []uint32{0x3487ff, 0xf9bc34, 0x10af77, 0x5249bc, 0x8585f6, 0xadaaff, 0x28ce87, 0xff5348, 0x4c91ff, 0xbbabff} {
					pal = append(pal, color.RGBA{byte(rgb >> 16), byte(rgb >> 8), byte(rgb), 255})
				}
				used := map[color.RGBA]int{}
				for y := range im.Bounds().Dy() {
					for x := range im.Bounds().Dx() {
						used[im.RGBAAt(x, y)]++
					}
				}
				var colors []color.RGBA
				for v := range used {
					colors = append(colors, v)
				}
				slices.SortFunc(colors, func(a, b color.RGBA) int {
					if used[a] != used[b] {
						return used[b] - used[a]
					}
					return (int(a.R)-int(b.R))*65536 + (int(a.G)-int(b.G))*256 + int(a.B) - int(b.B)
				})
				for _, v := range colors {
					if len(pal) == 207 {
						break
					}
					pal = append(pal, v)
				}
				for i := range 49 {
					pal = append(pal, palette.Plan9[i*5])
				}
			}
			temp := image.NewPaletted(im.Bounds(), pal)
			draw.Draw(temp, temp.Bounds(), im, image.Point{}, draw.Src)
			motion.Image = append(motion.Image, temp)
			motion.Delay = append(motion.Delay, 160)
		}
	}
	if dir != "" {
		var b bytes.Buffer
		if err := gif.EncodeAll(&b, &motion); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "universal.gif"), b.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
}
