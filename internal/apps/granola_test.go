package apps

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Granola records when one of its processes takes audio input in CoreAudio's list, and only then: a call's mic is
// not Granola's, nor is an id that only begins with the same letters. It is installed when its app is where a Mac
// keeps apps, or when it records. A Mac that cannot say who takes audio input says so and never reads as recording.
// The poller's read keeps when a recording was first seen.
func TestGranolaIsReadFromWhoTakesAudioInput(t *testing.T) {
	app := filepath.Join(t.TempDir(), "Granola.app")
	p := newPoller(&fake{}, "")
	var inputs []string
	known := true
	p.SetAudio(func() ([]string, bool) { return inputs, known })
	p.SetGranolaPlaces([]string{app})

	if g := p.ReadGranola(); g != (Granola{Known: true}) {
		t.Fatalf("no Granola: %+v", g)
	}
	if err := os.Mkdir(app, 0o750); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		inputs []string
		want   bool
	}{
		{nil, false},
		{[]string{"com.google.Chrome.helper"}, false},
		{[]string{"com.granolaapp.notes", "com.granola.applesauce"}, false},
		{[]string{"com.google.Chrome.helper", "com.granola.app.helper"}, true},
		{[]string{"com.granola.app"}, true},
	} {
		inputs = c.inputs
		if g := p.ReadGranola(); !g.Installed || !g.Known || g.Recording != c.want {
			t.Errorf("%q: %+v, recording should be %v", c.inputs, g, c.want)
		}
	}
	if err := os.Remove(app); err != nil {
		t.Fatal(err)
	}
	inputs = []string{"com.granola.app.helper"}
	if g := p.ReadGranola(); !g.Installed || !g.Recording {
		t.Fatalf("recording from an app elsewhere: %+v", g)
	}
	known = false
	if g := p.ReadGranola(); g.Known || g.Recording {
		t.Fatalf("a Mac that cannot say: %+v", g)
	}

	known = true
	ctx := context.Background()
	if !p.readGranola(ctx, t0) || !p.State().Granola.Since.Equal(t0) {
		t.Fatalf("the first read of a recording: %+v", p.State().Granola)
	}
	if p.readGranola(ctx, t0.Add(5*time.Second)) || !p.State().Granola.Since.Equal(t0) {
		t.Fatalf("the same recording read again: %+v", p.State().Granola)
	}
	inputs = nil
	if !p.readGranola(ctx, t0.Add(10*time.Second)) || p.State().Granola.Recording || !p.State().Granola.Since.IsZero() {
		t.Fatalf("the recording ended: %+v", p.State().Granola)
	}
}
