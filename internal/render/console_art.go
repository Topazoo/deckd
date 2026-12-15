package render

import (
	"bytes"
	"github.com/topazoo/deckd/internal/face"
	xdraw "golang.org/x/image/draw"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"strings"
	"sync"
)

var consoleSymbols = map[string]string{"artifact": "stack", "agent-claude": "sparkle", "agent-codex": "terminal", "broadcast": "monitor-arrow-up", "bubble": "chat-circle", "calendar-day": "clock-counter-clockwise", "calendar-soon": "clock-counter-clockwise", "console": "terminal-window", "deploy": "arrow-up-right", "fingerprint": "shield-check", "gauge": "circle-notch", "home": "app-window", "inbox": "folder-simple", "input-settings": "gear", "job-paused": "hourglass-medium", "job-running": "circle-notch", "lock": "lock-key", "log-clear": "check-circle", "log-failure": "warning", "logbook": "book-open-text", "mac-input": "microphone", "mac-input-muted": "microphone-slash", "offer-bubble": "chat-circle-text", "permission": "key", "phone-x": "phone-x", "plan-add": "plus-circle", "plan-cut": "x-circle", "play": "caret-right", "pr-broken": "x-circle", "pr-pending": "clock-counter-clockwise", "pr-ready": "check-circle", "pr-review": "git-pull-request", "question-bubble": "question", "release": "git-merge", "repository": "github-logo", "review-request": "git-pull-request", "shortcuts": "sparkle", "sliders": "gear", "timer": "clock-counter-clockwise", "toggle": "circle-notch", "tower": "stack", "worktree": "git-branch"}
var glyphCache sync.Map
var browserIcons sync.Map

type glyphKey struct {
	name string
	size int
}

// LoadBrowserIcons runs once on a worker. No AppKit work or disk access on a frame.
func LoadBrowserIcons(names []string) {
	for _, s := range names {
		if b := browserPNG(s); len(b) > 0 {
			if im, err := png.Decode(bytes.NewReader(b)); err == nil && visibleAppIcon(im) {
				browserIcons.Store(s, im)
			}
		}
	}
}

// AppKit can return a transparent or nearly black mask even when it
// successfully encoded a PNG. Prefer a visible symbol on the dark keys.
func visibleAppIcon(im image.Image) bool {
	b := im.Bounds()
	stride := max(1, min(b.Dx(), b.Dy())/32)
	total, visible := 0, 0
	for y := b.Min.Y; y < b.Max.Y; y += stride {
		for x := b.Min.X; x < b.Max.X; x += stride {
			r, g, blue, a := im.At(x, y).RGBA()
			if a >= 0x6000 && max(r, g, blue) > 0x5000 {
				visible++
			}
			total++
		}
	}
	return visible > 0 && visible*25 >= total
}

