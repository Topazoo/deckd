// Package pictures keeps the pictures keys show: a gallery's, each across a square of keys, and any key's own, in a
// tile's icon place or across the whole key. A picture is named by its address: a file (~ is your home), an https
// address, or one Name and Frames give for a picture sent as data or made of frames. An https picture is fetched
// once, by running curl as deckd runs gh and aws (so deckd itself opens no outside connection), and kept in a folder
// of its own. A GIF is decoded into its frames at the size it was made; only the frame on show is scaled, once for all
// the keys it covers.
//
// The store keeps the pictures the deck drew lately, up to a budget of pixels, the least lately drawn going first,
// and lets go of any not drawn for ten minutes. A gallery's pictures are a sequence: drawing one loads the one before
// it and the one after, so stepping to the next shows it at once.
package pictures

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/gif"
	_ "image/jpeg" // still pictures
	_ "image/png"

	_ "golang.org/x/image/webp" // still WebP; other formats go through sips (convert.go)
	"math"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	xdraw "golang.org/x/image/draw"

	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/face"
)

// Runner runs a program without a shell and returns what it printed.
type Runner func(ctx context.Context, name string, args ...string) ([]byte, error)

// Curl runs the real program.
func Curl(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...) // #nosec G204 -- curl with an address from the person's own settings, no shell
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if i := strings.IndexByte(msg, '\n'); i >= 0 {
			msg = msg[:i]
		}
		return out, fmt.Errorf("%w: %s", err, msg)
	}
	return out, nil
}

const (
	curlPath    = "/usr/bin/curl"
	maxBytes    = 8 << 20          // the largest picture file it takes
	maxSide     = 1024             // the widest or tallest picture
	maxPixels   = 20_000_000       // a picture's pixels over all its frames: about 80 MB decoded
	fetchFor    = 45 * time.Second // curl's own limit is 30 s
	keyPx       = 144              // a key's picture, in the renderer's pixels
	gapPx       = 18               // the gap between two keys, in the same pixels: what the gap hides of a picture
	pixelBudget = 60_000_000       // pixels kept decoded over every picture: about 240 MB
	forget      = 10 * time.Minute // a picture not drawn for this long is let go
	recent      = 2 * time.Second  // a picture drawn this lately stays, whatever the budget
	retry       = 30 * time.Second // a picture that failed is tried again after this, when it is drawn
	maxFrames   = 960              // frames a picture made of frames may have: key-sized ones fill maxPixels
)

type state int

const (
	loading state = iota
	ready
	failed
)

type picture struct {
	state  state
	why    string
	at     time.Time       // when it failed
	used   time.Time       // when it was last drawn or asked for
	pixels int             // its pixels over all its frames, decoded
	frames []*image.RGBA   // each frame whole, at the picture's own size
	ends   []time.Duration // when each frame ends, from the start of the loop
	total  time.Duration   // the loop's length; 0 for a still picture
	shown  struct {        // the last block drawn: which frame, how many keys wide and tall, and the block itself
		frame, wide, tall int
		landscape         bool
		img               *image.RGBA
	}
}

// Store keeps the pictures keys show.
type Store struct {
	mu     sync.Mutex
	order  []string       // the gallery's pictures, in its order
	index  map[string]int // address -> place in order
	cache  string         // where fetched pictures are kept
	run    Runner
	ready  func() // a picture finished loading: the deck draws again
	log    func(string, ...any)
	pics   map[string]*picture
	now    func() time.Time
	budget int // pixels kept decoded over every picture
}

// New is a store fetching https pictures into cache with run; ready is called each time a picture has loaded or
// failed. log may be nil.
func New(cache string, run Runner, ready func(), log func(string, ...any)) *Store {
	if log == nil {
		log = func(string, ...any) {}
	}
	return &Store{index: map[string]int{}, cache: cache, run: run, ready: ready, log: log, pics: map[string]*picture{},
		now: time.Now, budget: pixelBudget}
}

// Sequence sets the gallery's pictures, in its order: drawing one loads its neighbours, wrapping at the ends.
func (s *Store) Sequence(addrs []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.order, s.index = nil, map[string]int{}
	for _, a := range addrs {
		if _, dup := s.index[a]; !dup {
			s.index[a] = len(s.order)
			s.order = append(s.order, a)
		}
	}
}

