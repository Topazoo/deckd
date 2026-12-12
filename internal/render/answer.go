package render

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"
	"sync"

	"github.com/topazoo/deckd/internal/face"
)

// checkIcon is the check of check-circle on its own, grown to fill the icon's square: the tick a success draws in its
// key. It is made from the icon set's own file (its first outline is the check, the rest the ring), so it has the set's
// weight and needs no file of its own.
const checkIcon = "check"

var (
	checkOnce sync.Once
	checkMade []pathOp
	checkErr  error
)

// checkOps is checkIcon's outline: check-circle's first subpath, moved and scaled to fill most of the icon grid.
func checkOps() ([]pathOp, error) {
	checkOnce.Do(func() {
		ops, err := iconOps("check-circle")
		if err != nil {
			checkErr = err
			return
		}
		var first []pathOp
		for _, o := range ops {
			first = append(first, o)
			if o.op == 'Z' {
				break
			}
		}
		minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
		for _, o := range first {
			for _, p := range o.p[:pointsOf(o.op)] {
				minX, minY, maxX, maxY = math.Min(minX, p[0]), math.Min(minY, p[1]), math.Max(maxX, p[0]), math.Max(maxY, p[1])
			}
		}
		s := iconGrid * 0.86 / math.Max(maxX-minX, maxY-minY)
		dx := (iconGrid - (maxX-minX)*s) / 2
		dy := (iconGrid - (maxY-minY)*s) / 2
		for _, o := range first {
			q := o
			for i := range q.p[:pointsOf(q.op)] {
				q.p[i] = [2]float64{(o.p[i][0]-minX)*s + dx, (o.p[i][1]-minY)*s + dy}
			}
			checkMade = append(checkMade, q)
		}
	})
	return checkMade, checkErr
}

// pointsOf is how many points an outline operation carries.
func pointsOf(op byte) int {
	switch op {
	case 'M', 'L':
		return 1
	case 'Q':
		return 2
	case 'C':
		return 3
	}
	return 0
}

// inlineAnswer says whether key k shows its success in place: the check where its icon was and the word in green on
// its bottom line, the key's own words as they were. A tile with an icon or a picture does, and a chat; any other key,
// and a word too long for that line, shows the success over the whole key (tileFlash), as before.
func inlineAnswer(k face.Key) bool {
	if k.Flash == "" || !k.FlashOK || k.FlashBusy || k.HoldFill > 0 || k.Quote {
		return false
	}
	switch {
	case k.Kind == face.Tile && (k.Icon != "" || k.Image != ""):
	case k.Kind == face.Chat:
	default:
		return false
	}
	return Advance(answerWord(k), 17, fontLabel) <= stateW
}

func answerWord(k face.Key) string { return strings.ToUpper(strings.TrimSpace(k.Flash)) }

// answerProgress is how far a success's check has drawn, 0 to 1: its motion's seconds over AnswerDraw, and whole once
// the motion has ended.
func answerProgress(k face.Key) float64 {
	if k.Anim != face.AnimAnswer {
		return 1
	}
	return math.Min(1, math.Max(0, k.Phase/face.AnswerDraw.Seconds()))
}

// answerInk is the colour of a key's answer: green on a grey key, and the key's own words' colour on a key filled
// with its lane's colour, where green does not read (green on amber, 2026-12-11).
func answerInk(t tone, wordCol color.NRGBA) color.NRGBA {
	if t == tonePlain {
		return tGreen
	}
	return wordCol
}

// answerCheck draws the check in the square at x, y of side size, shown from the left as far as t of its width, so it
// draws itself as the motion goes: from the short stroke to the long one.
func (d *drawer) answerCheck(x, y, size, t float64, col color.NRGBA) {
	img := d.c.img
	r := image.Rect(int(x), int(y), int(math.Ceil(x+size)), int(math.Ceil(y+size))).Intersect(img.Bounds())
	var saved *image.RGBA
	if t < 1 {
		saved = image.NewRGBA(r)
		draw.Draw(saved, r, img, r.Min, draw.Src)
	}
	d.c.icon(checkIcon, x, y, size, col)
	if t >= 1 {
		return
	}
	cut := int(math.Round(x + t*size))
	for py := r.Min.Y; py < r.Max.Y; py++ {
		for px := max(cut, r.Min.X); px < r.Max.X; px++ {
			img.SetRGBA(px, py, saved.RGBAAt(px, py))
		}
	}
}
