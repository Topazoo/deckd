// Command deckd-media draws the README's pictures of the deck (package media) into a folder, docs/media by default.
// Run it from the repository's root after changing a face: go run ./cmd/deckd-media
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/gif"
	"os"
	"path/filepath"
	"time"

	"github.com/topazoo/deckd/internal/media"
	"github.com/topazoo/deckd/internal/preview"
)

func main() {
	out := flag.String("out", filepath.Join("docs", "media"), "the folder to write the pictures into")
	flag.Parse()
	time.Local = time.UTC // the same pictures on every machine
	if err := os.MkdirAll(*out, 0o750); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	failed := false
	for _, s := range media.Stills() {
		img, err := media.Still(s)
		if err == nil {
			err = os.WriteFile(filepath.Join(*out, s.Name+".png"), preview.PNG(img), 0o600)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			failed = true
			continue
		}
		fmt.Println(filepath.Join(*out, s.Name+".png"))
	}
	for _, c := range media.Clips() {
		g, err := media.Animate(c)
		if err == nil {
			var b bytes.Buffer
			if err = gif.EncodeAll(&b, g); err == nil {
				err = os.WriteFile(filepath.Join(*out, c.Name+".gif"), b.Bytes(), 0o600)
			}
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			failed = true
			continue
		}
		fmt.Println(filepath.Join(*out, c.Name+".gif"))
	}
	// The font files these were drawn with: the test compares the pictures only on a Mac with the same files.
	fonts, err := media.Fonts()
	if err == nil {
		err = os.WriteFile(filepath.Join(*out, media.FontsFile), []byte(fonts), 0o600)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		failed = true
	}
	// The libraries' README examples, each run in Python and in Node as deckd runs any extension: both must draw the
	// same picture.
	for _, e := range media.Examples() {
		var first *image.RGBA
		for _, l := range media.Languages() {
			img, err := media.DrawExample(".", e, l)
			switch {
			case errors.Is(err, media.ErrNoInterpreter):
				fmt.Fprintf(os.Stderr, "%s: %v; drawn without it\n", e.Name, err)
				continue
			case err != nil:
				fmt.Fprintln(os.Stderr, err)
				failed = true
				continue
			case first == nil:
				first = img
			case !bytes.Equal(first.Pix, img.Pix):
				fmt.Fprintf(os.Stderr, "%s: the %s example draws other keys than the first\n", e.Name, l.Name)
				failed = true
			}
		}
		if first == nil {
			continue
		}
		if err := os.WriteFile(filepath.Join(*out, e.Name+".png"), preview.PNG(first), 0o600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			failed = true
			continue
		}
		fmt.Println(filepath.Join(*out, e.Name+".png"))
	}
	if failed {
		os.Exit(1)
	}
}
