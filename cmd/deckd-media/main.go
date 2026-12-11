// Command deckd-media draws the README's pictures of the deck (package media) into a folder, docs/media by default.
// Run it from the repository's root after changing a face: go run ./cmd/deckd-media
package main

import (
	"bytes"
	"flag"
	"fmt"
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
	if failed {
		os.Exit(1)
	}
}
