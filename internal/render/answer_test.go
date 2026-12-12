package render

import (
	"bytes"
	"image"
	"image/png"
	"math"
	"testing"

	"github.com/topazoo/deckd/internal/face"
)

func drawn(t *testing.T, k face.Key) image.Image {
	t.Helper()
	b, over := Draw(k)
	if len(over) > 0 {
		t.Fatalf("%+v: does not fit: %+v", k, over)
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// greens counts the pixels within a few steps of the answer's green.
func greens(img image.Image) int {
	n := 0
	for y := 0; y < keySize; y++ {
		for x := 0; x < keySize; x++ {
			r, g, b, _ := img.At(x, y).RGBA()
			if math.Abs(float64(r>>8)-0x79) < 18 && math.Abs(float64(g>>8)-0xd7) < 18 && math.Abs(float64(b>>8)-0x9a) < 18 {
				n++
			}
		}
	}
	return n
}

func brightness(img image.Image) float64 {
	sum := 0.0
	for y := 0; y < keySize; y++ {
		for x := 0; x < keySize; x++ {
			r, g, b, _ := img.At(x, y).RGBA()
			sum += float64(r+g+b) / 3
		}
	}
	return sum / keySize / keySize
}

func answered(k face.Key, word string, anim bool, phase float64) face.Key {
	k.Flash, k.FlashOK = word, true
	if anim {
		k.Anim, k.Phase = face.AnimAnswer, phase
	}
	return k
}

// The check a success draws is check-circle's own check, grown to fill most of the icon's square.
func TestTheCheckIsCheckCirclesOwn(t *testing.T) {
	ops, err := iconOps(checkIcon)
	if err != nil || len(ops) < 3 || ops[0].op != 'M' || ops[len(ops)-1].op != 'Z' {
		t.Fatalf("%v: %d ops", err, len(ops))
	}
	minX, maxX := math.Inf(1), math.Inf(-1)
	for _, o := range ops {
		for _, p := range o.p[:pointsOf(o.op)] {
			minX, maxX = math.Min(minX, p[0]), math.Max(maxX, p[0])
		}
	}
	if minX < 0 || maxX > iconGrid || maxX-minX < iconGrid*0.8 {
		t.Fatalf("the check spans x %.0f to %.0f of %.0f", minX, maxX, iconGrid)
	}
}

// A grey tile answers in place: its own background and words stay, the check draws itself where the icon was, in
// green, further as its motion goes, and the word goes on its bottom line.
func TestATileAnswersInPlace(t *testing.T) {
	k := face.Key{Kind: face.Tile, Icon: "copy", Name: "COPY LINK", Lane: face.Quiet}
	plain := drawn(t, k)
	whole := drawn(t, answered(k, "COPIED", false, 0))
	if plain.At(4, 70) != whole.At(4, 70) {
		t.Errorf("the key's own background changed under its answer: %v, was %v", whole.At(4, 70), plain.At(4, 70))
	}
	if greens(plain) != 0 {
		t.Fatalf("the plain key has %d green pixels", greens(plain))
	}
	early, late, all := greens(drawn(t, answered(k, "COPIED", true, 0.05))), greens(drawn(t, answered(k, "COPIED", true, 0.15))), greens(whole)
	if !(early < late && late < all) {
		t.Errorf("the check does not draw itself: %d, %d, then %d green pixels", early, late, all)
	}
}

// A word too long for the bottom line, and a key with no icon to stand in for, show the answer over the whole key, as
// before.
func TestAnAnswerThatCannotFitShowsOverTheKey(t *testing.T) {
	k := face.Key{Kind: face.Tile, Icon: "copy", Name: "COPY LINK", Lane: face.Quiet}
	if inlineAnswer(answered(k, "A WORD MUCH TOO LONG FOR IT", false, 0)) {
		t.Error("a long word answered in place")
	}
	if inlineAnswer(answered(face.Key{Kind: face.Count, Name: "4", State: "COUNTED"}, "DONE", false, 0)) {
		t.Error("a count answered in place")
	}
	if inlineAnswer(answered(face.Key{Kind: face.Tile, Name: "NO ICON"}, "DONE", false, 0)) {
		t.Error("a tile with no icon answered in place")
	}
	f := answered(k, "COPIED", false, 0)
	f.FlashOK = false
	if inlineAnswer(f) {
		t.Error("a failure answered in place")
	}
}

// A key filled with its lane's colour answers in its own words' colour, where green would not read; a seen chat,
// drawn dim, lights up while it answers.
func TestColouredAndDimKeysAnswerReadably(t *testing.T) {
	amber := face.Key{Kind: face.Tile, Icon: "cloud", Name: "DEPLOY", State: "HOLD 1 SECOND", Lane: face.Decide}
	if n := greens(drawn(t, answered(amber, "SENT", false, 0))); n != 0 {
		t.Errorf("an amber key's answer has %d green pixels", n)
	}
	chat := face.Key{Kind: face.Chat, Name: "LEDGER EXPORT", State: "YOUR TURN", Age: "2M", Lane: face.Turn, Dim: true}
	lit := chat
	lit.Dim = false
	if got, want := drawn(t, answered(chat, "IN FRONT", false, 0)).At(4, 70), drawn(t, lit).At(4, 70); got != want {
		t.Errorf("a dim chat's background while it answers: %v, want the undimmed %v", got, want)
	}
	if a, b := brightness(drawn(t, chat)), brightness(drawn(t, answered(chat, "IN FRONT", false, 0))); b <= a {
		t.Errorf("a dim chat answered no brighter: %.0f, was %.0f", b, a)
	}
}