// Part is a key's picture, for render.SetPictures. A Picture key gets the keySize square at its place in its span x
// span square of keys; a Tile key, which shows the picture where its icon would go, gets the frame whole. The frame is
// the one its Phase (seconds into the loop) falls in. ok is false while the picture loads; why says why it cannot be
// shown.
func (s *Store) Part(k face.Key) (part image.Image, ok bool, why string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.want(k.Image)
	switch p.state {
	case loading:
		return nil, false, ""
	case failed:
		return nil, false, p.why
	}
	i := p.frameAt(k.Phase)
	if k.Kind != face.Picture {
		return p.frames[i], true, ""
	}
	wide, tall := BlockOf(k)
	if k.Col < 0 || k.Row < 0 || k.Col >= wide || k.Row >= tall {
		return nil, false, "not in its block"
	}
	landscape := k.Console && wide > tall
	if p.shown.img == nil || p.shown.frame != i || p.shown.wide != wide || p.shown.tall != tall || p.shown.landscape != landscape {
		p.shown.frame, p.shown.wide, p.shown.tall, p.shown.landscape = i, wide, tall, landscape
		p.shown.img = blockOf(p.frames[i], wide, tall)
		if landscape {
			fillLandscape(p.shown.img, fitFrame(p.frames[i].Bounds().Size(), p.shown.img.Bounds().Size()))
		}
	}
	x, y := k.Col*(keyPx+gapPx), k.Row*(keyPx+gapPx)
	return p.shown.img.SubImage(image.Rect(x, y, x+keyPx, y+keyPx)), true, ""
}

// The phases Clock gives a key whose picture does not move: what the deck draws differs with them, so a key is drawn
// again when its picture arrives or fails.
const (
	PhaseLoading = -1.0 // the picture is on its way
	PhaseFailed  = -2.0 // it cannot be shown
)

// Clock is where key k's picture is at t seconds into the deck's motion: the start of the frame on show, so the key
// changes only when its frame does, and whether the picture moves at all. A still picture is at 0, one on its way at
// PhaseLoading and one that cannot be shown at PhaseFailed; none of them moves.
func (s *Store) Clock(k face.Key, t float64) (phase float64, moves bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.pics[k.Image]
	switch {
	case p == nil || p.state == loading:
		return PhaseLoading, false
	case p.state == failed:
		return PhaseFailed, false
	case len(p.frames) <= 1 || p.total <= 0:
		return 0, false
	}
	loop := p.total.Seconds()
	t = math.Max(t, 0)
	i := p.frameAt(t)
	start := math.Floor(t/loop) * loop
	if i > 0 {
		start += p.ends[i-1].Seconds()
	}
	return start, true
}

// want is the picture at addr, loading it if need be, with its neighbours in the gallery's order loading too, and
// marked as drawn now; pictures not drawn for a while, and beyond the budget the least lately drawn, are let go.
// Called with mu held.
func (s *Store) want(addr string) *picture {
	now := s.now()
	wanted := []string{addr}
	if i, ok := s.index[addr]; ok && len(s.order) > 1 {
		n := len(s.order)
		wanted = append(wanted, s.order[(i+n-1)%n], s.order[(i+1)%n])
	}
	for _, a := range wanted {
		p := s.pics[a]
		if p == nil || (p.state == failed && now.Sub(p.at) > retry) {
			p = &picture{state: loading}
			s.pics[a] = p
			go s.load(a, p)
		}
		p.used = now
	}
	s.letGo(now)
	return s.pics[addr]
}

// Tidy lets go of the pictures not drawn lately once a minute until ctx ends. letGo ran only when a picture was drawn,
// so the frames decoded for the gallery (up to the budget, about 240 MB) stayed after it was left, until some other
// picture was drawn (growth review of 2026-12-12, S2).
func (s *Store) Tidy(ctx context.Context) {
	t := time.NewTicker(tidyEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.mu.Lock()
			s.letGo(s.now())
			s.mu.Unlock()
		}
	}
}

// tidyEvery is how often Tidy lets go of pictures; a variable so tests run it sooner.
var tidyEvery = time.Minute

// cacheKeep is how long a fetched picture stays in the cache unused.
const cacheKeep = 30 * 24 * time.Hour

