package render

import "testing"

// The calls extension's icon: the deck's amber key with a dark microphone, on transparent. At 128 px the key keeps
// 16 px clear on every side, as the Chrome Web Store asks; the toolbar's icons keep a sixteenth of their size.
func TestExtensionIcon(t *testing.T) {
	for _, c := range []struct{ px, clear int }{{16, 1}, {32, 2}, {48, 3}, {128, 16}} {
		img := ExtensionIcon(c.px)
		if b := img.Bounds(); b.Dx() != c.px || b.Dy() != c.px {
			t.Fatalf("%d px: drawn %v", c.px, b)
		}
		at := func(x, y int) (r, g, b, a uint8) {
			i := img.PixOffset(x, y)
			return img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3]
		}
		mid := c.px / 2
		for _, p := range [][2]int{{0, 0}, {c.px - 1, c.px - 1}, {c.clear - 1, mid}, {mid, c.clear - 1}, {c.px - c.clear, mid}} {
			if _, _, _, a := at(p[0], p[1]); a != 0 {
				t.Errorf("%d px: (%d, %d) is outside the key and not clear: alpha %d", c.px, p[0], p[1], a)
			}
		}
		if r, g, b, a := at(c.clear+c.px/16, mid); a != 0xff || r <= g || g <= b {
			t.Errorf("%d px: the key's edge is not amber: %d %d %d %d", c.px, r, g, b, a)
		}
		dark := 0
		for y := c.clear; y < c.px-c.clear; y++ {
			for x := c.clear; x < c.px-c.clear; x++ {
				if r, _, _, a := at(x, y); a == 0xff && r < 0x80 {
					dark++
				}
			}
		}
		if key := (c.px - 2*c.clear) * (c.px - 2*c.clear); dark < key/25 || dark > key/2 {
			t.Errorf("%d px: %d dark pixels of %d on the key: no microphone, or no key", c.px, dark, key)
		}
	}
}
