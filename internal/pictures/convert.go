package pictures

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Pictures in a format Go does not read (SVG, BMP, TIFF, HEIC) are drawn into a PNG once by macOS's own sips, which
// deckd runs as it runs curl, with no shell and no network of its own; the PNG is kept in the cache, named by what the
// picture holds, so the same picture is drawn once. An SVG that names anything outside itself is refused first, so
// sips never fetches an address or reads another file.

const (
	sipsPath = "/usr/bin/sips"
	sipsFor  = 15 * time.Second
	// svgSide is the size an SVG is drawn at, on its longer side: the width of the whole deck (5 keys and their gaps),
	// so a drawing across keys stays sharp; a key's picture is scaled down from it.
	svgSide = 5*keyPx + 4*gapPx
)

// formatError is a picture in a format deckd does not read, which the key names.
type formatError struct{ format string }

func (e formatError) Error() string { return e.format + " not read" }

// convertible names a picture's format when sips draws it for deckd ("svg", "bmp", "tiff", "heic"), "" for one Go
// reads, or a formatError for one that neither does, by its first bytes.
func convertible(data []byte) (string, error) {
	head := data[:min(len(data), 512)]
	trimmed := bytes.TrimLeft(head, " \t\r\n\ufeff")
	switch {
	case bytes.HasPrefix(trimmed, []byte("<svg")), bytes.HasPrefix(trimmed, []byte("<?xml")) && bytes.Contains(head, []byte("<svg")):
		return "svg", nil
	case bytes.HasPrefix(head, []byte("BM")):
		return "bmp", nil
	case bytes.HasPrefix(head, []byte("II*\x00")), bytes.HasPrefix(head, []byte("MM\x00*")):
		return "tiff", nil
	case len(head) >= 12 && string(head[4:8]) == "ftyp":
		switch string(head[8:12]) {
		case "heic", "heix", "hevc", "mif1", "msf1":
			return "heic", nil
		case "avif", "avis":
			return "", formatError{"AVIF"}
		}
	case bytes.HasPrefix(head, []byte("%PDF")):
		return "", formatError{"PDF"}
	}
	return "", nil
}

// svgRefusal says why an SVG is not drawn, "" when it may be: it declares a document type or runs code, or it names
// a file or an address anywhere (an href, a src, a style's url() or @import). A link inside the drawing (#id) and a
// data: address are its own. Read with an XML parser, not by matching text.
func svgRefusal(data []byte) string {
	d := xml.NewDecoder(bytes.NewReader(data))
	d.Strict = true
	style := 0
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			return ""
		}
		if err != nil {
			return "an SVG that does not read as XML"
		}
		switch t := tok.(type) {
		case xml.Directive:
			return "an SVG that declares a document type"
		case xml.ProcInst:
			if t.Target != "xml" {
				return "an SVG with a processing instruction"
			}
		case xml.StartElement:
			switch strings.ToLower(t.Name.Local) {
			case "script", "foreignobject":
				return "an SVG with " + strings.ToLower(t.Name.Local)
			case "style":
				style++
			}
			for _, a := range t.Attr {
				if why := svgAttr(a.Name.Local, a.Value); why != "" {
					return why
				}
			}
		case xml.EndElement:
			if strings.EqualFold(t.Name.Local, "style") && style > 0 {
				style--
			}
		case xml.CharData:
			if style > 0 {
				if why := cssRefusal(string(t)); why != "" {
					return why
				}
			}
		}
	}
}

func svgAttr(name, value string) string {
	switch strings.ToLower(name) {
	case "href", "src":
		if !ownRef(value) {
			return "an SVG that links to " + clipRef(value)
		}
		return ""
	case "style":
		return cssRefusal(value)
	}
	if strings.Contains(strings.ToLower(value), "url(") { // fill="url(#shade)" and the like
		return cssRefusal(value)
	}
	return ""
}

// cssRefusal is svgRefusal for style text: every url() is the drawing's own, no @import, and no escapes, which could
// spell either.
func cssRefusal(css string) string {
	l := strings.ToLower(css)
	if strings.Contains(l, "@import") {
		return "an SVG that imports a style sheet"
	}
	if strings.Contains(l, `\`) {
		return "an SVG with an escape in a style"
	}
	for rest := l; ; {
		i := strings.Index(rest, "url(")
		if i < 0 {
			return ""
		}
		rest = rest[i+len("url("):]
		end := strings.IndexByte(rest, ')')
		ref := rest
		if end >= 0 {
			ref = rest[:end]
		}
		if r := strings.Trim(strings.TrimSpace(ref), `"'`); !ownRef(r) {
			return "an SVG that links to " + clipRef(r)
		}
		if end < 0 {
			return ""
		}
		rest = rest[end+1:]
	}
}

// ownRef is a reference to the drawing itself (#id) or a picture inside it (data:).
func ownRef(v string) bool {
	v = strings.TrimSpace(v)
	return strings.HasPrefix(v, "#") || strings.HasPrefix(strings.ToLower(v), "data:")
}

func clipRef(v string) string {
	v = strings.TrimSpace(v)
	if len(v) > 40 {
		v = v[:40] + "..."
	}
	return strconv.Quote(v)
}

// convert is data, in a format sips draws, as PNG: drawn once by sips, then read from the cache.
func (s *Store) convert(data []byte, kind string) ([]byte, error) {
	if kind == "svg" {
		if why := svgRefusal(data); why != "" {
			return nil, fmt.Errorf("%w: %s", errNotImage, why)
		}
	}
	sum := sha256.Sum256(data)
	name := "drawn-" + hex.EncodeToString(sum[:12])
	out := filepath.Join(s.cache, name+".png")
	if b, err := os.ReadFile(out); err == nil { // #nosec G304 G703 -- deckd's own cache folder and a name made from a hash: no path from outside
		now := s.now()
		_ = os.Chtimes(out, now, now) // #nosec G703 -- deckd's own cache and a hashed name; in use, so the cache keeps it
		return b, nil
	}
	if err := os.MkdirAll(s.cache, 0o700); err != nil { // #nosec G304 G703 -- deckd's own cache folder and a name made from a hash: no path from outside
		return nil, fmt.Errorf("%w: %v", errNotImage, err)
	}
	in := filepath.Join(s.cache, name+"."+kind)           // sips reads a file
	if err := os.WriteFile(in, data, 0o600); err != nil { // #nosec G304 G703 -- deckd's own cache folder and a name made from a hash: no path from outside
		return nil, fmt.Errorf("%w: %v", errNotImage, err)
	}
	defer func() { _ = os.Remove(in) }() // #nosec G304 G703 -- deckd's own cache folder and a name made from a hash: no path from outside
	args := []string{"-s", "format", "png"}
	if kind == "svg" {
		args = append(args, "-Z", strconv.Itoa(svgSide))
	}
	ctx, cancel := context.WithTimeout(context.Background(), sipsFor)
	defer cancel()
	if _, err := s.run(ctx, sipsPath, append(args, in, "--out", out)...); err != nil {
		_ = os.Remove(out) // #nosec G304 G703 -- deckd's own cache folder and a name made from a hash: no path from outside
		return nil, fmt.Errorf("%w: macOS could not draw this %s (%v)", errNotImage, strings.ToUpper(kind), err)
	}
	b, err := os.ReadFile(out) // #nosec G304 G703 -- deckd's own cache folder and a name made from a hash: no path from outside
	if err != nil {
		return nil, fmt.Errorf("%w: macOS drew nothing for this %s", errNotImage, strings.ToUpper(kind))
	}
	return b, nil
}