// CleanCache deletes the fetched pictures in cache not used for cacheKeep, and pieces of fetches that never finished:
// an extension that shows an https picture whose address changes would add a file for each address for good (growth
// review of 2026-12-12, S3). A file in use is touched each time it is read (fetch). It says how many it deleted.
func CleanCache(cache string, now time.Time) int {
	entries, err := os.ReadDir(cache)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if now.Sub(info.ModTime()) > cacheKeep || (strings.HasSuffix(e.Name(), ".part") && now.Sub(info.ModTime()) > fetchFor) {
			if os.Remove(filepath.Join(cache, e.Name())) == nil {
				n++
			}
		}
	}
	return n
}

// letGo lets go of the pictures not drawn for a while, then, while the pictures kept are over the budget, of the
// least lately drawn. One drawn in the last moments stays. Called with mu held.
func (s *Store) letGo(now time.Time) {
	total := 0
	for a, p := range s.pics {
		if now.Sub(p.used) > forget {
			delete(s.pics, a)
			continue
		}
		total += p.pixels
	}
	if total <= s.budget {
		return
	}
	addrs := make([]string, 0, len(s.pics))
	for a := range s.pics {
		addrs = append(addrs, a)
	}
	sort.Slice(addrs, func(i, j int) bool { return s.pics[addrs[i]].used.Before(s.pics[addrs[j]].used) })
	for _, a := range addrs {
		if total <= s.budget {
			return
		}
		if p := s.pics[a]; now.Sub(p.used) > recent {
			total -= p.pixels
			delete(s.pics, a)
		}
	}
}

// load reads the picture at addr into p, then says so.
func (s *Store) load(addr string, p *picture) {
	frames, ends, err := s.read(addr)
	s.mu.Lock()
	if err != nil {
		p.state, p.why, p.at = failed, why(err), s.now()
		s.log("pictures: %s: %v", short(addr), err)
	} else {
		p.state, p.frames, p.ends = ready, frames, ends
		for _, f := range frames {
			p.pixels += f.Bounds().Dx() * f.Bounds().Dy()
		}
		if len(frames) > 1 {
			p.total = ends[len(ends)-1]
		}
	}
	s.mu.Unlock()
	if s.ready != nil {
		s.ready()
	}
}

// short is an address as a log line names it: the start of it.
func short(addr string) string {
	if len(addr) > 120 {
		return addr[:120] + "..."
	}
	return addr
}

// Problems the key can name, in a few words.
var (
	errNotFound = errors.New("not found")
	errFetch    = errors.New("could not fetch")
	errNotImage = errors.New("not a picture")
	errTooBig   = errors.New("too big")
)

func why(err error) string {
	var f formatError
	if errors.As(err, &f) {
		return f.Error()
	}
	for _, e := range []error{errNotFound, errFetch, errNotImage, errTooBig} {
		if errors.Is(err, e) {
			return e.Error()
		}
	}
	return "cannot read it"
}

// read is the frames of the picture at addr: one sent as data, one made of frames, a file, or an https picture
// fetched first.
func (s *Store) read(addr string) ([]*image.RGBA, []time.Duration, error) {
	if addr == dataPrefix+"invalid" {
		return nil, nil, fmt.Errorf("%w: a data: address that is not base64 image data", errNotImage)
	}
	if data, ok := lookup(addr); ok {
		return s.decodeAny(addr, data)
	}
	if list, ok := framesOf(addr); ok {
		return s.readFrames(list)
	}
	if strings.HasPrefix(addr, dataPrefix) || strings.HasPrefix(addr, framesPrefix) {
		return nil, nil, fmt.Errorf("%w: sent as data, and no longer kept", errNotFound)
	}
	file := config.Expand(addr)
	if strings.HasPrefix(addr, "https://") {
		var err error
		if file, err = s.fetch(addr); err != nil {
			return nil, nil, err
		}
	}
	fi, err := os.Stat(file)
	switch {
	case err != nil:
		return nil, nil, fmt.Errorf("%w: %v", errNotFound, err)
	case !fi.Mode().IsRegular():
		return nil, nil, fmt.Errorf("%w: not a file", errNotFound)
	case fi.Size() > maxBytes:
		return nil, nil, fmt.Errorf("%w: %d bytes", errTooBig, fi.Size())
	}
	data, err := os.ReadFile(file) // #nosec G304 -- a picture the person's settings name, or one fetched for them
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %v", errNotFound, err)
	}
	return s.decodeAny(addr, data)
}

