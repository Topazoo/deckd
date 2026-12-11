package layout

import (
	"fmt"
	"strings"

	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/render"
)

// gallerySpan is the side of the square of keys a gallery picture fills, on the page's right.
const gallerySpan = 3

// galleryPage is the settings' gallery: one picture at a time across the square of keys on the right, PREVIOUS and NEXT
// to step through them (each end wraps to the other), and the picture's name with its place in the list. An animated
// GIF plays at frameRate. The page's View.Page is the picture's place.
func galleryPage(in Input) [N]Key {
	var k [N]Key
	for i := range k {
		k[i] = blank()
	}
	k[0] = backKey()
	var items []galleryItem
	if in.Cfg != nil {
		for _, it := range in.Cfg.Gallery.Items {
			items = append(items, galleryItem{it.Name, it.Image})
		}
	}
	n := len(items)
	k[1] = titleKey(in.Cfg.GalleryName(), fmt.Sprintf("%d %s", n, plural(n, "PICTURE", "PICTURES")))
	if n == 0 {
		k[7] = flatKey("", "NO PICTURES", "SEE \"GALLERY\"", face.Quiet, "gallery:none")
		return k
	}
	i := ((in.View.Page % n) + n) % n
	k[Cols] = Key{Face: face.Key{Kind: face.Tile, Icon: "caret-double-left", Name: "PREVIOUS", Lane: face.Quiet},
		Tap: &Action{Kind: "page", Page: (i + n - 1) % n, Label: "previous picture"}, Ident: "gallery:previous"}
	k[Cols+1] = Key{Face: face.Key{Kind: face.Tile, Icon: "caret-double-right", Name: "NEXT", Lane: face.Quiet},
		Tap: &Action{Kind: "page", Page: (i + 1) % n, Label: "next picture"}, Ident: "gallery:next"}
	k[2*Cols] = flatKey("", captionOf(items[i].name), fmt.Sprintf("%d OF %d", i+1, n), face.Quiet, "gallery:name")
	for r := range gallerySpan {
		for c := range gallerySpan {
			k[r*Cols+Cols-gallerySpan+c] = Key{Face: face.Key{Kind: face.Picture, Image: items[i].image, Span: gallerySpan,
				Col: c, Row: r, Anim: face.AnimPlay}, Ident: fmt.Sprintf("gallery:%d:%d:%d", i, c, r)}
		}
	}
	return k
}

type galleryItem struct{ name, image string }

// captionOf is a picture's name as its key can show it: in capitals, dashes and underscores as spaces, as many whole
// words as fit; "" when not even the first fits (the key still says which picture it is).
func captionOf(name string) string {
	words := strings.Fields(strings.ToUpper(strings.NewReplacer("-", " ", "_", " ").Replace(name)))
	for len(words) > 0 {
		if s := strings.Join(words, " "); render.FlatFits(s) {
			return s
		}
		words = words[:len(words)-1]
	}
	return ""
}

// galleryKey opens the gallery, on MORE while the settings have one.
func galleryKey(in Input) (Key, bool) {
	if !in.Cfg.GalleryOn() {
		return Key{}, false
	}
	n := len(in.Cfg.Gallery.Items)
	return Key{Face: face.Key{Kind: face.Tile, Icon: "sparkle", Name: in.Cfg.GalleryName(),
		State: fmt.Sprintf("%d %s", n, plural(n, "PICTURE", "PICTURES")), Lane: face.Quiet, Mark: face.MarkPage},
		Tap: &Action{Kind: "view", View: "gallery", Label: "the gallery"}, Ident: "more:gallery"}, true
}
