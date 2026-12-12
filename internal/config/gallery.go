package config

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Gallery is a page of pictures to step through: each fills a square of keys, and an animated GIF plays at
// frameRate. MORE has a key for it.
type Gallery struct {
	// Name is the key on MORE and the page's title. Default: GALLERY.
	Name string `json:"name,omitempty"`
	// Items are the pictures, in order.
	Items []GalleryItem `json:"items,omitempty"`
	// Dir: every .gif, .png and .jpg in this folder too, in name order, read when the settings load (~ is your home).
	Dir string `json:"dir,omitempty"`
}

// GalleryItem is one picture of the gallery.
type GalleryItem struct {
	Name  string `json:"name"`  // the words under the picture
	Image string `json:"image"` // an https address, fetched once and kept while in use, or a file (~ is your home)
}

// maxGallery is the most pictures a gallery takes, and maxGalleryName the longest caption.
const (
	maxGallery     = 1000
	maxGalleryName = 40
)

// GalleryOn says whether the settings have a gallery with a picture in it.
func (c *Config) GalleryOn() bool { return c != nil && len(c.Gallery.Items) > 0 }

// GalleryName is the gallery's title: its name, or GALLERY.
func (c *Config) GalleryName() string {
	if c == nil || strings.TrimSpace(c.Gallery.Name) == "" {
		return "GALLERY"
	}
	return strings.ToUpper(strings.TrimSpace(c.Gallery.Name))
}

// fillGallery keeps the items that can be shown, adds the folder's pictures, and says what it left out.
func (c *Config) fillGallery() {
	g := &c.Gallery
	if len([]rune(g.Name)) > 24 {
		c.problems = append(c.problems, fmt.Sprintf("gallery: name %q is too long for a key (24 letters); GALLERY is used", g.Name))
		g.Name = ""
	}
	var keep []GalleryItem
	for _, it := range g.Items {
		if why := galleryProblem(it); why != "" {
			c.problems = append(c.problems, fmt.Sprintf("gallery: %q %s; left out", it.Name, why))
			continue
		}
		keep = append(keep, it)
	}
	if g.Dir != "" {
		dir := Expand(g.Dir)
		entries, err := os.ReadDir(dir)
		if err != nil {
			c.problems = append(c.problems, fmt.Sprintf("gallery: dir %s cannot be read: %v", g.Dir, err))
		}
		var names []string
		for _, e := range entries {
			switch strings.ToLower(filepath.Ext(e.Name())) {
			case ".gif", ".png", ".jpg", ".jpeg":
				if !e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
					names = append(names, e.Name())
				}
			}
		}
		sort.Strings(names)
		for _, n := range names {
			caption := strings.TrimSuffix(n, filepath.Ext(n))
			if len([]rune(caption)) > maxGalleryName {
				caption = string([]rune(caption)[:maxGalleryName])
			}
			keep = append(keep, GalleryItem{Name: caption, Image: filepath.Join(dir, n)})
		}
	}
	if len(keep) > maxGallery {
		c.problems = append(c.problems, fmt.Sprintf("gallery: %d pictures; the first %d are kept", len(keep), maxGallery))
		keep = keep[:maxGallery]
	}
	g.Items = keep
}

// galleryProblem is why an item cannot be shown: its picture is neither an https address nor a file path, or its
// name is too long or has control characters. "" when it can.
func galleryProblem(it GalleryItem) string {
	img := strings.TrimSpace(it.Image)
	switch {
	case len([]rune(it.Name)) > maxGalleryName:
		return fmt.Sprintf("has a name over %d letters", maxGalleryName)
	case strings.IndexFunc(it.Name+img, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0:
		return "has a control character"
	case strings.HasPrefix(img, "https://") && len(img) > len("https://"):
		return ""
	case strings.HasPrefix(img, "/") || strings.HasPrefix(img, "~/"):
		return ""
	}
	return "is not an https address or a file"
}