// fetch keeps an https picture in the cache, fetching it with curl the first time, and returns its file.
func (s *Store) fetch(addr string) (string, error) {
	u, err := url.Parse(addr)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return "", fmt.Errorf("%w: not an https address", errFetch)
	}
	ext := strings.ToLower(path.Ext(u.Path))
	switch ext {
	case ".gif", ".png", ".jpg", ".jpeg":
	default:
		ext = ".img"
	}
	sum := sha256.Sum256([]byte(addr))
	file := filepath.Join(s.cache, hex.EncodeToString(sum[:12])+ext)
	if fi, err := os.Stat(file); err == nil && fi.Mode().IsRegular() && fi.Size() > 0 {
		now := s.now()
		_ = os.Chtimes(file, now, now) // in use: CleanCache keeps it
		return file, nil
	}
	if err := os.MkdirAll(s.cache, 0o700); err != nil {
		return "", fmt.Errorf("%w: %v", errFetch, err)
	}
	tmp := file + ".part"
	ctx, cancel := context.WithTimeout(context.Background(), fetchFor)
	defer cancel()
	_, err = s.run(ctx, curlPath, "--silent", "--show-error", "--fail", "--location", "--proto", "=https", "--proto-redir", "=https",
		"--max-time", "30", "--max-filesize", strconv.Itoa(maxBytes), "--output", tmp, "--", addr)
	if err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("%w: %v", errFetch, err)
	}
	if err := os.Rename(tmp, file); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("%w: %v", errFetch, err)
	}
	return file, nil
}

// decode reads a GIF into its frames and when each ends, or a PNG or JPEG into one still frame.
// decodeAny is decode, with a picture in a format sips draws turned into PNG first, and an animated PNG said to show
// its first frame only (Go's PNG reader reads no more).
func (s *Store) decodeAny(addr string, data []byte) ([]*image.RGBA, []time.Duration, error) {
	kind, err := convertible(data)
	if err != nil {
		return nil, nil, err
	}
	if kind != "" {
		if data, err = s.convert(data, kind); err != nil {
			return nil, nil, err
		}
	} else if animatedPNG(data) {
		s.log("picture %s: an animated PNG, of which deckd shows the first frame; send a GIF, or frames", clipRef(addr))
	}
	return decode(data)
}

// animatedPNG says whether a PNG has an animation control chunk (acTL) before its first image data (IDAT).
func animatedPNG(data []byte) bool {
	if !bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
		return false
	}
	for at := 8; at+8 <= len(data); {
		n := int(binary.BigEndian.Uint32(data[at:]))
		switch string(data[at+4 : at+8]) {
		case "acTL":
			return true
		case "IDAT":
			return false
		}
		if n < 0 || at+12+n > len(data) {
			return false
		}
		at += 12 + n
	}
	return false
}

func decode(data []byte) ([]*image.RGBA, []time.Duration, error) {
	if !bytes.HasPrefix(data, []byte("GIF8")) {
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return nil, nil, fmt.Errorf("%w: %v", errNotImage, err)
		}
		if err := sizeOK(cfg.Width, cfg.Height, 1); err != nil {
			return nil, nil, err
		}
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, nil, fmt.Errorf("%w: %v", errNotImage, err)
		}
		return []*image.RGBA{toRGBA(img)}, []time.Duration{0}, nil
	}
	cfg, err := gif.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %v", errNotImage, err)
	}
	if err := sizeOK(cfg.Width, cfg.Height, 1); err != nil {
		return nil, nil, err
	}
	g, err := gif.DecodeAll(bytes.NewReader(data))
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %v", errNotImage, err)
	}
	if len(g.Image) == 0 {
		return nil, nil, fmt.Errorf("%w: no frames", errNotImage)
	}
	if err := sizeOK(g.Config.Width, g.Config.Height, len(g.Image)); err != nil {
		return nil, nil, err
	}
	frames, ends := composite(g)
	return frames, ends, nil
}