func (d *drawer) art(name string, x, y, n int, col color.NRGBA) {
	alias := map[string]string{"chat-circle-text": "offer-bubble", "chat-circle-dots": "bubble", "chat-circle": "bubble", "notebook": "book-open-text", "microphone-slash": "microphone", "video-camera-slash": "video-camera", "app-window": "browsers", "lock-key": "key", "terminal-window": "terminal", "dots-three-outline": "sliders"}
	base := name
	if a := alias[name]; a != "" {
		base = a
	}
	ck := glyphKey{base, n}
	v, found := glyphCache.Load(ck)
	if !found {
		var src image.Image
		if icon, ok := browserIcons.Load(base); ok {
			src = icon.(image.Image)
		} else if !strings.ContainsAny(base, "./\\") {
			src = themeImage("art/" + base)
		}
		if src != nil {
			scaled := image.NewRGBA(image.Rect(0, 0, n, n))
			xdraw.CatmullRom.Scale(scaled, scaled.Bounds(), src, src.Bounds(), draw.Src, nil)
			v, _ = glyphCache.LoadOrStore(ck, scaled)
		}
	}
	if v != nil {
		draw.Draw(d.c.img, image.Rect(x, y, x+n, y+n), v.(*image.RGBA), image.Point{}, draw.Over)
	} else {

		symbol := base
		if alias := consoleSymbols[base]; alias != "" {
			symbol = alias
		}
		if !d.c.icon(symbol, float64(x), float64(y), float64(n), col) {
			d.c.icon("globe", float64(x), float64(y), float64(n), col)
		}
	}
	if strings.HasSuffix(name, "-slash") {
		a, b := float64(x), float64(y)
		s := float64(n)
		line := [][][2]float64{{{a + 4, b + 4}, {a + s - 4, b + s - 4}}}
		d.c.strokeLines(line, 10, hex(0x08111b))
		d.c.strokeLines(line, 5, col)
	}
}
func (d *drawer) plate(x, y, w, h, r float64, c color.NRGBA) {
	var p path
	p.roundRect(x, y, w, h, r, r, false)
	d.c.fill(&p, c)
}
func (d *drawer) brand(k face.Key, x, y, n float64, ink color.NRGBA) {
	if inlineAnswer(k) {
		if k.AnswerPicture {
			d.iconPicture(k, x, y, n)
		} else {
			d.answerCheck(x, y, n, answerProgress(k), mint)
		}
		return
	}
	if k.Image != "" {
		d.iconPicture(k, x, y, n)
		return
	}
	if len(k.Stack) > 0 {
		names := k.Stack
		available := false
		for _, name := range names {
			if _, ok := browserIcons.Load(name); ok {
				available = true
				break
			}
		}
		if !available {
			d.art("browsers", int(x), int(y), int(n), ink)
			return
		}
		phase := math.Max(0, k.Phase) / 3
		step := int(phase) % len(names)
		t := max(0, (phase-math.Floor(phase)-.84)/.16)
		t = t * t * (3 - 2*t)
		limit := min(len(names), 3)
		size := n - float64(limit-1)*4
		for z := limit - 1; z >= 0; z-- {
			i := z
			if t > .5 {
				i = (z + 1) % limit
			}
			j := (step + i) % len(names)
			pos := float64(i) - t
			if i == 0 {
				pos = t * float64(limit-1)
			}
			off := (pos - float64(limit-1)*.5) * 22
			dx := x + (n-size)/2 + off
			dy := y + (n-size)/2 + (float64(limit-1)-pos)*4 - 2
			d.plate(dx+3, dy+3, size-6, size-6, 10, hex(0x080e19))
			d.art(names[j], int(dx), int(dy), int(size), ink)
		}
		return
	}
	cx, cy := x+n/2, y+n/2
	box := func(a, b, w, h, r float64, c uint32) { d.plate(x+n*a, y+n*b, n*w, n*h, n*r, hex(c)) }
	if k.Icon == "circle-notch" && k.Anim == face.AnimSpin {
		d.c.iconTurned(k.Icon, x, y, n, k.Phase, ink)
		return
	}
	switch k.Icon {
	case "home-mode":
		for r := range 3 {
			if r == 1 && k.Name == "Reduced Home" {
				d.plate(x, y+n*.43, n, n*.14, n*.05, lilac)
				continue
			}
			for i := range 5 {
				d.plate(x+float64(i)*n*.21, y+n*(.20+.23*float64(r)), n*.16, n*.16, n*.032, ice)
			}
		}
		return
	case "granola":
		// The native icon can resolve to an empty monochrome mask. Use the
		// illustrated notebook with a green audio bookmark on every system.
		d.art("logbook", int(x), int(y), int(n), ink)
		d.plate(x+n*.51, y+n*.50, n*.49, n*.48, n*.12, hex(0x081726))
		for i, h := range []float64{.18, .35, .25} {
			d.plate(x+n*(.565+.145*float64(i)), y+n*(.74-h/2), n*.09, n*h, n*.04, mint)
		}
	case "waveform":
		for i, v := range []float64{.21, .56, .84, .45, .95, .72, .28} {
			tone := consoleMix(ice, lilac, float64(i)/6)
			if k.Lane == face.OK {
				tone = mint
				if k.Anim == "input-pulse" {
					tone = consoleMix(mint, ice, .5+.5*math.Cos(2*math.Pi*k.Phase-.7*float64(i)))
				}
			}
			d.plate(x+n*(.025+.14*float64(i)), cy-n*v/2, n*.094, n*v, n*.045, tone)
		}
	case "docker":
		if _, ok := browserIcons.Load("Docker"); ok {
			d.art("Docker", int(x), int(y), int(n), ink)
		} else {
			d.art("stack", int(x), int(y), int(n), ice)
		}
	case "agent-claude":
		for i := range 12 {
			sn, cs := math.Sincos((float64(i)/12 + k.Phase*.01) * 2 * math.Pi)
			col := hex(0xff9468)
			if i == 10 {
				col = honey
			}
			d.c.strokeLines([][][2]float64{{{cx + cs*n*.095, cy + sn*n*.095}, {cx + cs*n*.455, cy + sn*n*.455}}}, n*.107, col)
		}
	case "agent-codex":
		d.c.strokeLines([][][2]float64{{{x + n*.07, y + n*.21}, {x + n*.56, y + n*.21}, {x + n*.92, y + n*.52}, {x + n*.56, y + n*.84}, {x + n*.07, y + n*.84}, {x + n*.41, y + n*.52}, {x + n*.07, y + n*.21}}}, n*.096, ice)
	case "slack-logo":
		for i, c := range []uint32{0x36c5f0, 0x2eb67d, 0xec356f, 0xffb52c} {
			u := float64(i)
			sn, cs := math.Sincos(u * math.Pi / 2)
			a, b := cx+n*(-.12*cs+.265*sn), cy+n*(-.12*sn-.265*cs)
			w, h := n*.205, n*.465
			if i%2 == 1 {
				w, h = h, w
			}
			d.plate(a-w/2, b-h/2, w, h, n*.102, hex(c))
			d.disc(cx+n*(-.36*cs+.12*sn), cy+n*(-.36*sn-.12*cs), n*.102, hex(c))
		}
	case "github-logo":
		// The status light travels with the mark. The text and target stay still.
		t := k.Phase * math.Pi * 2
		d.ring(cx, cy, n*.48, 3, consoleMix(ink, hex(0x14202c), .58))
		d.c.iconTurned("github-logo", x+n*.105, y+n*.105+1.5*math.Sin(t), n*.79, .025*math.Sin(t), paper)
		d.disc(cx+n*.48*math.Cos(t), cy+n*.48*math.Sin(t), 4.4, ink)
	case "zoom":
		d.disc(cx, cy, n*.49, hex(0x3487ff))
		box(.18, .32, .42, .36, .06, 0xffffff)
		var p path
		p.moveTo(x+n*.64, y+n*.42)
		p.lineTo(x+n*.81, y+n*.3)
		p.lineTo(x+n*.81, y+n*.70)
		p.lineTo(x+n*.64, y+n*.58)
		p.close()
		d.c.fill(&p, paper)
	case "meet":
		box(.05, .19, .7, .62, .09, 0x10af77)
		box(.05, .19, .7, .20, .035, 0xffc634)
		box(.05, .20, .20, .59, .04, 0x4c91ff)
		box(.25, .39, .30, .22, 0, hexDark)
		box(.55, .19, .2, .2, .025, 0xff5348)
		var p path
		p.moveTo(x+n*.68, y+n*.48)
		p.lineTo(x+n*.97, y+n*.22)
		p.lineTo(x+n*.97, y+n*.78)
		p.lineTo(x+n*.68, y+n*.55)
		p.close()
		d.c.fill(&p, hex(0x28ce87))
	case "teams":
		d.disc(cx+n*.32, cy-n*.18, n*.11, hex(0x9f9aff))
		box(.67, .47, .3, .35, .10, 0x665ed9)
		d.disc(cx+n*.03, cy-n*.26, n*.155, hex(0xadaaff))
		box(.32, .44, .42, .46, .12, 0x8585f6)
		box(.03, .29, .52, .5, .06, 0x5249bc)
		d.c.text("T", x+n*.16, y+n*.70, n*.45, paper, 800, anchorStart)
	case "circuit", "circuit-cell":
		if k.Icon == "circuit" {
			for i := range 9 {
				c := ice
				if i == 1 || i == 6 || i == 8 {
					c = hex(0x3c516a)
				}
				d.plate(x+float64(i%3)*n/3+3, y+float64(i/3)*n/3+3, n/3-5, n/3-5, 4, c)
			}
			return
		}
		t := 0.0
		if k.Lane == face.OK {
			t = 5 * math.Sin(4*k.Phase+float64(k.N))
		}
		if k.Lane != face.Quiet {
			d.disc(72, 72, 31+t, ink)
			d.ring(72, 72, 44+t, 3, ink)
		} else {
			d.ring(72, 72, 32, 5, hex(0x34485d))
			d.disc(72, 72, 5, hex(0x405b75))
		}
	default:
		d.art(k.Icon, int(x), int(y), int(n), ink)
	}
}

const hexDark = 0x0b1820
