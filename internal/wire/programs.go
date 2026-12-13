package wire

import (
	"context"
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/render"
	"github.com/topazoo/deckd/internal/sources"
)

// programDirs are where Program looks: Homebrew on Apple silicon and on Intel, then the system's own.
var programDirs = []string{"/opt/homebrew/bin", "/usr/local/bin", "/usr/bin", "/bin"}

// Program is the full path of a program by its name ("gh"): the Stream Deck app starts deckd with a short PATH, so a
// program is named by where it is. It is the first of /opt/homebrew/bin, /usr/local/bin, /usr/bin and /bin that has
// it, or name as it is when none does or name already has a slash.
func Program(name string) string {
	if strings.Contains(name, "/") {
		return name
	}
	for _, dir := range programDirs {
		p := filepath.Join(dir, name)
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
			return p
		}
	}
	return name
}

// RunProgram runs a program without a shell and returns what it printed; what it printed on standard error goes
// into the error. A source runs its programs with it. An action uses its Env's Run instead, which a dry run keeps
// from running.
func RunProgram(ctx context.Context, name string, args ...string) ([]byte, error) {
	return sources.Run(ctx, name, args...)
}

// Icons returns the names a Face's Icon may take, in name order.
func Icons() []string {
	names := render.Icons()
	slices.Sort(names)
	return names
}

// Problems says what in a key would not draw: words too long for it, an icon deckd does not have. It is empty when
// the key draws whole. Call it from your tests, for every key and for the words its actions leave on it.
func Problems(k Key) []string {
	_, over := render.Draw(toFace(k.Face))
	var out []string
	for _, o := range over {
		out = append(out, o.Where+": "+o.Text)
	}
	if _, ok := kindNames[k.Face.Kind]; !ok {
		out = append(out, fmt.Sprintf("kind: %d is not a kind, and draws as a tile", int(k.Face.Kind)))
	}
	if k.Face.Lane != "" && !lanes[k.Face.Lane] {
		out = append(out, "lane: "+strconv.Quote(string(k.Face.Lane))+" is not a lane, and draws as quiet")
	}
	if k.Face.Mark != NoMark && k.Face.Mark != MarkPage && k.Face.Mark != MarkOut {
		out = append(out, "mark: "+strconv.Quote(string(k.Face.Mark))+" is not a mark, and draws as none")
	}
	out = append(out, pictureProblems(k.Face)...)
	out = append(out, gaugeProblems(k.Face)...)
	if a := k.Answer; a != nil { // checked as a tile's picture is
		if a.Image == "" && len(a.Frames) == 0 {
			out = append(out, "answer: no image or frames")
		}
		for _, p := range pictureProblems(Face{Kind: Tile, Image: a.Image, Frames: a.Frames, Fps: a.Fps}) {
			out = append(out, "answer: "+strings.TrimPrefix(strings.TrimPrefix(p, "image: "), "frames: "))
		}
	}
	for _, p := range []struct {
		what string
		a    *Action
	}{{"tap", k.Tap}, {"hold", k.Hold}, {"doubleTap", k.DoubleTap}} {
		if p.a != nil && p.a.Kind == kindOpen && !config.WebURL(p.a.Link) {
			out = append(out, p.what+": "+strconv.Quote(p.a.Link)+" is not an https link")
		}
	}
	return out
}

// pictureProblems says what in a face's picture deckd cannot use: an address of no kind it reads, too many frames,
// a frame rate out of range, a picture on a key that shows none, or a picture key without one.
func pictureProblems(f Face) []string {
	var out []string
	shows := f.Kind == Tile || f.Kind == Picture || f.Kind == Logo
	switch {
	case !shows && (f.Image != "" || len(f.Frames) > 0):
		out = append(out, fmt.Sprintf("image: a %s key shows no picture", kindNames[f.Kind]))
	case f.Kind == Picture && f.Image == "" && len(f.Frames) == 0:
		out = append(out, "image: a picture key with no image or frames")
	case f.Kind == Logo && f.Image == "" && len(f.Frames) == 0 && f.Icon == "":
		out = append(out, "image: a logo key with no image, frames or icon")
	}
	if f.Kind == Logo && strings.TrimSpace(f.State) != "" {
		out = append(out, "state: a logo key shows its words as one line under the picture, and no state")
	}
	if f.Image != "" && !pictureAddress(f.Image) {
		out = append(out, "image: "+strconv.Quote(clip(f.Image))+" is not a file, an https address or a data: picture")
	}
	if fmtName := unreadFormat(f.Image); fmtName != "" {
		out = append(out, "image: "+strconv.Quote(clip(f.Image))+" is "+fmtName+", which deckd does not read: PNG, JPEG, GIF, WebP, SVG, BMP, TIFF or HEIC")
	}
	if f.Kind == Picture && (strings.TrimSpace(f.Words) != "" || strings.TrimSpace(f.State) != "" || f.Lane != "") {
		out = append(out, "words, state, lane: a picture key shows its picture across the whole key, and draws none of them")
	}
	if len(f.Frames) > maxFrames {
		out = append(out, fmt.Sprintf("frames: %d, the most is %d", len(f.Frames), maxFrames))
	}
	for i, a := range f.Frames {
		if !pictureAddress(a) {
			out = append(out, fmt.Sprintf("frames: frame %d, %s, is not a file, an https address or a data: picture", i+1, strconv.Quote(clip(a))))
			break
		}
	}
	if f.Fps < 0 || f.Fps > 120 {
		out = append(out, fmt.Sprintf("fps: %d is not 1 to 120, and plays as %d", f.Fps, min(max(framesFps(f.Fps), 1), 120)))
	}
	return out
}