// sizeOK refuses a picture too wide or tall, or with too many pixels over its frames to keep decoded.
func sizeOK(w, h, frames int) error {
	switch {
	case w < 1 || h < 1:
		return fmt.Errorf("%w: %d x %d", errNotImage, w, h)
	case w > maxSide || h > maxSide:
		return fmt.Errorf("%w: %d x %d, over %d", errTooBig, w, h, maxSide)
	case w*h*frames > maxPixels:
		return fmt.Errorf("%w: %d frames of %d x %d", errTooBig, frames, w, h)
	}
	return nil
}

// composite draws a GIF's frames in turn on one canvas, as a browser shows them, keeping each whole frame, and how a
// frame leaves the canvas after it (its disposal). A delay of 0 or 10 ms is 100 ms, as browsers play it.
func composite(g *gif.GIF) ([]*image.RGBA, []time.Duration) {
	bounds := image.Rect(0, 0, g.Config.Width, g.Config.Height)
	canvas := image.NewRGBA(bounds)
	frames := make([]*image.RGBA, 0, len(g.Image))
	ends := make([]time.Duration, 0, len(g.Image))
	var at time.Duration
	for i, fr := range g.Image {
		area := fr.Bounds().Intersect(bounds)
		var disposal byte
		if i < len(g.Disposal) {
			disposal = g.Disposal[i]
		}
		var before *image.RGBA
		if disposal == gif.DisposalPrevious {
			before = clone(canvas)
		}
		draw.Draw(canvas, area, fr, area.Min, draw.Over)
		frames = append(frames, clone(canvas))
		d := 100 * time.Millisecond
		if i < len(g.Delay) && g.Delay[i] > 1 {
			d = time.Duration(g.Delay[i]) * 10 * time.Millisecond
		}
		at += d
		ends = append(ends, at)
		switch disposal {
		case gif.DisposalBackground:
			draw.Draw(canvas, area, image.Transparent, image.Point{}, draw.Src)
		case gif.DisposalPrevious:
			canvas = before
		}
	}
	return frames, ends
}

// frameAt is the frame on show t seconds into the picture's animation, which loops.
func (p *picture) frameAt(t float64) int {
	if len(p.frames) <= 1 || p.total <= 0 {
		return 0
	}
	// Rounded to whole nanoseconds, then wrapped: a frame's start in float seconds came back a nanosecond short at
	// times, which is the frame before (34 of 1,200 frames of a 24 fps animation showed twice, and the next was
	// skipped), and the end of a loop did not wrap, so its last frame showed twice and its first was skipped.
	at := time.Duration(math.Round(math.Max(t, 0)*float64(time.Second))) % p.total
	return min(sort.Search(len(p.ends), func(i int) bool { return p.ends[i] > at }), len(p.frames)-1)
}

// BlockOf is the block of keys a Picture key's image stands across, in keys: Wide x Tall when it has them (a picture
// key named over a rectangle), else the gallery's Span square.
func BlockOf(k face.Key) (wide, tall int) {
	if k.Wide > 0 || k.Tall > 0 {
		return max(k.Wide, 1), max(k.Tall, 1)
	}
	return max(k.Span, 1), max(k.Span, 1)
}

// blockOf draws a frame across wide x tall keys and the gaps between them, as large as it fits and in the middle, on
// black: sharp pixels when it is scaled up twice or more (a small sprite), smooth below that.
func blockOf(src *image.RGBA, wide, tall int) *image.RGBA {
	bw, bh := wide*keyPx+(wide-1)*gapPx, tall*keyPx+(tall-1)*gapPx
	dst := image.NewRGBA(image.Rect(0, 0, bw, bh))
	draw.Draw(dst, dst.Bounds(), image.Black, image.Point{}, draw.Src)
	size := src.Bounds().Size()
	at := fitFrame(size, dst.Bounds().Size())
	var scaler xdraw.Interpolator = xdraw.CatmullRom
	if bw >= size.X*2 && bh >= size.Y*2 {
		scaler = xdraw.NearestNeighbor
	}
	scaler.Scale(dst, at, src, src.Bounds(), xdraw.Over, nil)
	return dst
}

func clone(m *image.RGBA) *image.RGBA {
	c := image.NewRGBA(m.Bounds())
	copy(c.Pix, m.Pix)
	return c
}

func toRGBA(m image.Image) *image.RGBA {
	b := m.Bounds()
	c := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(c, c.Bounds(), m, b.Min, draw.Src)
	return c
}