// unreadFormat names a picture file's format by its ending when deckd reads no such picture, "" otherwise.
func unreadFormat(addr string) string {
	switch strings.ToLower(path.Ext(strings.SplitN(addr, "?", 2)[0])) {
	case ".avif":
		return "AVIF"
	case ".pdf":
		return "a PDF"
	}
	return ""
}

// maxFrames is the most frames a face may have: 960 frames of a key fill the 20 million pixels a picture may hold,
// where 240 was 2 s at 120 a second (graphics review of 2026-12-12).
const maxFrames = 960

// overShare is the most a share may be over 1 and still be taken as 1 without a word, as the libraries take it.
const overShare = 1.05

// shareProblems says what is wrong with a share from 0 to 1: one well over 1 is most likely a percent (42 for 0.42).
func shareProblems(what string, v float64) []string {
	switch {
	case math.IsNaN(v):
		return []string{fmt.Sprintf("%s: not a number (0 divided by 0?), and draws as 0", what)}
	case v > overShare:
		return []string{fmt.Sprintf("%s: %g is not 0 to 1 (%g%% is %g), and draws as 1", what, v, v, v/100)}
	case v < 0:
		return []string{fmt.Sprintf("%s: %g is below 0, and draws as 0", what, v)}
	}
	return nil
}

// gaugeProblems says what in a face's gauge deckd leaves out or cannot use: a part its kind does not draw, more rows,
// bars or colours than it takes, a colour that is not "#rrggbb", a level outside 0 to 1, a lane that is not one.
func gaugeProblems(f Face) []string {
	var out []string
	name := kindNames[f.Kind]
	gauge := f.Kind == Meter || f.Kind == Dial
	if f.Progress != nil && !gauge && f.Kind != Tile {
		out = append(out, fmt.Sprintf("progress: a %s key shows none (a meter, a dial or a tile does)", name))
	}
	if p := f.Progress; p != nil && !p.Loading {
		out = append(out, shareProblems("progress", p.Share)...)
	}
	for i, b := range f.Bars {
		out = append(out, shareProblems(fmt.Sprintf("bars: row %d's progress", i+1), b.Progress)...)
	}
	if f.Reading != "" && !gauge {
		out = append(out, fmt.Sprintf("reading: a %s key shows none (a meter or a dial does)", name))
	}
	switch {
	case len(f.Bars) > 0 && f.Kind != Meter:
		out = append(out, fmt.Sprintf("bars: a %s key has no rows (a meter does)", name))
	case len(f.Bars) > maxBars:
		out = append(out, fmt.Sprintf("bars: %d, the most is %d", len(f.Bars), maxBars))
	}
	for i, b := range f.Bars {
		if b.Lane != "" && !lanes[b.Lane] {
			out = append(out, fmt.Sprintf("bars: row %d's lane %s is not a lane, and draws in the key's colour", i+1, strconv.Quote(string(b.Lane))))
		}
	}
	switch {
	case f.Kind != Levels && (len(f.Levels) > 0 || f.Segments || f.Peaks):
		out = append(out, fmt.Sprintf("levels: a %s key has no bars (a levels key does)", name))
	case len(f.Levels) > maxLevels:
		out = append(out, fmt.Sprintf("levels: %d, the most is %d", len(f.Levels), maxLevels))
	}
	for i, v := range f.Levels {
		if v < 0 || v > 1 {
			out = append(out, fmt.Sprintf("levels: bar %d is %g, not 0 to 1, and draws as %g", i+1, v, min(max(v, 0), 1)))
			break
		}
	}
	out = append(out, shareProblems("warnAt", f.WarnAt)...)
	out = append(out, shareProblems("alertAt", f.AlertAt)...)
	// Parts a key draws in place of another, left out without a word before (review of PR 62).
	if f.Kind == Dial && f.Words != "" && f.State != "" {
		out = append(out, "state: a dial shows its words under the arc, so its state is not drawn")
	}
	if f.Kind == Meter && len(f.Bars) > 0 {
		if f.Progress != nil {
			out = append(out, "progress: a meter with rows shows its rows, not progress")
		}
		if f.Reading != "" {
			out = append(out, "reading: a meter with rows shows its rows, not a reading")
		}
	}
	hasGauge := gauge || f.Kind == Levels || (f.Kind == Tile && f.Progress != nil)
	if !hasGauge && (len(f.Colors) > 0 || f.WarnAt != 0 || f.AlertAt != 0) {
		out = append(out, fmt.Sprintf("colors: a %s key with no progress has no gauge to colour (nor warnAt or alertAt)", name))
	}
	if len(f.Colors) > maxColors {
		out = append(out, fmt.Sprintf("colors: %d, the most is %d", len(f.Colors), maxColors))
	}
	for _, c := range f.Colors {
		if !hexColor(c) {
			out = append(out, "colors: "+strconv.Quote(clip(c))+" is not a colour as #rrggbb, and is left out")
		}
	}
	return out
}

// pictureAddress reports whether a is an address deckd reads a picture from.
func pictureAddress(a string) bool {
	switch {
	case strings.HasPrefix(a, "https://"):
		return config.WebURL(a)
	case strings.HasPrefix(a, "data:"):
		return strings.HasPrefix(a, "data:image/") && strings.Contains(a, ";base64,")
	}
	return strings.HasPrefix(a, "/") || strings.HasPrefix(a, "~/")
}

// clip keeps an address short enough to name in a problem.
func clip(a string) string {
	if len(a) > 60 {
		return a[:60] + "..."
	}
	return a
}
